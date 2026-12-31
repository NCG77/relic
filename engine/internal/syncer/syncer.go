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

// DriftStatus describes whether a target matches expected synced output.
type DriftStatus string

const (
	// StatusUpToDate indicates the on-disk target matches expected synced output.
	StatusUpToDate DriftStatus = "up_to_date"
	// StatusMissing indicates the target file or skill directory does not exist on disk.
	StatusMissing DriftStatus = "missing"
	// StatusModified indicates the on-disk target differs from expected synced output.
	StatusModified DriftStatus = "modified"
	// StatusSkipped indicates the target was skipped (for example, an unmanaged skill directory).
	StatusSkipped DriftStatus = "skipped"
)

// FileDiff holds a unified diff for a modified file.
type FileDiff struct {
	Path string `json:"path"`
	Diff string `json:"diff"`
}

// TargetState describes the sync/drift state of a single instruction file or skill directory.
type TargetState struct {
	Kind          string      `json:"kind"`
	Path          string      `json:"path"`
	SkillName     string      `json:"skill_name,omitempty"`
	Status        DriftStatus `json:"status"`
	Reason        string      `json:"reason,omitempty"`
	MissingFiles  []string    `json:"missing_files,omitempty"`
	ModifiedFiles []string    `json:"modified_files,omitempty"`
	ExtraFiles    []string    `json:"extra_files,omitempty"`
	Diff          string      `json:"diff,omitempty"`
	FileDiffs     []FileDiff  `json:"file_diffs,omitempty"`
}

// ExcludeState describes the sync/drift state of .git/info/exclude.
type ExcludeState struct {
	Path    string      `json:"path"`
	Status  DriftStatus `json:"status"`
	Entries []string    `json:"entries,omitempty"`
	Diff    string      `json:"diff,omitempty"`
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
	Check           bool
	Diff            bool
}

// Result summarizes all instruction files, skill directories, and skipped entries from Sync.
type Result struct {
	InstructionFiles []string
	SkillDirs        []string
	SkippedSkills    []string
	SkippedScripts   []string
	SkillsSynced     int
	ExcludeFile      string
	ExcludeEntries   []string
	DryRun           bool
	Check            bool
	InSync           bool
	Targets          []TargetState
	Exclude          *ExcludeState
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

// Sync writes merged instructions and active skill directories to the requested agent targets.
// Existing skill directories not marked with .relic-managed are preserved unless Force is true.
// scripts/ folders and executable/script files are skipped unless AllowScripts is true.
// When DryRun is true, no files, directories, exclude blocks, or state records are modified.
func Sync(brain *skill.Brain, opts Options) (*Result, error) {
	if brain == nil {
		return nil, fmt.Errorf("brain cannot be nil")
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

	readOnly := opts.DryRun || opts.Check
	res := &Result{
		DryRun:  opts.DryRun,
		Check:   opts.Check,
		InSync:  true,
		Targets: []TargetState{},
	}
	syncedSkillNames := make(map[string]bool)
	newFileHashes := make(map[string]string)

	for _, target := range instrTargets {
		if readOnly {
			state, checkErr := checkInstructionFile(target.path, combined, target.format, opts.Diff)
			if checkErr != nil {
				return nil, checkErr
			}
			res.Targets = append(res.Targets, state)
			res.InstructionFiles = append(res.InstructionFiles, target.path)
			if state.Status != StatusUpToDate {
				res.InSync = false
			}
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
		res.Targets = append(res.Targets, TargetState{
			Kind:   "instruction",
			Path:   target.path,
			Status: StatusUpToDate,
		})
	}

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
			if filepath.Clean(srcDir) == filepath.Clean(dstDir) {
				continue
			}

			canReplace, skipReason, checkErr := checkDestinationOwnership(dstDir, opts.Force)
			if checkErr != nil {
				return nil, fmt.Errorf("inspect skill target %q: %w", dstDir, checkErr)
			}
			if !canReplace {
				res.SkippedSkills = append(res.SkippedSkills, fmt.Sprintf("%s (%s)", dstDir, skipReason))
				res.Targets = append(res.Targets, TargetState{
					Kind:      "skill",
					Path:      dstDir,
					SkillName: s.Name,
					Status:    StatusSkipped,
					Reason:    skipReason,
				})
				res.InSync = false
				continue
			}

			var skipped []string
			var syncErr error
			if readOnly {
				var state TargetState
				state, skipped, syncErr = checkSkillDir(srcDir, dstDir, s.Name, opts.AllowScripts, opts.Diff)
				if syncErr != nil {
					return nil, fmt.Errorf("check skill %q at %q: %w", s.Name, dstDir, syncErr)
				}
				res.Targets = append(res.Targets, state)
				if state.Status != StatusUpToDate {
					res.InSync = false
				}
			} else {
				skipped, syncErr = syncSkillDir(srcDir, dstDir, opts.AllowScripts)
				if syncErr != nil {
					return nil, fmt.Errorf("sync skill %q to %q: %w", s.Name, dstDir, syncErr)
				}
				res.Targets = append(res.Targets, TargetState{
					Kind:      "skill",
					Path:      dstDir,
					SkillName: s.Name,
					Status:    StatusUpToDate,
				})
			}
			res.SkillDirs = append(res.SkillDirs, dstDir)
			res.SkippedScripts = append(res.SkippedScripts, skipped...)
			syncedSkillNames[s.Name] = true
		}
	}

	res.SkillsSynced = len(syncedSkillNames)
	res.SkippedScripts = dedupeStrings(res.SkippedScripts)
	sort.Strings(res.InstructionFiles)
	sort.Strings(res.SkillDirs)
	sort.Strings(res.SkippedSkills)
	sort.Strings(res.SkippedScripts)
	sort.Slice(res.Targets, func(i, j int) bool {
		if res.Targets[i].Kind != res.Targets[j].Kind {
			return res.Targets[i].Kind < res.Targets[j].Kind
		}
		return res.Targets[i].Path < res.Targets[j].Path
	})

	if readOnly {
		if opts.Exclude && scope == ScopeProject {
			targetDir := strings.TrimPrefix(stateKey, "project:")
			if gitops.IsGitRepo(targetDir) {
				excludeInstr := res.InstructionFiles
				excludeSkills := res.SkillDirs
				if syncState, stateErr := config.LoadSyncState(); stateErr == nil {
					if prev, ok := syncState.Targets[stateKey]; ok {
						excludeInstr = dedupeStrings(append(slices.Clone(prev.InstructionFiles), excludeInstr...))
						excludeSkills = dedupeStrings(append(slices.Clone(prev.SkillDirs), excludeSkills...))
					}
				}
				excludeState, exErr := checkGitExclude(targetDir, excludeInstr, excludeSkills, opts.Diff)
				if exErr != nil {
					return nil, exErr
				}
				res.Exclude = excludeState
				res.ExcludeFile = excludeState.Path
				res.ExcludeEntries = excludeState.Entries
				if excludeState.Status != StatusUpToDate {
					res.InSync = false
				}
			}
		}
		return res, nil
	}

	syncState, stateErr := config.LoadSyncState()
	if stateErr != nil {
		return nil, fmt.Errorf("load sync state: %w", stateErr)
	}
	prev := syncState.Targets[stateKey]
	mergedInstr := dedupeStrings(append(prev.InstructionFiles, res.InstructionFiles...))
	mergedSkills := dedupeStrings(append(prev.SkillDirs, res.SkillDirs...))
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

	if opts.Exclude && scope == ScopeProject {
		targetDir := strings.TrimPrefix(stateKey, "project:")
		if gitops.IsGitRepo(targetDir) {
			excludeFile, patterns, exErr := applyGitExclude(targetDir, mergedInstr, mergedSkills)
			if exErr != nil {
				return nil, exErr
			}
			res.ExcludeFile = excludeFile
			res.ExcludeEntries = patterns
			res.Exclude = &ExcludeState{
				Path:    excludeFile,
				Status:  StatusUpToDate,
				Entries: patterns,
			}
		}
	}

	return res, nil
}

// Unsync removes Relic-managed instruction blocks, skill directories owned by Relic
// (containing .relic-managed and recorded in sync-state.json), unmodified Cursor relic.mdc
// files matching their recorded SHA-256 hash, and Relic's block in .git/info/exclude.
func Unsync(opts Options) (*UnsyncResult, error) {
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
		excludePath, exErr := gitops.ExcludeFile(targetBase)
		if exErr != nil {
			return nil, exErr
		}
		data, readErr := os.ReadFile(excludePath)
		if readErr != nil && !os.IsNotExist(readErr) {
			return nil, fmt.Errorf("read %q: %w", excludePath, readErr)
		}
		if readErr == nil {
			cleaned, changed := removeMarkedBlock(strings.ReplaceAll(string(data), "\r\n", "\n"), excludeStartMarker, excludeEndMarker)
			if changed {
				if !opts.DryRun {
					if err := os.WriteFile(excludePath, []byte(cleaned), 0o644); err != nil {
						return nil, fmt.Errorf("write %q: %w", excludePath, err)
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

func checkGitExclude(targetDir string, instrFiles, skillDirs []string, includeDiff bool) (*ExcludeState, error) {
	excludeFile, patterns, err := computeGitExclude(targetDir, instrFiles, skillDirs)
	if err != nil {
		return nil, err
	}
	state := &ExcludeState{
		Path:    excludeFile,
		Status:  StatusUpToDate,
		Entries: patterns,
	}
	if len(patterns) == 0 {
		return state, nil
	}
	if info, statErr := os.Lstat(excludeFile); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing to write through symlink %q", excludeFile)
	}

	block := excludeStartMarker + "\n" + strings.Join(patterns, "\n") + "\n" + excludeEndMarker
	data, readErr := os.ReadFile(excludeFile)
	if readErr != nil {
		if os.IsNotExist(readErr) {
			state.Status = StatusMissing
			return state, nil
		}
		return nil, fmt.Errorf("read %q: %w", excludeFile, readErr)
	}

	existing := strings.ReplaceAll(string(data), "\r\n", "\n")
	expected := upsertMarkedBlock(existing, block, excludeStartMarker, excludeEndMarker)
	if sha256Hex(data) != sha256Hex([]byte(expected)) {
		state.Status = StatusModified
		if includeDiff {
			state.Diff = unifiedDiff(excludeFile, string(data), expected)
		}
	}
	return state, nil
}

func applyGitExclude(targetDir string, instrFiles, skillDirs []string) (string, []string, error) {
	excludeFile, patterns, err := computeGitExclude(targetDir, instrFiles, skillDirs)
	if err != nil {
		return "", nil, err
	}
	if len(patterns) == 0 {
		return excludeFile, nil, nil
	}

	if err := os.MkdirAll(filepath.Dir(excludeFile), 0o755); err != nil {
		return "", nil, fmt.Errorf("create git exclude dir: %w", err)
	}
	if info, statErr := os.Lstat(excludeFile); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", nil, fmt.Errorf("refusing to write through symlink %q", excludeFile)
	}
	block := excludeStartMarker + "\n" + strings.Join(patterns, "\n") + "\n" + excludeEndMarker

	existing := ""
	if data, readErr := os.ReadFile(excludeFile); readErr == nil {
		existing = strings.ReplaceAll(string(data), "\r\n", "\n")
	} else if !os.IsNotExist(readErr) {
		return "", nil, fmt.Errorf("read %q: %w", excludeFile, readErr)
	}

	updated := upsertMarkedBlock(existing, block, excludeStartMarker, excludeEndMarker)
	if err := os.WriteFile(excludeFile, []byte(updated), 0o644); err != nil {
		return "", nil, fmt.Errorf("write %q: %w", excludeFile, err)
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

func renderInstructionContent(existingBytes []byte, exists bool, combined, format string) []byte {
	if format == "cursor-mdc" {
		return []byte(cursorRuleHeader + "\n\n" + strings.TrimSpace(combined) + "\n")
	}
	managedBlock := relicStartMarker + "\n" + strings.TrimSpace(combined) + "\n" + relicEndMarker
	if !exists {
		return []byte(managedBlock + "\n")
	}
	existing := strings.ReplaceAll(string(existingBytes), "\r\n", "\n")
	return []byte(upsertMarkedBlock(existing, managedBlock, relicStartMarker, relicEndMarker))
}

func checkInstructionFile(path, combined, format string, includeDiff bool) (TargetState, error) {
	if err := validateInstructionContent(combined); err != nil {
		return TargetState{}, err
	}
	info, statErr := os.Lstat(path)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return TargetState{
				Kind:   "instruction",
				Path:   path,
				Status: StatusMissing,
			}, nil
		}
		return TargetState{}, fmt.Errorf("stat %q: %w", path, statErr)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return TargetState{}, fmt.Errorf("refusing to write through symlink %q", path)
	}
	if info.IsDir() {
		return TargetState{}, fmt.Errorf("read %q: path is a directory", path)
	}

	existingBytes, err := os.ReadFile(path)
	if err != nil {
		return TargetState{}, fmt.Errorf("read %q: %w", path, err)
	}
	expectedBytes := renderInstructionContent(existingBytes, true, combined, format)
	if sha256Hex(existingBytes) == sha256Hex(expectedBytes) {
		return TargetState{
			Kind:   "instruction",
			Path:   path,
			Status: StatusUpToDate,
		}, nil
	}

	state := TargetState{
		Kind:   "instruction",
		Path:   path,
		Status: StatusModified,
	}
	if includeDiff {
		state.Diff = unifiedDiff(path, string(existingBytes), string(expectedBytes))
	}
	return state, nil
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

	var existingBytes []byte
	exists := false
	if format != "cursor-mdc" {
		data, err := os.ReadFile(path)
		if err != nil {
			if !os.IsNotExist(err) {
				return "", fmt.Errorf("read %q: %w", path, err)
			}
		} else {
			existingBytes = data
			exists = true
		}
	}

	content := renderInstructionContent(existingBytes, exists, combined, format)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return "", fmt.Errorf("write %q: %w", path, err)
	}
	return sha256Hex(content), nil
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

func checkSkillDir(srcDir, dstDir, skillName string, allowScripts, includeDiff bool) (TargetState, []string, error) {
	realSrc, err := filepath.EvalSymlinks(srcDir)
	if err != nil {
		return TargetState{}, nil, fmt.Errorf("resolve skill directory %q: %w", srcDir, err)
	}

	expectedSrcPaths := make(map[string]string)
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
		expectedSrcPaths[relSlash] = path
		return nil
	})
	if err != nil {
		return TargetState{}, nil, err
	}

	expectedKeys := make([]string, 0, len(expectedSrcPaths)+1)
	for rel := range expectedSrcPaths {
		expectedKeys = append(expectedKeys, rel)
	}
	expectedKeys = append(expectedKeys, ManagedMarkerFile)
	sort.Strings(expectedKeys)

	state := TargetState{
		Kind:      "skill",
		Path:      dstDir,
		SkillName: skillName,
		Status:    StatusUpToDate,
	}

	_, statErr := os.Lstat(dstDir)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			state.Status = StatusMissing
			state.MissingFiles = expectedKeys
			return state, skipped, nil
		}
		return TargetState{}, nil, fmt.Errorf("stat %q: %w", dstDir, statErr)
	}

	type actualEntry struct {
		path      string
		isSymlink bool
	}
	actualFiles := make(map[string]actualEntry)
	err = filepath.WalkDir(dstDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(dstDir, path)
		if err != nil || rel == "." {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if d.Type()&os.ModeSymlink != 0 {
			actualFiles[relSlash] = actualEntry{path: path, isSymlink: true}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		actualFiles[relSlash] = actualEntry{path: path}
		return nil
	})
	if err != nil {
		return TargetState{}, nil, fmt.Errorf("walk destination %q: %w", dstDir, err)
	}

	for _, rel := range expectedKeys {
		actual, exists := actualFiles[rel]
		if !exists {
			state.MissingFiles = append(state.MissingFiles, rel)
			continue
		}
		if actual.isSymlink {
			state.ModifiedFiles = append(state.ModifiedFiles, rel)
			continue
		}

		var expectedBytes []byte
		if rel == ManagedMarkerFile {
			expectedBytes = []byte(managedMarkerContent)
		} else {
			var readErr error
			expectedBytes, readErr = os.ReadFile(expectedSrcPaths[rel])
			if readErr != nil {
				return TargetState{}, nil, fmt.Errorf("read source skill file %q: %w", expectedSrcPaths[rel], readErr)
			}
		}

		actualBytes, readErr := os.ReadFile(actual.path)
		if readErr != nil {
			return TargetState{}, nil, fmt.Errorf("read destination skill file %q: %w", actual.path, readErr)
		}

		if sha256Hex(actualBytes) != sha256Hex(expectedBytes) {
			state.ModifiedFiles = append(state.ModifiedFiles, rel)
			if includeDiff && isUTF8Text(actualBytes) && isUTF8Text(expectedBytes) {
				if diffText := unifiedDiff(actual.path, string(actualBytes), string(expectedBytes)); diffText != "" {
					state.FileDiffs = append(state.FileDiffs, FileDiff{
						Path: actual.path,
						Diff: diffText,
					})
				}
			}
		}
	}

	for rel := range actualFiles {
		if rel == ManagedMarkerFile {
			continue
		}
		if _, ok := expectedSrcPaths[rel]; !ok {
			state.ExtraFiles = append(state.ExtraFiles, rel)
		}
	}
	sort.Strings(state.MissingFiles)
	sort.Strings(state.ModifiedFiles)
	sort.Strings(state.ExtraFiles)

	if len(state.MissingFiles) > 0 || len(state.ModifiedFiles) > 0 || len(state.ExtraFiles) > 0 {
		state.Status = StatusModified
	}
	return state, skipped, nil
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
		_ = os.Rename(backupDir, dstDir)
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
