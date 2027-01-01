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
	"gopkg.in/yaml.v3"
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

// Result summarizes all instruction files, skill directories, command/agent files, and skipped entries from Sync.
type Result struct {
	InstructionFiles []string
	SkillDirs        []string
	CommandFiles     []string
	AgentFiles       []string
	SkippedSkills    []string
	SkippedCommands  []string
	SkippedAgents    []string
	SkippedScripts   []string
	SkillsSynced     int
	CommandsSynced   int
	AgentsSynced     int
	ExcludeFile      string
	ExcludeEntries   []string
	DryRun           bool
}

// UnsyncResult summarizes all instruction files, skill dirs, command/agent files, skipped unmanaged/modified entries,
// and exclude blocks processed during Unsync.
type UnsyncResult struct {
	RemovedFiles        []string
	CleanedFiles        []string
	SkippedFiles        []string
	RemovedDirs         []string
	SkippedDirs         []string
	RemovedCommandFiles []string
	RemovedAgentFiles   []string
	SkippedCommandFiles []string
	SkippedAgentFiles   []string
	ExcludeCleaned      bool
	DryRun              bool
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
	path             string
	format           string
	fallbackCommands bool
	fallbackAgents   bool
}

type nativeFileTarget struct {
	dir    string
	format string // "markdown" or "toml"
}

type resolvedTargets struct {
	scope          Scope
	stateKey       string
	targetBase     string
	instrTargets   []instructionTarget
	skillRoots     []string
	commandTargets []nativeFileTarget
	agentTargets   []nativeFileTarget
}

func resolveTargets(opts Options, skipPath string) (resolvedTargets, error) {
	scope := opts.Scope
	if scope == "" {
		scope = ScopeProject
	}
	if scope != ScopeProject && scope != ScopeGlobal {
		return resolvedTargets{}, fmt.Errorf("unsupported sync scope %q", scope)
	}

	agents := opts.Agents
	if len(agents) == 0 {
		agents = DefaultAgents
	}

	var stateKey, targetBase string
	targetDir := opts.TargetDir
	if scope == ScopeProject {
		if strings.TrimSpace(targetDir) == "" {
			cwd, wdErr := os.Getwd()
			if wdErr != nil {
				return resolvedTargets{}, fmt.Errorf("get working directory: %w", wdErr)
			}
			targetDir = cwd
		}
		abs, absErr := filepath.Abs(targetDir)
		if absErr != nil {
			return resolvedTargets{}, fmt.Errorf("resolve target directory: %w", absErr)
		}
		targetDir = filepath.Clean(abs)
		targetBase = targetDir
		stateKey = "project:" + targetDir
	}

	homeDir := opts.HomeDir
	if scope == ScopeGlobal {
		if strings.TrimSpace(homeDir) == "" {
			h, hErr := os.UserHomeDir()
			if hErr != nil {
				return resolvedTargets{}, fmt.Errorf("get home directory: %w", hErr)
			}
			homeDir = h
		}
		abs, absErr := filepath.Abs(homeDir)
		if absErr != nil {
			return resolvedTargets{}, fmt.Errorf("resolve home directory: %w", absErr)
		}
		homeDir = filepath.Clean(abs)
		targetBase = homeDir
		stateKey = "global:" + homeDir
	}

	var instrTargets []instructionTarget
	var skillRoots []string
	var commandTargets []nativeFileTarget
	var agentTargets []nativeFileTarget

	instrIdx := make(map[string]int)
	seenSkillRoot := make(map[string]bool)
	seenCommandDir := make(map[string]bool)
	seenAgentDir := make(map[string]bool)

	addInstr := func(path, format string, fallbackCommands, fallbackAgents bool) {
		clean := filepath.Clean(path)
		if skipPath != "" && clean == filepath.Clean(skipPath) {
			return
		}
		if idx, ok := instrIdx[clean]; ok {
			instrTargets[idx].fallbackCommands = instrTargets[idx].fallbackCommands || fallbackCommands
			instrTargets[idx].fallbackAgents = instrTargets[idx].fallbackAgents || fallbackAgents
			return
		}
		instrIdx[clean] = len(instrTargets)
		instrTargets = append(instrTargets, instructionTarget{
			path:             clean,
			format:           format,
			fallbackCommands: fallbackCommands,
			fallbackAgents:   fallbackAgents,
		})
	}
	addSkillRoot := func(dir string) {
		clean := filepath.Clean(dir)
		if !seenSkillRoot[clean] {
			seenSkillRoot[clean] = true
			skillRoots = append(skillRoots, clean)
		}
	}
	addCommandTarget := func(dir, format string) {
		clean := filepath.Clean(dir)
		if !seenCommandDir[clean] {
			seenCommandDir[clean] = true
			commandTargets = append(commandTargets, nativeFileTarget{dir: clean, format: format})
		}
	}
	addAgentTarget := func(dir, format string) {
		clean := filepath.Clean(dir)
		if !seenAgentDir[clean] {
			seenAgentDir[clean] = true
			agentTargets = append(agentTargets, nativeFileTarget{dir: clean, format: format})
		}
	}

	for _, agent := range agents {
		switch scope {
		case ScopeProject:
			switch agent {
			case AgentCodex:
				addInstr(filepath.Join(targetDir, "AGENTS.md"), "markdown", true, false)
				addSkillRoot(filepath.Join(targetDir, ".agents", "skills"))
				addAgentTarget(filepath.Join(targetDir, ".codex", "agents"), "toml")
			case AgentAntigravity:
				addInstr(filepath.Join(targetDir, "AGENTS.md"), "markdown", true, true)
				addSkillRoot(filepath.Join(targetDir, ".agents", "skills"))
			case AgentClaude:
				addInstr(filepath.Join(targetDir, "CLAUDE.md"), "markdown", false, false)
				addSkillRoot(filepath.Join(targetDir, ".claude", "skills"))
				addCommandTarget(filepath.Join(targetDir, ".claude", "commands"), "markdown")
				addAgentTarget(filepath.Join(targetDir, ".claude", "agents"), "markdown")
			case AgentCursor:
				addInstr(filepath.Join(targetDir, ".cursor", "rules", "relic.mdc"), "cursor-mdc", false, false)
				addSkillRoot(filepath.Join(targetDir, ".cursor", "skills"))
				addCommandTarget(filepath.Join(targetDir, ".cursor", "commands"), "markdown")
				addAgentTarget(filepath.Join(targetDir, ".cursor", "agents"), "markdown")
			}
		case ScopeGlobal:
			switch agent {
			case AgentCodex:
				addInstr(filepath.Join(homeDir, ".codex", "AGENTS.md"), "markdown", true, false)
				addSkillRoot(filepath.Join(homeDir, ".agents", "skills"))
				addAgentTarget(filepath.Join(homeDir, ".codex", "agents"), "toml")
			case AgentClaude:
				addInstr(filepath.Join(homeDir, ".claude", "CLAUDE.md"), "markdown", false, false)
				addSkillRoot(filepath.Join(homeDir, ".claude", "skills"))
				addCommandTarget(filepath.Join(homeDir, ".claude", "commands"), "markdown")
				addAgentTarget(filepath.Join(homeDir, ".claude", "agents"), "markdown")
			case AgentCursor:
				addSkillRoot(filepath.Join(homeDir, ".cursor", "skills"))
				addCommandTarget(filepath.Join(homeDir, ".cursor", "commands"), "markdown")
				addAgentTarget(filepath.Join(homeDir, ".cursor", "agents"), "markdown")
			case AgentAntigravity:
				addInstr(filepath.Join(homeDir, ".gemini", "GEMINI.md"), "markdown", true, true)
				addSkillRoot(filepath.Join(homeDir, ".gemini", "config", "skills"))
			}
		}
	}

	return resolvedTargets{
		scope:          scope,
		stateKey:       stateKey,
		targetBase:     targetBase,
		instrTargets:   instrTargets,
		skillRoots:     skillRoots,
		commandTargets: commandTargets,
		agentTargets:   agentTargets,
	}, nil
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

	targets, err := resolveTargets(opts, brain.AgentsPath)
	if err != nil {
		return nil, err
	}
	scope := targets.scope
	stateKey := targets.stateKey
	instrTargets := targets.instrTargets
	skillRoots := targets.skillRoots

	skills := selectSkills(brain.Skills, opts.Profile)
	commands := selectCommands(brain.Commands, opts.Profile)
	subagents := selectAgents(brain.Agents, opts.Profile)

	syncState, stateErr := config.LoadSyncState()
	if stateErr != nil {
		return nil, fmt.Errorf("load sync state: %w", stateErr)
	}
	prev := syncState.Targets[stateKey]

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

	res := &Result{DryRun: opts.DryRun}
	syncedSkillNames := make(map[string]bool)
	syncedCommandNames := make(map[string]bool)
	syncedAgentNames := make(map[string]bool)
	newFileHashes := make(map[string]string)

	for _, target := range instrTargets {
		targetContent := combined
		if fallback := renderFallbackCatalog(commands, subagents, target.fallbackCommands, target.fallbackAgents); fallback != "" {
			if strings.TrimSpace(targetContent) != "" {
				targetContent = strings.TrimRight(targetContent, "\n") + "\n\n---\n\n" + fallback
			} else {
				targetContent = fallback
			}
		}
		if err := validateInstructionContent(targetContent); err != nil {
			return nil, err
		}
		if opts.DryRun {
			if info, statErr := os.Lstat(target.path); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
				return nil, fmt.Errorf("refusing to write through symlink %q", target.path)
			}
			res.InstructionFiles = append(res.InstructionFiles, target.path)
			continue
		}
		writtenHash, writeErr := writeInstructionFile(target.path, targetContent, target.format)
		if writeErr != nil {
			return nil, writeErr
		}
		if target.format == "cursor-mdc" {
			newFileHashes[filepath.Clean(target.path)] = writtenHash
		}
		res.InstructionFiles = append(res.InstructionFiles, target.path)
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

	for _, cmdTarget := range targets.commandTargets {
		for _, c := range commands {
			if err := validateSkillNameForPath(c.Name); err != nil {
				return nil, err
			}
			dstPath := filepath.Join(cmdTarget.dir, c.Name+".md")
			if !config.IsWithinDir(cmdTarget.dir, dstPath) || !config.IsWithinDir(targets.targetBase, dstPath) {
				return nil, fmt.Errorf("refusing to sync command %q outside %q", c.Name, cmdTarget.dir)
			}
			if c.FilePath != "" && filepath.Clean(c.FilePath) == filepath.Clean(dstPath) {
				continue
			}
			if err := ensureNoSymlinkPath(targets.targetBase, dstPath); err != nil {
				return nil, err
			}

			canWrite, skipReason, checkErr := checkFileOwnership(dstPath, prev.FileHashes, opts.Force)
			if checkErr != nil {
				return nil, fmt.Errorf("inspect command target %q: %w", dstPath, checkErr)
			}
			if !canWrite {
				res.SkippedCommands = append(res.SkippedCommands, fmt.Sprintf("%s (%s)", dstPath, skipReason))
				continue
			}

			rendered, renderErr := renderMarkdownCommand(c)
			if renderErr != nil {
				return nil, fmt.Errorf("render command %q: %w", c.Name, renderErr)
			}
			if len(rendered) > skill.MaxMarkdownBytes {
				return nil, fmt.Errorf("rendered command %q exceeds maximum size of %d bytes", c.Name, skill.MaxMarkdownBytes)
			}

			if !opts.DryRun {
				writtenHash, writeErr := writeManagedFile(dstPath, rendered)
				if writeErr != nil {
					return nil, fmt.Errorf("sync command %q to %q: %w", c.Name, dstPath, writeErr)
				}
				newFileHashes[filepath.Clean(dstPath)] = writtenHash
			}
			res.CommandFiles = append(res.CommandFiles, dstPath)
			syncedCommandNames[c.Name] = true
		}
	}

	for _, agentTarget := range targets.agentTargets {
		for _, a := range subagents {
			if err := validateSkillNameForPath(a.Name); err != nil {
				return nil, err
			}
			ext := ".md"
			if agentTarget.format == "toml" {
				ext = ".toml"
			}
			dstPath := filepath.Join(agentTarget.dir, a.Name+ext)
			if !config.IsWithinDir(agentTarget.dir, dstPath) || !config.IsWithinDir(targets.targetBase, dstPath) {
				return nil, fmt.Errorf("refusing to sync subagent %q outside %q", a.Name, agentTarget.dir)
			}
			if a.FilePath != "" && filepath.Clean(a.FilePath) == filepath.Clean(dstPath) {
				continue
			}
			if err := ensureNoSymlinkPath(targets.targetBase, dstPath); err != nil {
				return nil, err
			}

			canWrite, skipReason, checkErr := checkFileOwnership(dstPath, prev.FileHashes, opts.Force)
			if checkErr != nil {
				return nil, fmt.Errorf("inspect subagent target %q: %w", dstPath, checkErr)
			}
			if !canWrite {
				res.SkippedAgents = append(res.SkippedAgents, fmt.Sprintf("%s (%s)", dstPath, skipReason))
				continue
			}

			var rendered []byte
			var renderErr error
			if agentTarget.format == "toml" {
				rendered = []byte(renderCodexAgentTOML(a))
			} else {
				rendered, renderErr = renderMarkdownAgent(a)
			}
			if renderErr != nil {
				return nil, fmt.Errorf("render subagent %q: %w", a.Name, renderErr)
			}
			if len(rendered) > skill.MaxMarkdownBytes {
				return nil, fmt.Errorf("rendered subagent %q exceeds maximum size of %d bytes", a.Name, skill.MaxMarkdownBytes)
			}

			if !opts.DryRun {
				writtenHash, writeErr := writeManagedFile(dstPath, rendered)
				if writeErr != nil {
					return nil, fmt.Errorf("sync subagent %q to %q: %w", a.Name, dstPath, writeErr)
				}
				newFileHashes[filepath.Clean(dstPath)] = writtenHash
			}
			res.AgentFiles = append(res.AgentFiles, dstPath)
			syncedAgentNames[a.Name] = true
		}
	}

	res.SkillsSynced = len(syncedSkillNames)
	res.CommandsSynced = len(syncedCommandNames)
	res.AgentsSynced = len(syncedAgentNames)
	res.SkippedScripts = dedupeStrings(res.SkippedScripts)
	sort.Strings(res.InstructionFiles)
	sort.Strings(res.SkillDirs)
	sort.Strings(res.CommandFiles)
	sort.Strings(res.AgentFiles)
	sort.Strings(res.SkippedSkills)
	sort.Strings(res.SkippedCommands)
	sort.Strings(res.SkippedAgents)
	sort.Strings(res.SkippedScripts)

	if opts.DryRun {
		if opts.Exclude && scope == ScopeProject {
			targetDir := strings.TrimPrefix(stateKey, "project:")
			if gitops.IsGitRepo(targetDir) {
				excludeFile, patterns, exErr := computeGitExclude(targetDir, res.InstructionFiles, res.SkillDirs, res.CommandFiles, res.AgentFiles)
				if exErr != nil {
					return nil, exErr
				}
				res.ExcludeFile = excludeFile
				res.ExcludeEntries = patterns
			}
		}
		return res, nil
	}

	mergedInstr := dedupeStrings(append(prev.InstructionFiles, res.InstructionFiles...))
	mergedSkills := dedupeStrings(append(prev.SkillDirs, res.SkillDirs...))
	mergedCommands := dedupeStrings(append(prev.CommandFiles, res.CommandFiles...))
	mergedAgents := dedupeStrings(append(prev.AgentFiles, res.AgentFiles...))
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
		CommandFiles:     mergedCommands,
		AgentFiles:       mergedAgents,
		FileHashes:       mergedHashes,
		Excluded:         prev.Excluded || opts.Exclude,
	}
	if err := config.SaveSyncState(syncState); err != nil {
		return nil, fmt.Errorf("save sync state: %w", err)
	}

	if opts.Exclude && scope == ScopeProject {
		targetDir := strings.TrimPrefix(stateKey, "project:")
		if gitops.IsGitRepo(targetDir) {
			excludeFile, patterns, exErr := applyGitExclude(targetDir, mergedInstr, mergedSkills, mergedCommands, mergedAgents)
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
// (containing .relic-managed and recorded in sync-state.json), unmodified Cursor relic.mdc,
// command, and subagent files matching their recorded SHA-256 hash, and Relic's block in .git/info/exclude.
func Unsync(opts Options) (*UnsyncResult, error) {
	if !opts.DryRun {
		syncMu.Lock()
		defer syncMu.Unlock()
	}

	targets, err := resolveTargets(opts, "")
	if err != nil {
		return nil, err
	}
	scope := targets.scope
	stateKey := targets.stateKey
	instrTargets := targets.instrTargets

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

	removedCmds, skippedCmds, err := unsyncManagedFiles(targetBase, record.CommandFiles, record.FileHashes, opts.DryRun, "command")
	if err != nil {
		return nil, err
	}
	res.RemovedCommandFiles = append(res.RemovedCommandFiles, removedCmds...)
	res.SkippedCommandFiles = append(res.SkippedCommandFiles, skippedCmds...)

	removedAgents, skippedAgents, err := unsyncManagedFiles(targetBase, record.AgentFiles, record.FileHashes, opts.DryRun, "subagent")
	if err != nil {
		return nil, err
	}
	res.RemovedAgentFiles = append(res.RemovedAgentFiles, removedAgents...)
	res.SkippedAgentFiles = append(res.SkippedAgentFiles, skippedAgents...)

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
	sort.Strings(res.RemovedCommandFiles)
	sort.Strings(res.RemovedAgentFiles)
	sort.Strings(res.SkippedCommandFiles)
	sort.Strings(res.SkippedAgentFiles)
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

func computeGitExclude(targetDir string, instrFiles, skillDirs, commandFiles, agentFiles []string) (string, []string, error) {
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
	for _, f := range commandFiles {
		addRel(f, false)
	}
	for _, f := range agentFiles {
		addRel(f, false)
	}
	patterns = dedupeStrings(patterns)
	sort.Strings(patterns)
	return excludeFile, patterns, nil
}

func applyGitExclude(targetDir string, instrFiles, skillDirs, commandFiles, agentFiles []string) (string, []string, error) {
	excludeFile, patterns, err := computeGitExclude(targetDir, instrFiles, skillDirs, commandFiles, agentFiles)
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

func selectCommands(commands []*skill.Command, profile string) []*skill.Command {
	targetProfile := strings.TrimSpace(profile)
	var out []*skill.Command
	for _, c := range commands {
		if targetProfile != "" && !slices.Contains(c.Profiles, targetProfile) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func selectAgents(agents []*skill.Agent, profile string) []*skill.Agent {
	targetProfile := strings.TrimSpace(profile)
	var out []*skill.Agent
	for _, a := range agents {
		if targetProfile != "" && !slices.Contains(a.Profiles, targetProfile) {
			continue
		}
		out = append(out, a)
	}
	return out
}

type nativeMarkdownFrontmatter struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Model       string   `yaml:"model,omitempty"`
	Tools       []string `yaml:"tools,omitempty"`
}

func renderMarkdownCommand(c *skill.Command) ([]byte, error) {
	return renderNativeMarkdown(nativeMarkdownFrontmatter{
		Name:        c.Name,
		Description: strings.TrimSpace(c.Description),
		Model:       strings.TrimSpace(c.Model),
		Tools:       c.Tools,
	}, c.Body)
}

func renderMarkdownAgent(a *skill.Agent) ([]byte, error) {
	return renderNativeMarkdown(nativeMarkdownFrontmatter{
		Name:        a.Name,
		Description: strings.TrimSpace(a.Description),
		Model:       strings.TrimSpace(a.Model),
		Tools:       a.Tools,
	}, a.Body)
}

func renderNativeMarkdown(fm nativeMarkdownFrontmatter, body string) ([]byte, error) {
	header, err := yaml.Marshal(fm)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString("---\n")
	b.Write(header)
	if !bytes.HasSuffix(header, []byte("\n")) {
		b.WriteByte('\n')
	}
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimSpace(body))
	b.WriteByte('\n')
	return []byte(b.String()), nil
}

func renderFallbackCatalog(commands []*skill.Command, agents []*skill.Agent, includeCommands, includeAgents bool) string {
	var sections []string

	if includeCommands && len(commands) > 0 {
		var b strings.Builder
		b.WriteString("## Commands\n\n")
		for _, c := range commands {
			desc := strings.Join(strings.Fields(c.Description), " ")
			fmt.Fprintf(&b, "- `/%s`: %s\n", c.Name, desc)
		}
		sections = append(sections, strings.TrimRight(b.String(), "\n"))
	}

	if includeAgents && len(agents) > 0 {
		var b strings.Builder
		b.WriteString("## Subagents\n\n")
		for _, a := range agents {
			desc := strings.Join(strings.Fields(a.Description), " ")
			var meta []string
			if model := strings.TrimSpace(a.Model); model != "" {
				meta = append(meta, fmt.Sprintf("model: `%s`", model))
			}
			if len(a.Tools) > 0 {
				meta = append(meta, fmt.Sprintf("tools: `%s`", strings.Join(a.Tools, ", ")))
			}
			if len(meta) > 0 {
				fmt.Fprintf(&b, "- `%s` (%s): %s\n", a.Name, strings.Join(meta, "; "), desc)
			} else {
				fmt.Fprintf(&b, "- `%s`: %s\n", a.Name, desc)
			}
		}
		sections = append(sections, strings.TrimRight(b.String(), "\n"))
	}

	if len(sections) == 0 {
		return ""
	}
	return strings.Join(sections, "\n\n") + "\n"
}

func ensureNoSymlinkPath(base, target string) error {
	cleanBase := filepath.Clean(base)
	cleanTarget := filepath.Clean(target)
	if !config.IsWithinDir(cleanBase, cleanTarget) {
		return fmt.Errorf("refusing to write outside %q: %q", cleanBase, cleanTarget)
	}
	rel, err := filepath.Rel(cleanBase, cleanTarget)
	if err != nil {
		return err
	}
	if rel == "." {
		return nil
	}
	cur := cleanBase
	for _, seg := range strings.Split(rel, string(os.PathSeparator)) {
		if seg == "" || seg == "." {
			continue
		}
		cur = filepath.Join(cur, seg)
		info, statErr := os.Lstat(cur)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				return nil
			}
			return fmt.Errorf("stat %q: %w", cur, statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to write through symlink %q", cur)
		}
	}
	return nil
}

func checkFileOwnership(dstPath string, prevHashes map[string]string, force bool) (canWrite bool, skipReason string, err error) {
	info, statErr := os.Lstat(dstPath)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return true, "", nil
		}
		return false, "", statErr
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, "destination is a symlink", nil
	}
	if info.IsDir() {
		return false, "destination exists and is a directory", nil
	}

	expectedHash := ""
	if prevHashes != nil {
		expectedHash = prevHashes[filepath.Clean(dstPath)]
	}
	if expectedHash != "" {
		rawBytes, readErr := os.ReadFile(dstPath)
		if readErr != nil {
			return false, "", readErr
		}
		if sha256Hex(rawBytes) == expectedHash {
			return true, "", nil
		}
		if force {
			return true, "", nil
		}
		return false, "existing file was modified locally; pass --force to overwrite", nil
	}

	if force {
		return true, "", nil
	}
	return false, "existing file is not managed by Relic; pass --force to overwrite", nil
}

func writeManagedFile(path string, content []byte) (string, error) {
	if info, statErr := os.Lstat(path); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing to write through symlink %q", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("create directory for %q: %w", path, err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return "", fmt.Errorf("write %q: %w", path, err)
	}
	return sha256Hex(content), nil
}

func unsyncManagedFiles(targetBase string, trackedFiles []string, hashes map[string]string, dryRun bool, kind string) (removed []string, skipped []string, err error) {
	for _, filePath := range dedupeStrings(trackedFiles) {
		cleanPath := filepath.Clean(filePath)
		if !config.IsWithinDir(targetBase, cleanPath) || cleanPath == filepath.Clean(targetBase) {
			continue
		}
		info, statErr := os.Lstat(cleanPath)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				continue
			}
			return nil, nil, fmt.Errorf("stat %s %q: %w", kind, cleanPath, statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
			skipped = append(skipped, fmt.Sprintf("%s (symlink or directory)", cleanPath))
			continue
		}
		rawBytes, readErr := os.ReadFile(cleanPath)
		if readErr != nil {
			return nil, nil, fmt.Errorf("read %s %q: %w", kind, cleanPath, readErr)
		}
		expectedHash := ""
		if hashes != nil {
			expectedHash = hashes[cleanPath]
		}
		if expectedHash == "" || sha256Hex(rawBytes) != expectedHash {
			skipped = append(skipped, fmt.Sprintf("%s (modified or missing hash record)", cleanPath))
			continue
		}
		if !dryRun {
			if rmErr := os.Remove(cleanPath); rmErr != nil {
				return nil, nil, fmt.Errorf("remove %s %q: %w", kind, cleanPath, rmErr)
			}
		}
		removed = append(removed, cleanPath)
	}
	return removed, skipped, nil
}

func validateInstructionContent(content string) error {
	if strings.Contains(content, relicStartMarker) || strings.Contains(content, relicEndMarker) {
		return fmt.Errorf("instruction content must not contain reserved Relic markers (%s or %s)", relicStartMarker, relicEndMarker)
	}
	return nil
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

	if format == "cursor-mdc" {
		content := []byte(cursorRuleHeader + "\n\n" + strings.TrimSpace(combined) + "\n")
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return "", fmt.Errorf("write %q: %w", path, err)
		}
		return sha256Hex(content), nil
	}

	managedBlock := relicStartMarker + "\n" + strings.TrimSpace(combined) + "\n" + relicEndMarker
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
