package syncer

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/NCG77/relic/engine/internal/skill"
)

// Scope controls whether sync targets a project directory or user home directory.
type Scope string

// Supported sync scopes.
const (
	ScopeProject Scope = "project"
	ScopeGlobal  Scope = "global"
)

// Agent identifies a supported coding agent target.
type Agent string

// Supported coding agent targets.
const (
	AgentCodex       Agent = "codex"
	AgentClaude      Agent = "claude"
	AgentCursor      Agent = "cursor"
	AgentAntigravity Agent = "antigravity"
)

// DefaultAgents is the list of all supported agents synced by default.
var DefaultAgents = []Agent{AgentClaude, AgentCursor, AgentCodex, AgentAntigravity}

const (
	relicStartMarker = "<!-- relic:start -->"
	relicEndMarker   = "<!-- relic:end -->"
)

// Options configures how a brain is synced to coding agent directories.
type Options struct {
	Scope     Scope
	TargetDir string
	HomeDir   string
	Agents    []Agent
	Profile   string
}

// Result summarizes all instruction files and skill directories written during Sync.
type Result struct {
	InstructionFiles []string
	SkillDirs        []string
	SkillsSynced     int
}

// ParseAgents parses a comma-separated agent list (or "all", including "gemini" as an alias for antigravity) into validated Agent values.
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

// Sync writes merged instructions and active skill directories to the requested agent targets.
func Sync(brain *skill.Brain, opts Options) (*Result, error) {
	if brain == nil {
		return nil, fmt.Errorf("brain cannot be nil")
	}

	scope := opts.Scope
	if scope == "" {
		scope = ScopeProject
	}
	if scope != ScopeProject && scope != ScopeGlobal {
		return nil, fmt.Errorf("unsupported sync scope %q", scope)
	}

	agents := opts.Agents
	if len(agents) == 0 {
		agents = DefaultAgents
	}

	targetDir := opts.TargetDir
	if scope == ScopeProject && strings.TrimSpace(targetDir) == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("get working directory: %w", err)
		}
		targetDir = cwd
	}

	homeDir := opts.HomeDir
	if scope == ScopeGlobal && strings.TrimSpace(homeDir) == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("get home directory: %w", err)
		}
		homeDir = h
	}

	skills := selectSkills(brain.Skills, opts.Profile)
	combined := brain.CombinedInstructions()

	type instructionTarget struct {
		path   string
		format string // "markdown" or "cursor-mdc"
	}

	var instructionTargets []instructionTarget
	var skillRoots []string
	seenInstr := make(map[string]bool)
	seenSkillRoot := make(map[string]bool)

	addInstr := func(path, format string) {
		clean := filepath.Clean(path)
		if clean == filepath.Clean(brain.AgentsPath) {
			return
		}
		if !seenInstr[clean] {
			seenInstr[clean] = true
			instructionTargets = append(instructionTargets, instructionTarget{path: clean, format: format})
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
				addSkillRoot(filepath.Join(homeDir, ".gemini", "antigravity", "skills"))
			}
		}
	}

	res := &Result{SkillsSynced: len(skills)}

	for _, target := range instructionTargets {
		if err := writeInstructionFile(target.path, combined, target.format); err != nil {
			return nil, err
		}
		res.InstructionFiles = append(res.InstructionFiles, target.path)
	}

	for _, root := range skillRoots {
		for _, s := range skills {
			srcDir := filepath.Dir(s.FilePath)
			dstDir := filepath.Join(root, s.Name)
			if filepath.Clean(srcDir) == filepath.Clean(dstDir) {
				continue
			}
			if err := syncSkillDir(srcDir, dstDir); err != nil {
				return nil, fmt.Errorf("sync skill %q to %q: %w", s.Name, dstDir, err)
			}
			res.SkillDirs = append(res.SkillDirs, dstDir)
		}
	}

	sort.Strings(res.InstructionFiles)
	sort.Strings(res.SkillDirs)
	return res, nil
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

func writeInstructionFile(path, combined, format string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create directory for %q: %w", path, err)
	}

	if format == "cursor-mdc" {
		mdc := "---\ndescription: Relic engineering standards and personal coding style\nalwaysApply: true\n---\n\n" +
			strings.TrimSpace(combined) + "\n"
		if err := os.WriteFile(path, []byte(mdc), 0o644); err != nil {
			return fmt.Errorf("write %q: %w", path, err)
		}
		return nil
	}

	managedBlock := relicStartMarker + "\n" + strings.TrimSpace(combined) + "\n" + relicEndMarker
	existingBytes, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("read %q: %w", path, err)
		}
		if err := os.WriteFile(path, []byte(managedBlock+"\n"), 0o644); err != nil {
			return fmt.Errorf("write %q: %w", path, err)
		}
		return nil
	}

	existing := strings.ReplaceAll(string(existingBytes), "\r\n", "\n")
	updated := upsertManagedBlock(existing, managedBlock)
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		return fmt.Errorf("write %q: %w", path, err)
	}
	return nil
}

func upsertManagedBlock(existing, block string) string {
	startIdx := strings.Index(existing, relicStartMarker)
	endIdx := strings.Index(existing, relicEndMarker)
	if startIdx >= 0 && endIdx > startIdx {
		before := strings.TrimRight(existing[:startIdx], "\n")
		after := strings.TrimLeft(existing[endIdx+len(relicEndMarker):], "\n")
		var parts []string
		if before != "" {
			parts = append(parts, before)
		}
		parts = append(parts, block)
		if after != "" {
			parts = append(parts, after)
		}
		return strings.Join(parts, "\n\n") + "\n"
	}

	trimmed := strings.TrimRight(existing, "\n")
	if trimmed == "" {
		return block + "\n"
	}
	return trimmed + "\n\n" + block + "\n"
}

func syncSkillDir(srcDir, dstDir string) error {
	if err := os.RemoveAll(dstDir); err != nil {
		return err
	}
	return filepath.WalkDir(srcDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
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

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}
