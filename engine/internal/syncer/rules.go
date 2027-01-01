package syncer

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/skill"
	"gopkg.in/yaml.v3"
)

type cursorRuleFrontmatter struct {
	Description string   `yaml:"description"`
	Globs       []string `yaml:"globs,omitempty"`
	AlwaysApply bool     `yaml:"alwaysApply"`
}

type claudeRuleFrontmatter struct {
	Paths []string `yaml:"paths"`
}

func selectRules(rules []*skill.Rule, profile string) []*skill.Rule {
	targetProfile := strings.TrimSpace(profile)
	var out []*skill.Rule
	for _, r := range rules {
		if targetProfile != "" && !slices.Contains(r.Profiles, targetProfile) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func renderCursorRule(r *skill.Rule) ([]byte, error) {
	if err := validateInstructionContent(r.Body); err != nil {
		return nil, err
	}
	fm := cursorRuleFrontmatter{
		Description: strings.TrimSpace(r.Description),
		Globs:       r.EffectiveGlobs(),
		AlwaysApply: r.AlwaysApply,
	}
	fmBytes, err := yaml.Marshal(&fm)
	if err != nil {
		return nil, fmt.Errorf("marshal cursor rule frontmatter for %q: %w", r.Name, err)
	}
	content := "---\n" + strings.TrimRight(string(fmBytes), "\n") + "\n---\n\n" + strings.TrimSpace(r.Body) + "\n"
	return []byte(content), nil
}

func renderClaudeRule(r *skill.Rule) ([]byte, error) {
	if err := validateInstructionContent(r.Body); err != nil {
		return nil, err
	}
	globs := r.EffectiveGlobs()
	if len(globs) == 0 {
		return []byte(strings.TrimSpace(r.Body) + "\n"), nil
	}
	fm := claudeRuleFrontmatter{
		Paths: globs,
	}
	fmBytes, err := yaml.Marshal(&fm)
	if err != nil {
		return nil, fmt.Errorf("marshal claude rule frontmatter for %q: %w", r.Name, err)
	}
	content := "---\n" + strings.TrimRight(string(fmBytes), "\n") + "\n---\n\n" + strings.TrimSpace(r.Body) + "\n"
	return []byte(content), nil
}

// verifyNoSymlinkPath ensures targetPath is confined inside rootDir and that no
// existing path segment between rootDir and targetPath (inclusive) is a symlink.
func verifyNoSymlinkPath(rootDir, targetPath string) error {
	cleanRoot := filepath.Clean(rootDir)
	cleanTarget := filepath.Clean(targetPath)
	if !config.IsWithinDir(cleanRoot, cleanTarget) {
		return fmt.Errorf("refusing to access path %q outside %q", cleanTarget, cleanRoot)
	}

	rel, err := filepath.Rel(cleanRoot, cleanTarget)
	if err != nil {
		return fmt.Errorf("resolve relative path for %q: %w", cleanTarget, err)
	}
	if rel != "." {
		cur := cleanRoot
		for _, seg := range strings.Split(rel, string(os.PathSeparator)) {
			if seg == "" || seg == "." {
				continue
			}
			cur = filepath.Join(cur, seg)
			info, statErr := os.Lstat(cur)
			if statErr != nil {
				if os.IsNotExist(statErr) {
					break
				}
				return fmt.Errorf("stat %q: %w", cur, statErr)
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing to traverse or write through symlink %q", cur)
			}
		}
	}

	if !config.IsWithinDir(canonicalPath(cleanRoot), canonicalPath(cleanTarget)) {
		return fmt.Errorf("refusing to access resolved path %q outside %q", cleanTarget, cleanRoot)
	}
	return nil
}

func isManagedRuleFile(p string) bool {
	clean := filepath.Clean(p)
	slash := filepath.ToSlash(clean)
	if strings.HasSuffix(slash, "/.cursor/rules/relic.mdc") || slash == ".cursor/rules/relic.mdc" {
		return true
	}
	return isScopedRuleFile(clean)
}

func isScopedRuleFile(p string) bool {
	clean := filepath.Clean(p)
	dir := filepath.ToSlash(filepath.Dir(clean))
	base := filepath.Base(clean)
	if (strings.HasSuffix(dir, "/.cursor/rules") || dir == ".cursor/rules") &&
		strings.HasPrefix(base, "relic-") && strings.HasSuffix(base, ".mdc") {
		return true
	}
	if (strings.HasSuffix(dir, "/.claude/rules") || dir == ".claude/rules") &&
		strings.HasPrefix(base, "relic-") && strings.HasSuffix(base, ".md") {
		return true
	}
	return false
}

func scopedRuleAgent(p string) Agent {
	clean := filepath.Clean(p)
	dir := filepath.ToSlash(filepath.Dir(clean))
	base := filepath.Base(clean)
	if (strings.HasSuffix(dir, "/.cursor/rules") || dir == ".cursor/rules") &&
		strings.HasPrefix(base, "relic-") && strings.HasSuffix(base, ".mdc") {
		return AgentCursor
	}
	if (strings.HasSuffix(dir, "/.claude/rules") || dir == ".claude/rules") &&
		strings.HasPrefix(base, "relic-") && strings.HasSuffix(base, ".md") {
		return AgentClaude
	}
	return ""
}

func isNestedAgentsFile(targetDir, p string) bool {
	clean := filepath.Clean(p)
	if filepath.Base(clean) != "AGENTS.md" {
		return false
	}
	rootAgents := filepath.Clean(filepath.Join(targetDir, "AGENTS.md"))
	return clean != rootAgents && config.IsWithinDir(targetDir, clean)
}

func syncScopedRules(brain *skill.Brain, opts Options, targetDir string, agents []Agent, res *Result, newFileHashes map[string]string) error {
	rules := selectRules(brain.Rules, opts.Profile)
	if len(rules) == 0 {
		return nil
	}

	hasCursor := slices.Contains(agents, AgentCursor)
	hasClaude := slices.Contains(agents, AgentClaude)
	hasAgentsMD := slices.Contains(agents, AgentCodex) || slices.Contains(agents, AgentAntigravity)

	subdirGroups := make(map[string][]*skill.Rule)

	for _, r := range rules {
		if err := validateSkillNameForPath(r.Name); err != nil {
			return fmt.Errorf("unsafe rule name %q: %w", r.Name, err)
		}
		if err := validateInstructionContent(r.Body); err != nil {
			return err
		}

		if hasCursor {
			dst := filepath.Join(targetDir, ".cursor", "rules", "relic-"+r.Name+".mdc")
			if err := verifyNoSymlinkPath(targetDir, dst); err != nil {
				return err
			}
			content, err := renderCursorRule(r)
			if err != nil {
				return err
			}
			if !opts.DryRun {
				if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
					return fmt.Errorf("create directory for %q: %w", dst, err)
				}
				if err := os.WriteFile(dst, content, 0o644); err != nil {
					return fmt.Errorf("write %q: %w", dst, err)
				}
				newFileHashes[filepath.Clean(dst)] = sha256Hex(content)
			}
			res.InstructionFiles = append(res.InstructionFiles, dst)
		}

		if hasClaude {
			dst := filepath.Join(targetDir, ".claude", "rules", "relic-"+r.Name+".md")
			if err := verifyNoSymlinkPath(targetDir, dst); err != nil {
				return err
			}
			content, err := renderClaudeRule(r)
			if err != nil {
				return err
			}
			if !opts.DryRun {
				if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
					return fmt.Errorf("create directory for %q: %w", dst, err)
				}
				if err := os.WriteFile(dst, content, 0o644); err != nil {
					return fmt.Errorf("write %q: %w", dst, err)
				}
				newFileHashes[filepath.Clean(dst)] = sha256Hex(content)
			}
			res.InstructionFiles = append(res.InstructionFiles, dst)
		}

		if hasAgentsMD && strings.TrimSpace(r.Subdir) != "" {
			trimmed := strings.TrimSpace(r.Subdir)
			if err := config.ValidateSubpath(trimmed); err != nil {
				return err
			}
			cleanedSubdir := path.Clean(trimmed)
			if cleanedSubdir == "." || cleanedSubdir == "" || strings.HasPrefix(cleanedSubdir, "/") || strings.HasPrefix(cleanedSubdir, "..") {
				return fmt.Errorf("invalid rule subdir %q", r.Subdir)
			}
			subdirGroups[cleanedSubdir] = append(subdirGroups[cleanedSubdir], r)
		}
	}

	if len(subdirGroups) == 0 {
		return nil
	}

	subdirs := make([]string, 0, len(subdirGroups))
	for sub := range subdirGroups {
		subdirs = append(subdirs, sub)
	}
	sort.Strings(subdirs)

	for _, subdir := range subdirs {
		subDirPath := filepath.Join(targetDir, filepath.FromSlash(subdir))
		if err := verifyNoSymlinkPath(targetDir, subDirPath); err != nil {
			return err
		}
		info, statErr := os.Lstat(subDirPath)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				res.SkippedRules = append(res.SkippedRules, fmt.Sprintf("%s (subdir %q does not exist in target repository)", subdir, subdir))
				continue
			}
			return fmt.Errorf("stat rule subdir %q: %w", subDirPath, statErr)
		}
		if !info.IsDir() {
			res.SkippedRules = append(res.SkippedRules, fmt.Sprintf("%s (subdir %q is not a directory)", subdir, subdir))
			continue
		}

		group := subdirGroups[subdir]
		sort.Slice(group, func(i, j int) bool {
			return group[i].Name < group[j].Name
		})

		bodies := make([]string, 0, len(group))
		for _, r := range group {
			bodies = append(bodies, strings.TrimSpace(r.Body))
		}
		combinedSubdir := strings.Join(bodies, "\n\n") + "\n"

		nestedPath := filepath.Join(subDirPath, "AGENTS.md")
		if brain.AgentsPath != "" && filepath.Clean(nestedPath) == filepath.Clean(brain.AgentsPath) {
			continue
		}
		if err := verifyNoSymlinkPath(targetDir, nestedPath); err != nil {
			return err
		}
		if !opts.DryRun {
			if _, writeErr := writeInstructionFile(nestedPath, combinedSubdir, "markdown"); writeErr != nil {
				return writeErr
			}
		}
		res.InstructionFiles = append(res.InstructionFiles, nestedPath)
	}

	return nil
}

func pruneStaleRules(targetDir string, agents []Agent, prev config.SyncRecord, currentInstr []string, dryRun bool) (pruned []string, skipped []string, removedFromState map[string]bool, err error) {
	removedFromState = make(map[string]bool)
	if len(prev.InstructionFiles) == 0 {
		return nil, nil, removedFromState, nil
	}

	currentSet := make(map[string]bool, len(currentInstr))
	for _, f := range currentInstr {
		currentSet[filepath.Clean(f)] = true
	}

	hasCursor := slices.Contains(agents, AgentCursor)
	hasClaude := slices.Contains(agents, AgentClaude)
	hasAgentsMD := slices.Contains(agents, AgentCodex) || slices.Contains(agents, AgentAntigravity)

	prevFiles := dedupeStrings(prev.InstructionFiles)
	sort.Strings(prevFiles)

	for _, filePath := range prevFiles {
		cleanPath := filepath.Clean(filePath)
		if currentSet[cleanPath] {
			continue
		}
		if !config.IsWithinDir(targetDir, cleanPath) {
			continue
		}

		if isScopedRuleFile(cleanPath) {
			agent := scopedRuleAgent(cleanPath)
			if (agent == AgentCursor && !hasCursor) || (agent == AgentClaude && !hasClaude) {
				continue
			}
			if symErr := verifyNoSymlinkPath(targetDir, cleanPath); symErr != nil {
				continue
			}
			info, statErr := os.Lstat(cleanPath)
			if statErr != nil {
				if os.IsNotExist(statErr) {
					removedFromState[cleanPath] = true
				}
				continue
			}
			if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			rawBytes, readErr := os.ReadFile(cleanPath)
			if readErr != nil {
				return nil, nil, nil, fmt.Errorf("read stale rule %q: %w", cleanPath, readErr)
			}
			expectedHash := prev.FileHashes[cleanPath]
			actualHash := sha256Hex(rawBytes)
			if expectedHash == "" || actualHash != expectedHash {
				skipped = append(skipped, fmt.Sprintf("%s (modified or missing hash record; skipped pruning)", cleanPath))
				continue
			}
			if !dryRun {
				if rmErr := os.Remove(cleanPath); rmErr != nil {
					return nil, nil, nil, fmt.Errorf("prune stale rule %q: %w", cleanPath, rmErr)
				}
			}
			pruned = append(pruned, cleanPath)
			removedFromState[cleanPath] = true
			continue
		}

		if hasAgentsMD && isNestedAgentsFile(targetDir, cleanPath) {
			if symErr := verifyNoSymlinkPath(targetDir, cleanPath); symErr != nil {
				continue
			}
			info, statErr := os.Lstat(cleanPath)
			if statErr != nil {
				if os.IsNotExist(statErr) {
					removedFromState[cleanPath] = true
				}
				continue
			}
			if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			rawBytes, readErr := os.ReadFile(cleanPath)
			if readErr != nil {
				return nil, nil, nil, fmt.Errorf("read stale nested AGENTS.md %q: %w", cleanPath, readErr)
			}
			raw := strings.ReplaceAll(string(rawBytes), "\r\n", "\n")
			cleaned, changed := removeMarkedBlock(raw, relicStartMarker, relicEndMarker)
			if !changed {
				removedFromState[cleanPath] = true
				continue
			}
			if !dryRun {
				if strings.TrimSpace(cleaned) == "" {
					if rmErr := os.Remove(cleanPath); rmErr != nil {
						return nil, nil, nil, fmt.Errorf("remove stale nested AGENTS.md %q: %w", cleanPath, rmErr)
					}
				} else {
					if wrErr := os.WriteFile(cleanPath, []byte(cleaned), 0o644); wrErr != nil {
						return nil, nil, nil, fmt.Errorf("clean stale nested AGENTS.md %q: %w", cleanPath, wrErr)
					}
				}
			}
			pruned = append(pruned, cleanPath)
			removedFromState[cleanPath] = true
		}
	}

	return pruned, skipped, removedFromState, nil
}
