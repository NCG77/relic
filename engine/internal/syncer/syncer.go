package syncer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/memory"
	"github.com/NCG77/relic/engine/internal/project"
	"github.com/NCG77/relic/engine/internal/skill"
)

// Scope controls whether sync targets a project directory or user home directory.
type Scope string

const (
	// ScopeProject writes agent instructions and skills into the target project directory.
	ScopeProject Scope = "project"
	// ScopeGlobal writes agent instructions and skills into the user's home agent directories.
	ScopeGlobal Scope = "global"
)

// Agent identifies a supported coding agent target.
type Agent string

const (
	// AgentCodex targets AGENTS.md / .agents/skills (project) or ~/.codex/AGENTS.md / ~/.agents/skills (global).
	AgentCodex Agent = "codex"
	// AgentClaude targets CLAUDE.md / .claude/skills (project) or ~/.claude/CLAUDE.md / ~/.claude/skills (global).
	AgentClaude Agent = "claude"
	// AgentCursor targets .cursor/rules/relic.mdc / .cursor/skills (project) or ~/.cursor/skills (global).
	AgentCursor Agent = "cursor"
	// AgentAntigravity targets AGENTS.md / .agents/skills (project) or ~/.gemini/GEMINI.md / ~/.gemini/config/skills (global).
	AgentAntigravity Agent = "antigravity"
)

// DefaultAgents is the list of all supported agents synced by default.
var DefaultAgents = []Agent{AgentClaude, AgentCursor, AgentCodex, AgentAntigravity}

const (
	relicStartMarker   = "<!-- relic:start -->"
	relicEndMarker     = "<!-- relic:end -->"
	excludeStartMarker = "# relic:start"
	excludeEndMarker   = "# relic:end"
	cursorRuleHeader   = "---\ndescription: Relic engineering standards and personal coding style\nalwaysApply: true\n---"

	// ManagedMarkerFile identifies skill directories created and owned by Relic.
	ManagedMarkerFile    = ".relic-managed"
	managedMarkerContent = "managed-by: relic\n"
)

var allowedSkillFileExts = map[string]bool{
	".md":   true,
	".txt":  true,
	".json": true,
	".yaml": true,
	".yml":  true,
	".toml": true,
	".csv":  true,
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".webp": true,
	".svg":  true,
}

var allowedSkillFileNames = map[string]bool{
	"license": true,
}

var executableMagicHeaders = [][]byte{
	[]byte("#!"),
	{0x7f, 'E', 'L', 'F'},    // ELF
	{'M', 'Z'},               // PE / DOS executable
	{0xfe, 0xed, 0xfa, 0xce}, // Mach-O 32-bit big-endian
	{0xce, 0xfa, 0xed, 0xfe}, // Mach-O 32-bit little-endian
	{0xfe, 0xed, 0xfa, 0xcf}, // Mach-O 64-bit big-endian
	{0xcf, 0xfa, 0xed, 0xfe}, // Mach-O 64-bit little-endian
	{0xca, 0xfe, 0xba, 0xbe}, // Mach-O universal / Java class
	{0xbe, 0xba, 0xfe, 0xca}, // Mach-O universal little-endian
	{0xca, 0xfe, 0xba, 0xbf}, // Mach-O universal 64-bit big-endian
	{0xbf, 0xba, 0xfe, 0xca}, // Mach-O universal 64-bit little-endian
	{'P', 'K', 0x03, 0x04},   // ZIP / JAR archive
}

// Options configures how a brain is synced or unsynced across coding agent directories.
type Options struct {
	Scope           Scope
	TargetDir       string
	HomeDir         string
	Agents          []Agent
	Profile         string
	ProjectName     string
	NoProjectMemory bool
	Exclude         bool
	Force           bool
	AllowScripts    bool
	DryRun          bool
}

// Result summarizes all instruction files, skill directories, pruned skills, and skipped entries from Sync.
type Result struct {
	InstructionFiles []string
	SkippedFiles     []string
	SkillDirs        []string
	PrunedSkillDirs  []string
	SkippedSkills    []string
	SkippedScripts   []string
	SkillsSynced     int
	ExcludeFile      string
	ExcludeEntries   []string
	DryRun           bool
}

// UnsyncResult summarizes all instruction files, skill dirs, skipped unmanaged/modified entries,
// and exclude blocks processed during Unsync.
type UnsyncResult struct {
	RemovedFiles   []string
	CleanedFiles   []string
	SkippedFiles   []string
	RemovedDirs    []string
	SkippedDirs    []string
	ExcludeCleaned bool
	DryRun         bool
}

// ParseAgents parses a comma-separated agent list into validated Agent values.
// It accepts "all" (or empty input) for DefaultAgents, and "gemini" as an alias for AgentAntigravity.
func ParseAgents(raw string) ([]Agent, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "all") {
		return slices.Clone(DefaultAgents), nil
	}

	seen := make(map[Agent]bool)
	var out []Agent
	for _, part := range strings.Split(trimmed, ",") {
		name := Agent(strings.ToLower(strings.TrimSpace(part)))
		switch name {
		case AgentClaude, AgentCursor, AgentCodex, AgentAntigravity:
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		case "gemini":
			if !seen[AgentAntigravity] {
				seen[AgentAntigravity] = true
				out = append(out, AgentAntigravity)
			}
		default:
			return nil, fmt.Errorf("unknown agent %q (supported: claude, cursor, codex, antigravity)", part)
		}
	}
	return out, nil
}

type instructionTarget struct {
	path   string
	format string
}

func resolveTargets(opts Options, skipPath string) (scope Scope, stateKey string, instrTargets []instructionTarget, skillRoots []string, err error) {
	scope = opts.Scope
	if scope == "" {
		scope = ScopeProject
	}
	if scope != ScopeProject && scope != ScopeGlobal {
		return "", "", nil, nil, fmt.Errorf("unsupported sync scope %q", scope)
	}

	agents := opts.Agents
	if len(agents) == 0 {
		agents = DefaultAgents
	}

	targetDir := opts.TargetDir
	if scope == ScopeProject {
		if strings.TrimSpace(targetDir) == "" {
			cwd, wdErr := os.Getwd()
			if wdErr != nil {
				return "", "", nil, nil, fmt.Errorf("get working directory: %w", wdErr)
			}
			targetDir = cwd
		}
		abs, absErr := filepath.Abs(targetDir)
		if absErr != nil {
			return "", "", nil, nil, fmt.Errorf("resolve target directory: %w", absErr)
		}
		targetDir = filepath.Clean(abs)
		stateKey = "project:" + targetDir
	}

	homeDir := opts.HomeDir
	if scope == ScopeGlobal {
		if strings.TrimSpace(homeDir) == "" {
			h, hErr := os.UserHomeDir()
			if hErr != nil {
				return "", "", nil, nil, fmt.Errorf("get home directory: %w", hErr)
			}
			homeDir = h
		}
		abs, absErr := filepath.Abs(homeDir)
		if absErr != nil {
			return "", "", nil, nil, fmt.Errorf("resolve home directory: %w", absErr)
		}
		homeDir = filepath.Clean(abs)
		stateKey = "global:" + homeDir
	}

	seenInstr := make(map[string]bool)
	seenSkillRoot := make(map[string]bool)

	addInstr := func(path, format string) {
		clean := filepath.Clean(path)
		if skipPath != "" && clean == filepath.Clean(skipPath) {
			return
		}
		if !seenInstr[clean] {
			seenInstr[clean] = true
			instrTargets = append(instrTargets, instructionTarget{path: clean, format: format})
		}
	}
	addSkillRoot := func(dir string) {
		clean := filepath.Clean(dir)
		if !seenSkillRoot[clean] {
			seenSkillRoot[clean] = true
			skillRoots = append(skillRoots, clean)
		}
	}

	for _, agent := range agents {
		switch scope {
		case ScopeProject:
			switch agent {
			case AgentCodex, AgentAntigravity:
				addInstr(filepath.Join(targetDir, "AGENTS.md"), "markdown")
				addSkillRoot(filepath.Join(targetDir, ".agents", "skills"))
			case AgentClaude:
				addInstr(filepath.Join(targetDir, "CLAUDE.md"), "markdown")
				addSkillRoot(filepath.Join(targetDir, ".claude", "skills"))
			case AgentCursor:
				addInstr(filepath.Join(targetDir, ".cursor", "rules", "relic.mdc"), "cursor-mdc")
				addSkillRoot(filepath.Join(targetDir, ".cursor", "skills"))
			}
		case ScopeGlobal:
			switch agent {
			case AgentCodex:
				addInstr(filepath.Join(homeDir, ".codex", "AGENTS.md"), "markdown")
				addSkillRoot(filepath.Join(homeDir, ".agents", "skills"))
			case AgentClaude:
				addInstr(filepath.Join(homeDir, ".claude", "CLAUDE.md"), "markdown")
				addSkillRoot(filepath.Join(homeDir, ".claude", "skills"))
			case AgentCursor:
				addSkillRoot(filepath.Join(homeDir, ".cursor", "skills"))
			case AgentAntigravity:
				addInstr(filepath.Join(homeDir, ".gemini", "GEMINI.md"), "markdown")
				addSkillRoot(filepath.Join(homeDir, ".gemini", "config", "skills"))
			}
		}
	}

	return scope, stateKey, instrTargets, skillRoots, nil
}

var syncMu sync.Mutex

// Sync writes merged instructions and active skill directories to the requested agent targets.
// Existing skill directories not marked with .relic-managed are preserved unless Force is true.
// scripts/ folders and executable/script files are skipped unless AllowScripts is true.
// When DryRun is true, no files, directories, exclude blocks, or state records are modified.
func Sync(brain *skill.Brain, opts Options) (*Result, error) {
	if brain == nil {
		return nil, fmt.Errorf("brain cannot be nil")
	}
	if !opts.DryRun {
		syncMu.Lock()
		defer syncMu.Unlock()
	}

	scope, stateKey, instrTargets, skillRoots, err := resolveTargets(opts, brain.AgentsPath)
	if err != nil {
		return nil, err
	}

	skills := selectSkills(brain.Skills, opts.Profile)
	combined := brain.CombinedInstructions()
	if scope == ScopeProject {
		projectDir := opts.TargetDir
		if strings.TrimSpace(projectDir) == "" {
			if cwd, wdErr := os.Getwd(); wdErr == nil {
				projectDir = cwd
			}
		}
		if strings.TrimSpace(projectDir) != "" {
			if !opts.NoProjectMemory {
				slug, slugErr := project.ResolveSlug(opts.ProjectName, projectDir)
				if slugErr != nil {
					if strings.TrimSpace(opts.ProjectName) != "" {
						return nil, slugErr
					}
				} else {
					projCtx, hasProj, projErr := project.Read(brain.Dir, slug)
					if projErr != nil {
						return nil, projErr
					}
					if hasProj && projCtx.HasContent() {
						projText := strings.TrimSpace(project.RenderProject(projCtx))
						if strings.TrimSpace(combined) != "" {
							combined = strings.TrimRight(combined, "\n") + "\n\n---\n\n" + projText + "\n"
						} else {
							combined = projText + "\n"
						}
					}
				}
			}

			memText, hasMem, memErr := memory.Read(projectDir)
			if memErr != nil {
				return nil, memErr
			}
			if hasMem && strings.TrimSpace(memText) != "" {
				if strings.TrimSpace(combined) != "" {
					combined = strings.TrimRight(combined, "\n") + "\n\n---\n\n" + strings.TrimSpace(memText) + "\n"
				} else {
					combined = strings.TrimSpace(memText) + "\n"
				}
			}
		}
	}
	if err := validateInstructionContent(combined); err != nil {
		return nil, err
	}

	syncState, stateErr := config.LoadSyncState()
	if stateErr != nil {
		return nil, fmt.Errorf("load sync state: %w", stateErr)
	}
	prev := syncState.Targets[stateKey]

	res := &Result{DryRun: opts.DryRun}
	syncedSkillNames := make(map[string]bool)
	newFileHashes := make(map[string]string)

	for _, target := range instrTargets {
		canWrite, skipReason, checkErr := checkInstructionTarget(target, prev.FileHashes, opts.Force)
		if checkErr != nil {
			return nil, checkErr
		}
		if !canWrite {
			res.SkippedFiles = append(res.SkippedFiles, fmt.Sprintf("%s (%s)", target.path, skipReason))
			continue
		}
		if opts.DryRun {
			res.InstructionFiles = append(res.InstructionFiles, target.path)
			continue
		}
		writtenHash, writeErr := writeInstructionFile(target.path, combined, target.format)
		if writeErr != nil {
			return nil, writeErr
		}
		if target.format == "cursor-mdc" {
			newFileHashes[filepath.Clean(target.path)] = writtenHash
		}
		res.InstructionFiles = append(res.InstructionFiles, target.path)
	}

	activeSkillDirs := make(map[string]bool)
	for _, root := range skillRoots {
		for _, s := range skills {
			if err := validateSkillNameForPath(s.Name); err != nil {
				return nil, err
			}
			srcDir := filepath.Dir(s.FilePath)
			dstDir := filepath.Join(root, s.Name)
			if !config.IsWithinDir(root, dstDir) {
				return nil, fmt.Errorf("refusing to sync skill %q outside %q", s.Name, root)
			}
			cleanDst := filepath.Clean(dstDir)
			activeSkillDirs[cleanDst] = true
			if filepath.Clean(srcDir) == cleanDst {
				continue
			}

			canReplace, skipReason, checkErr := checkDestinationOwnership(dstDir, opts.Force)
			if checkErr != nil {
				return nil, fmt.Errorf("inspect skill target %q: %w", dstDir, checkErr)
			}
			if !canReplace {
				res.SkippedSkills = append(res.SkippedSkills, fmt.Sprintf("%s (%s)", dstDir, skipReason))
				continue
			}

			var skipped []string
			var syncErr error
			if opts.DryRun {
				skipped, syncErr = inspectSkillDir(srcDir, s.Name, opts.AllowScripts)
			} else {
				skipped, syncErr = syncSkillDir(srcDir, dstDir, opts.AllowScripts)
			}
			if syncErr != nil {
				return nil, fmt.Errorf("sync skill %q to %q: %w", s.Name, dstDir, syncErr)
			}
			res.SkillDirs = append(res.SkillDirs, dstDir)
			res.SkippedScripts = append(res.SkippedScripts, skipped...)
			syncedSkillNames[s.Name] = true
		}
	}

	targetBase := strings.TrimPrefix(strings.TrimPrefix(stateKey, "project:"), "global:")
	var preservedSkillDirs []string
	prunedOrDropped := false
	for _, prevDir := range dedupeStrings(prev.SkillDirs) {
		cleanDir := filepath.Clean(prevDir)
		if !isWithinAnySkillRoot(skillRoots, cleanDir) {
			preservedSkillDirs = append(preservedSkillDirs, cleanDir)
			continue
		}
		if activeSkillDirs[cleanDir] {
			continue
		}

		prunedOrDropped = true
		if !config.IsWithinDir(targetBase, cleanDir) || cleanDir == filepath.Clean(targetBase) {
			continue
		}
		if hasSymlinkComponent(targetBase, cleanDir) {
			res.SkippedSkills = append(res.SkippedSkills, fmt.Sprintf("%s (stale path is or traverses a symlink)", cleanDir))
			continue
		}
		info, statErr := os.Lstat(cleanDir)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				continue
			}
			return nil, fmt.Errorf("inspect stale skill %q: %w", cleanDir, statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			res.SkippedSkills = append(res.SkippedSkills, fmt.Sprintf("%s (stale path is a symlink)", cleanDir))
			continue
		}
		if !info.IsDir() {
			res.SkippedSkills = append(res.SkippedSkills, fmt.Sprintf("%s (stale path is not a directory)", cleanDir))
			continue
		}
		if !hasManagedMarker(cleanDir) {
			res.SkippedSkills = append(res.SkippedSkills, fmt.Sprintf("%s (stale directory is not managed by Relic)", cleanDir))
			continue
		}
		if !opts.DryRun {
			if err := os.RemoveAll(cleanDir); err != nil {
				return nil, fmt.Errorf("prune stale skill %q: %w", cleanDir, err)
			}
		}
		res.PrunedSkillDirs = append(res.PrunedSkillDirs, cleanDir)
	}

	res.SkillsSynced = len(syncedSkillNames)
	res.SkippedScripts = dedupeStrings(res.SkippedScripts)
	sort.Strings(res.InstructionFiles)
	sort.Strings(res.SkippedFiles)
	sort.Strings(res.SkillDirs)
	sort.Strings(res.PrunedSkillDirs)
	sort.Strings(res.SkippedSkills)
	sort.Strings(res.SkippedScripts)

	mergedInstr := dedupeStrings(append(slices.Clone(prev.InstructionFiles), res.InstructionFiles...))
	mergedSkills := dedupeStrings(append(preservedSkillDirs, res.SkillDirs...))

	if opts.DryRun {
		if opts.Exclude && scope == ScopeProject {
			targetDir := strings.TrimPrefix(stateKey, "project:")
			if gitops.IsGitRepo(targetDir) {
				excludeFile, patterns, exErr := computeGitExclude(targetDir, mergedInstr, mergedSkills)
				if exErr != nil {
					return nil, exErr
				}
				res.ExcludeFile = excludeFile
				res.ExcludeEntries = patterns
			}
		}
		return res, nil
	}

	mergedHashes := make(map[string]string, len(prev.FileHashes)+len(newFileHashes))
	for k, v := range prev.FileHashes {
		mergedHashes[k] = v
	}
	for k, v := range newFileHashes {
		mergedHashes[k] = v
	}
	syncState.Targets[stateKey] = config.SyncRecord{
		InstructionFiles: mergedInstr,
		SkillDirs:        mergedSkills,
		FileHashes:       mergedHashes,
		Excluded:         prev.Excluded || opts.Exclude,
	}
	if err := config.SaveSyncState(syncState); err != nil {
		return nil, fmt.Errorf("save sync state: %w", err)
	}

	if (opts.Exclude || (prev.Excluded && prunedOrDropped)) && scope == ScopeProject {
		targetDir := strings.TrimPrefix(stateKey, "project:")
		if gitops.IsGitRepo(targetDir) {
			excludeFile, patterns, exErr := applyGitExclude(targetDir, mergedInstr, mergedSkills)
			if exErr != nil {
				return nil, exErr
			}
			res.ExcludeFile = excludeFile
			res.ExcludeEntries = patterns
		}
	}

	return res, nil
}

// Unsync removes Relic-managed instruction blocks, skill directories owned by Relic
// (containing .relic-managed and recorded in sync-state.json), unmodified Cursor relic.mdc
// files matching their recorded SHA-256 hash, and Relic's block in .git/info/exclude.
func Unsync(opts Options) (*UnsyncResult, error) {
	if !opts.DryRun {
		syncMu.Lock()
		defer syncMu.Unlock()
	}

	scope, stateKey, instrTargets, _, err := resolveTargets(opts, "")
	if err != nil {
		return nil, err
	}

	res := &UnsyncResult{DryRun: opts.DryRun}
	syncState, stateErr := config.LoadSyncState()
	if stateErr != nil {
		return nil, fmt.Errorf("load sync state: %w", stateErr)
	}
	record := syncState.Targets[stateKey]

	candidateFiles := make([]string, 0, len(instrTargets)+len(record.InstructionFiles))
	for _, t := range instrTargets {
		candidateFiles = append(candidateFiles, t.path)
	}
	candidateFiles = append(candidateFiles, record.InstructionFiles...)
	candidateFiles = dedupeStrings(candidateFiles)

	for _, filePath := range candidateFiles {
		info, statErr := os.Lstat(filePath)
		if statErr != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		rawBytes, readErr := os.ReadFile(filePath)
		if readErr != nil {
			return nil, fmt.Errorf("read %q: %w", filePath, readErr)
		}

		if strings.HasSuffix(filepath.ToSlash(filePath), ".cursor/rules/relic.mdc") {
			raw := strings.ReplaceAll(string(rawBytes), "\r\n", "\n")
			cleaned, changed := removeMarkedBlock(raw, relicStartMarker, relicEndMarker)
			if changed {
				trimmed := strings.TrimSpace(cleaned)
				if trimmed == "" || trimmed == strings.TrimSpace(cursorRuleHeader) {
					if !opts.DryRun {
						if err := os.Remove(filePath); err != nil {
							return nil, fmt.Errorf("remove %q: %w", filePath, err)
						}
					}
					res.RemovedFiles = append(res.RemovedFiles, filePath)
				} else {
					if !opts.DryRun {
						if err := os.WriteFile(filePath, []byte(cleaned), 0o644); err != nil {
							return nil, fmt.Errorf("write %q: %w", filePath, err)
						}
					}
					res.CleanedFiles = append(res.CleanedFiles, filePath)
				}
				continue
			}

			expectedHash := record.FileHashes[filepath.Clean(filePath)]
			actualHash := sha256Hex(rawBytes)
			if expectedHash == "" || actualHash != expectedHash {
				res.SkippedFiles = append(res.SkippedFiles, fmt.Sprintf("%s (modified or missing hash record)", filePath))
				continue
			}
			if !opts.DryRun {
				if err := os.Remove(filePath); err != nil {
					return nil, fmt.Errorf("remove %q: %w", filePath, err)
				}
			}
			res.RemovedFiles = append(res.RemovedFiles, filePath)
			continue
		}

		raw := strings.ReplaceAll(string(rawBytes), "\r\n", "\n")
		cleaned, changed := removeMarkedBlock(raw, relicStartMarker, relicEndMarker)
		if !changed {
			continue
		}
		if strings.TrimSpace(cleaned) == "" {
			if !opts.DryRun {
				if err := os.Remove(filePath); err != nil {
					return nil, fmt.Errorf("remove %q: %w", filePath, err)
				}
			}
			res.RemovedFiles = append(res.RemovedFiles, filePath)
		} else {
			if !opts.DryRun {
				if err := os.WriteFile(filePath, []byte(cleaned), 0o644); err != nil {
					return nil, fmt.Errorf("write %q: %w", filePath, err)
				}
			}
			res.CleanedFiles = append(res.CleanedFiles, filePath)
		}
	}

	targetBase := strings.TrimPrefix(strings.TrimPrefix(stateKey, "project:"), "global:")
	for _, skillDir := range dedupeStrings(record.SkillDirs) {
		cleanDir := filepath.Clean(skillDir)
		if !config.IsWithinDir(targetBase, cleanDir) || cleanDir == filepath.Clean(targetBase) {
			continue
		}
		info, statErr := os.Lstat(cleanDir)
		if statErr != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || !hasManagedMarker(cleanDir) {
			res.SkippedDirs = append(res.SkippedDirs, cleanDir)
			continue
		}
		if !opts.DryRun {
			if err := os.RemoveAll(cleanDir); err != nil {
				return nil, fmt.Errorf("remove synced skill %q: %w", cleanDir, err)
			}
		}
		res.RemovedDirs = append(res.RemovedDirs, cleanDir)
	}

	if scope == ScopeProject && gitops.IsGitRepo(targetBase) {
		data, exists, readErr := gitops.ReadExcludeFile(targetBase)
		if readErr != nil {
			return nil, readErr
		}
		if exists {
			cleaned, changed := removeMarkedBlock(strings.ReplaceAll(string(data), "\r\n", "\n"), excludeStartMarker, excludeEndMarker)
			if changed {
				if !opts.DryRun {
					if err := gitops.WriteExcludeFile(targetBase, []byte(cleaned)); err != nil {
						return nil, err
					}
				}
				res.ExcludeCleaned = true
			}
		}
	}

	if !opts.DryRun {
		delete(syncState.Targets, stateKey)
		if err := config.SaveSyncState(syncState); err != nil {
			return nil, fmt.Errorf("save sync state: %w", err)
		}
	}

	sort.Strings(res.RemovedFiles)
	sort.Strings(res.CleanedFiles)
	sort.Strings(res.SkippedFiles)
	sort.Strings(res.RemovedDirs)
	sort.Strings(res.SkippedDirs)
	return res, nil
}

func checkDestinationOwnership(dstDir string, force bool) (canReplace bool, skipReason string, err error) {
	info, statErr := os.Lstat(dstDir)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return true, "", nil
		}
		return false, "", statErr
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, "destination is a symlink", nil
	}
	if !info.IsDir() {
		return false, "destination exists and is not a directory", nil
	}
	if hasManagedMarker(dstDir) {
		return true, "", nil
	}
	if force {
		return true, "", nil
	}
	return false, "existing directory is not managed by Relic; pass --force to overwrite", nil
}

func hasManagedMarker(dir string) bool {
	markerPath := filepath.Join(dir, ManagedMarkerFile)
	info, err := os.Lstat(markerPath)
	if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	data, err := os.ReadFile(markerPath)
	if err != nil {
		return false
	}
	return strings.HasPrefix(strings.TrimSpace(string(data)), "managed-by: relic")
}

func canonicalPath(p string) string {
	clean := filepath.Clean(p)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved)
	}
	// For non-existent paths (e.g. during --dry-run), resolve the nearest existing ancestor
	// so macOS /var -> /private/var symlinks and Windows 8.3 short names normalize identically.
	var suffix []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		suffix = append([]string{filepath.Base(cur)}, suffix...)
		if resolved, err := filepath.EvalSymlinks(parent); err == nil {
			parts := append([]string{resolved}, suffix...)
			return filepath.Clean(filepath.Join(parts...))
		}
		cur = parent
	}
}

func computeGitExclude(targetDir string, instrFiles, skillDirs []string) (string, []string, error) {
	excludeFile, err := gitops.ExcludeFile(targetDir)
	if err != nil {
		return "", nil, err
	}
	repoRoot, err := gitops.RepoRoot(targetDir)
	if err != nil {
		return "", nil, err
	}
	repoRoot = canonicalPath(repoRoot)

	var patterns []string
	addRel := func(absPath string, trailingSlash bool) {
		rel, relErr := filepath.Rel(repoRoot, canonicalPath(absPath))
		if relErr != nil || rel == "." || strings.HasPrefix(rel, "..") {
			return
		}
		p := filepath.ToSlash(rel)
		if strings.ContainsAny(p, "\r\n\x00") {
			return
		}
		if trailingSlash && !strings.HasSuffix(p, "/") {
			p += "/"
		}
		patterns = append(patterns, p)
	}

	for _, f := range instrFiles {
		addRel(f, false)
	}
	for _, d := range skillDirs {
		addRel(d, true)
	}
	patterns = dedupeStrings(patterns)
	sort.Strings(patterns)
	return excludeFile, patterns, nil
}

func applyGitExclude(targetDir string, instrFiles, skillDirs []string) (string, []string, error) {
	excludeFile, patterns, err := computeGitExclude(targetDir, instrFiles, skillDirs)
	if err != nil {
		return "", nil, err
	}
	if len(patterns) == 0 {
		return excludeFile, nil, nil
	}

	block := excludeStartMarker + "\n" + strings.Join(patterns, "\n") + "\n" + excludeEndMarker

	existing := ""
	data, exists, readErr := gitops.ReadExcludeFile(targetDir)
	if readErr != nil {
		return "", nil, readErr
	}
	if exists {
		existing = strings.ReplaceAll(string(data), "\r\n", "\n")
	}

	updated := upsertMarkedBlock(existing, block, excludeStartMarker, excludeEndMarker)
	if err := gitops.WriteExcludeFile(targetDir, []byte(updated)); err != nil {
		return "", nil, err
	}
	return excludeFile, patterns, nil
}

func validateSkillNameForPath(name string) error {
	if strings.TrimSpace(name) == "" || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("unsafe skill name %q", name)
	}
	return nil
}

func selectSkills(skills []*skill.Skill, profile string) []*skill.Skill {
	targetProfile := strings.TrimSpace(profile)
	var out []*skill.Skill
	for _, s := range skills {
		if s.DisableModelInvocation {
			continue
		}
		if targetProfile != "" && !slices.Contains(s.Profiles, targetProfile) {
			continue
		}
		out = append(out, s)
	}
	return out
}

func validateInstructionContent(content string) error {
	if strings.Contains(content, relicStartMarker) || strings.Contains(content, relicEndMarker) {
		return fmt.Errorf("instruction content must not contain reserved Relic markers (%s or %s)", relicStartMarker, relicEndMarker)
	}
	return nil
}

func checkInstructionTarget(target instructionTarget, prevHashes map[string]string, force bool) (canWrite bool, skipReason string, err error) {
	info, statErr := os.Lstat(target.path)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return true, "", nil
		}
		return false, "", fmt.Errorf("inspect %q: %w", target.path, statErr)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, "", fmt.Errorf("refusing to write through symlink %q", target.path)
	}
	if info.IsDir() {
		return false, "", fmt.Errorf("instruction target %q is a directory", target.path)
	}
	if target.format != "cursor-mdc" {
		return true, "", nil
	}

	existingBytes, readErr := os.ReadFile(target.path)
	if readErr != nil {
		return false, "", fmt.Errorf("read %q: %w", target.path, readErr)
	}
	if hasMarkedBlock(string(existingBytes), relicStartMarker, relicEndMarker) {
		return true, "", nil
	}
	expectedHash := prevHashes[filepath.Clean(target.path)]
	if (expectedHash != "" && sha256Hex(existingBytes) == expectedHash) || force {
		return true, "", nil
	}
	return false, "modified without Relic markers; pass --force to overwrite", nil
}

func isWithinAnySkillRoot(skillRoots []string, path string) bool {
	cleanPath := filepath.Clean(path)
	for _, root := range skillRoots {
		cleanRoot := filepath.Clean(root)
		if config.IsWithinDir(cleanRoot, cleanPath) && cleanPath != cleanRoot {
			return true
		}
	}
	return false
}

func hasSymlinkComponent(base, target string) bool {
	cleanBase := filepath.Clean(base)
	cur := filepath.Clean(target)
	for cur != cleanBase {
		info, err := os.Lstat(cur)
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return false
}

func hasMarkedBlock(content, startMarker, endMarker string) bool {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	startIdx := strings.Index(normalized, startMarker)
	endIdx := strings.LastIndex(normalized, endMarker)
	return startIdx >= 0 && endIdx > startIdx
}

func writeInstructionFile(path, combined, format string) (string, error) {
	if err := validateInstructionContent(combined); err != nil {
		return "", err
	}
	if info, statErr := os.Lstat(path); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing to write through symlink %q", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("create directory for %q: %w", path, err)
	}

	managedBlock := relicStartMarker + "\n" + strings.TrimSpace(combined) + "\n" + relicEndMarker

	if format == "cursor-mdc" {
		existingBytes, err := os.ReadFile(path)
		if err == nil && hasMarkedBlock(string(existingBytes), relicStartMarker, relicEndMarker) {
			updated := []byte(upsertMarkedBlock(string(existingBytes), managedBlock, relicStartMarker, relicEndMarker))
			if err := os.WriteFile(path, updated, 0o644); err != nil {
				return "", fmt.Errorf("write %q: %w", path, err)
			}
			return sha256Hex(updated), nil
		}
		if err != nil && !os.IsNotExist(err) {
			return "", fmt.Errorf("read %q: %w", path, err)
		}
		content := []byte(cursorRuleHeader + "\n\n" + managedBlock + "\n")
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return "", fmt.Errorf("write %q: %w", path, err)
		}
		return sha256Hex(content), nil
	}

	existingBytes, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("read %q: %w", path, err)
		}
		content := []byte(managedBlock + "\n")
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return "", fmt.Errorf("write %q: %w", path, err)
		}
		return sha256Hex(content), nil
	}

	existing := strings.ReplaceAll(string(existingBytes), "\r\n", "\n")
	updated := []byte(upsertMarkedBlock(existing, managedBlock, relicStartMarker, relicEndMarker))
	if err := os.WriteFile(path, updated, 0o644); err != nil {
		return "", fmt.Errorf("write %q: %w", path, err)
	}
	return sha256Hex(updated), nil
}

func upsertMarkedBlock(existing, block, startMarker, endMarker string) string {
	normalized := strings.ReplaceAll(existing, "\r\n", "\n")
	normalizedBlock := strings.ReplaceAll(block, "\r\n", "\n")
	startIdx := strings.Index(normalized, startMarker)
	endIdx := strings.LastIndex(normalized, endMarker)
	if startIdx >= 0 && endIdx > startIdx {
		before := strings.TrimRight(strings.TrimRight(normalized[:startIdx], " \t"), "\n")
		after := strings.TrimRight(strings.TrimLeft(strings.TrimLeft(normalized[endIdx+len(endMarker):], " \t"), "\n"), "\n")
		var parts []string
		if before != "" {
			parts = append(parts, before)
		}
		parts = append(parts, normalizedBlock)
		if after != "" {
			parts = append(parts, after)
		}
		return strings.Join(parts, "\n\n") + "\n"
	}

	trimmed := strings.TrimRight(normalized, "\n")
	if trimmed == "" {
		return normalizedBlock + "\n"
	}
	return trimmed + "\n\n" + normalizedBlock + "\n"
}

func removeMarkedBlock(existing, startMarker, endMarker string) (string, bool) {
	normalized := strings.ReplaceAll(existing, "\r\n", "\n")
	startIdx := strings.Index(normalized, startMarker)
	endIdx := strings.LastIndex(normalized, endMarker)
	if startIdx < 0 || endIdx <= startIdx {
		return existing, false
	}
	before := strings.TrimRight(strings.TrimRight(normalized[:startIdx], " \t"), "\n")
	after := strings.TrimRight(strings.TrimLeft(strings.TrimLeft(normalized[endIdx+len(endMarker):], " \t"), "\n"), "\n")
	switch {
	case before == "" && after == "":
		return "", true
	case before == "":
		return after + "\n", true
	case after == "":
		return before + "\n", true
	default:
		return before + "\n\n" + after + "\n", true
	}
}

func inspectSkillDir(srcDir, skillName string, allowScripts bool) ([]string, error) {
	realSrc, err := filepath.EvalSymlinks(srcDir)
	if err != nil {
		return nil, fmt.Errorf("resolve skill directory %q: %w", srcDir, err)
	}
	var skipped []string
	err = filepath.WalkDir(realSrc, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to copy symlink %q from skill directory", path)
		}
		rel, err := filepath.Rel(realSrc, path)
		if err != nil || rel == "." {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if !allowScripts && strings.EqualFold(d.Name(), "scripts") {
				skipped = append(skipped, skillName+"/"+relSlash+"/")
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == ManagedMarkerFile || allowScripts {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		blocked, checkErr := isBlockedScriptFile(path, info.Mode())
		if checkErr != nil {
			return checkErr
		}
		if blocked {
			skipped = append(skipped, skillName+"/"+relSlash)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return skipped, nil
}

// syncSkillDir stages the entire skill into a sibling temp directory before swapping it
// into dstDir so a failure mid-copy (e.g., symlink or read error) never wipes dstDir.
func syncSkillDir(srcDir, dstDir string, allowScripts bool) (skipped []string, err error) {
	realSrc, err := filepath.EvalSymlinks(srcDir)
	if err != nil {
		return nil, fmt.Errorf("resolve skill directory %q: %w", srcDir, err)
	}

	parentDir := filepath.Dir(dstDir)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return nil, fmt.Errorf("create skill root %q: %w", parentDir, err)
	}
	stageDir, err := os.MkdirTemp(parentDir, ".relic-stage-*")
	if err != nil {
		return nil, fmt.Errorf("create staging dir: %w", err)
	}
	cleanStage := true
	defer func() {
		if cleanStage {
			_ = os.RemoveAll(stageDir)
		}
	}()

	skillName := filepath.Base(dstDir)
	err = filepath.WalkDir(realSrc, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to copy symlink %q from skill directory", path)
		}
		rel, err := filepath.Rel(realSrc, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		relSlash := filepath.ToSlash(rel)

		if d.IsDir() {
			if !allowScripts && strings.EqualFold(d.Name(), "scripts") {
				skipped = append(skipped, skillName+"/"+relSlash+"/")
				return filepath.SkipDir
			}
			target := filepath.Join(stageDir, rel)
			if !config.IsWithinDir(stageDir, target) {
				return fmt.Errorf("unsafe destination path %q", target)
			}
			return os.MkdirAll(target, 0o755)
		}

		if d.Name() == ManagedMarkerFile {
			return nil
		}

		if !allowScripts {
			info, infoErr := d.Info()
			if infoErr != nil {
				return infoErr
			}
			blocked, checkErr := isBlockedScriptFile(path, info.Mode())
			if checkErr != nil {
				return checkErr
			}
			if blocked {
				skipped = append(skipped, skillName+"/"+relSlash)
				return nil
			}
		}

		target := filepath.Join(stageDir, rel)
		if !config.IsWithinDir(stageDir, target) {
			return fmt.Errorf("unsafe destination path %q", target)
		}
		return copyFile(path, target)
	})
	if err != nil {
		return nil, err
	}

	markerPath := filepath.Join(stageDir, ManagedMarkerFile)
	if err := os.WriteFile(markerPath, []byte(managedMarkerContent), 0o644); err != nil {
		return nil, fmt.Errorf("write managed marker %q: %w", markerPath, err)
	}

	if err := swapDir(stageDir, dstDir); err != nil {
		return nil, err
	}
	cleanStage = false
	return skipped, nil
}

func swapDir(stageDir, dstDir string) error {
	parentDir := filepath.Dir(dstDir)
	_, statErr := os.Lstat(dstDir)
	if statErr != nil {
		if !os.IsNotExist(statErr) {
			return statErr
		}
		return os.Rename(stageDir, dstDir)
	}

	backupDir, err := os.MkdirTemp(parentDir, ".relic-backup-*")
	if err != nil {
		return fmt.Errorf("create backup dir: %w", err)
	}
	// Remove empty temp placeholder so os.Rename(dstDir, backupDir) succeeds cross-platform.
	if err := os.Remove(backupDir); err != nil {
		return err
	}
	if err := os.Rename(dstDir, backupDir); err != nil {
		return fmt.Errorf("move existing dir to backup: %w", err)
	}
	if err := os.Rename(stageDir, dstDir); err != nil {
		if restoreErr := os.Rename(backupDir, dstDir); restoreErr != nil {
			_ = os.RemoveAll(backupDir)
		}
		return fmt.Errorf("swap staged skill into %q: %w", dstDir, err)
	}
	_ = os.RemoveAll(backupDir)
	return nil
}

func isBlockedScriptFile(path string, mode os.FileMode) (bool, error) {
	if mode&0o111 != 0 {
		return true, nil
	}
	base := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(base))
	if !allowedSkillFileExts[ext] && !allowedSkillFileNames[strings.ToLower(base)] {
		return true, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return false, fmt.Errorf("inspect skill file %q: %w", path, err)
	}
	defer f.Close()

	var header [512]byte
	n, err := io.ReadFull(f, header[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return false, fmt.Errorf("read skill file header %q: %w", path, err)
	}
	return hasExecutableHeader(header[:n]), nil
}

func hasExecutableHeader(header []byte) bool {
	if len(header) == 0 {
		return false
	}
	trimmed := bytes.TrimPrefix(header, []byte{0xef, 0xbb, 0xbf})
	if bytes.HasPrefix(trimmed, []byte("#!")) {
		return true
	}
	for _, magic := range executableMagicHeaders {
		if bytes.HasPrefix(header, magic) {
			return true
		}
	}
	return false
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

func dedupeStrings(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}
