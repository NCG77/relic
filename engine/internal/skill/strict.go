package skill

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/NCG77/relic/engine/internal/style"
)

const (
	// DefaultMaxAgentsLines is the strict line budget for AGENTS.md.
	DefaultMaxAgentsLines = 200
	// DefaultMaxAgentsTokens is the strict estimated token budget for AGENTS.md.
	DefaultMaxAgentsTokens = 2500

	// DefaultMaxStyleLines is the strict line budget for STYLE.md.
	DefaultMaxStyleLines = style.MaxRecommendedLines
	// DefaultMaxStyleRules is the strict bullet rule budget for STYLE.md.
	DefaultMaxStyleRules = style.MaxRecommendedRules
	// DefaultMaxStyleTokens is the strict estimated token budget for STYLE.md.
	DefaultMaxStyleTokens = 1500

	// DefaultMaxSkillLines is the strict line budget for individual SKILL.md files.
	DefaultMaxSkillLines = 300
	// DefaultMaxSkillTokens is the strict estimated token budget for individual SKILL.md files.
	DefaultMaxSkillTokens = 3500

	// DefaultMaxProjectFileLines is the strict line budget for project memory files.
	DefaultMaxProjectFileLines = 200
	// DefaultMaxProjectFileTokens is the strict estimated token budget for project memory files.
	DefaultMaxProjectFileTokens = 2500

	// DefaultMinDescriptionLength is the minimum rune count for skill descriptions in strict mode.
	DefaultMinDescriptionLength = 10
	// DefaultStrictMaxDescriptionLength is the maximum rune count for skill descriptions in strict mode.
	DefaultStrictMaxDescriptionLength = 512
)

var allowedFrontmatterKeys = map[string]struct{}{
	"name":                     {},
	"description":              {},
	"license":                  {},
	"profiles":                 {},
	"disable-model-invocation": {},
}

// StrictOptions configures thresholds for strict brain linting.
// Any field left <= 0 falls back to its corresponding DefaultStrictOptions value.
type StrictOptions struct {
	MaxAgentsLines       int
	MaxAgentsTokens      int
	MaxStyleLines        int
	MaxStyleRules        int
	MaxStyleTokens       int
	MaxSkillLines        int
	MaxSkillTokens       int
	MaxProjectFileLines  int
	MaxProjectFileTokens int
	MinDescriptionLength int
	MaxDescriptionLength int
}

// DefaultStrictOptions returns sensible default budgets and thresholds for strict brain linting.
func DefaultStrictOptions() StrictOptions {
	return StrictOptions{
		MaxAgentsLines:       DefaultMaxAgentsLines,
		MaxAgentsTokens:      DefaultMaxAgentsTokens,
		MaxStyleLines:        DefaultMaxStyleLines,
		MaxStyleRules:        DefaultMaxStyleRules,
		MaxStyleTokens:       DefaultMaxStyleTokens,
		MaxSkillLines:        DefaultMaxSkillLines,
		MaxSkillTokens:       DefaultMaxSkillTokens,
		MaxProjectFileLines:  DefaultMaxProjectFileLines,
		MaxProjectFileTokens: DefaultMaxProjectFileTokens,
		MinDescriptionLength: DefaultMinDescriptionLength,
		MaxDescriptionLength: DefaultStrictMaxDescriptionLength,
	}
}

func (o StrictOptions) withDefaults() StrictOptions {
	d := DefaultStrictOptions()
	if o.MaxAgentsLines <= 0 {
		o.MaxAgentsLines = d.MaxAgentsLines
	}
	if o.MaxAgentsTokens <= 0 {
		o.MaxAgentsTokens = d.MaxAgentsTokens
	}
	if o.MaxStyleLines <= 0 {
		o.MaxStyleLines = d.MaxStyleLines
	}
	if o.MaxStyleRules <= 0 {
		o.MaxStyleRules = d.MaxStyleRules
	}
	if o.MaxStyleTokens <= 0 {
		o.MaxStyleTokens = d.MaxStyleTokens
	}
	if o.MaxSkillLines <= 0 {
		o.MaxSkillLines = d.MaxSkillLines
	}
	if o.MaxSkillTokens <= 0 {
		o.MaxSkillTokens = d.MaxSkillTokens
	}
	if o.MaxProjectFileLines <= 0 {
		o.MaxProjectFileLines = d.MaxProjectFileLines
	}
	if o.MaxProjectFileTokens <= 0 {
		o.MaxProjectFileTokens = d.MaxProjectFileTokens
	}
	if o.MinDescriptionLength <= 0 {
		o.MinDescriptionLength = d.MinDescriptionLength
	}
	if o.MaxDescriptionLength <= 0 {
		o.MaxDescriptionLength = d.MaxDescriptionLength
	}
	return o
}

// CountLines returns the number of lines in content after trimming leading/trailing whitespace.
func CountLines(content string) int {
	trimmed := strings.TrimSpace(normalizeLineEndings(strings.TrimPrefix(content, "\uFEFF")))
	if trimmed == "" {
		return 0
	}
	return len(strings.Split(trimmed, "\n"))
}

// EstimateTokens returns a deterministic approximate token count (~4 UTF-8 runes per token).
func EstimateTokens(content string) int {
	trimmed := strings.TrimSpace(normalizeLineEndings(strings.TrimPrefix(content, "\uFEFF")))
	if trimmed == "" {
		return 0
	}
	runes := utf8.RuneCountInString(trimmed)
	return (runes + 3) / 4
}

// ValidateBrainDirStrict runs baseline ValidateBrainDir checks plus strict linting rules:
// 1. Token / line / rule budgets for AGENTS.md, STYLE.md, skills/*/SKILL.md, and projects/*/*.md.
// 2. Strict SKILL.md frontmatter checks (mapping structure, unknown keys, types, description length, duplicate profiles).
// 3. Broken relative Markdown links across AGENTS.md, STYLE.md, skills/*, and projects/*.
func ValidateBrainDirStrict(dir string, opts StrictOptions) (*Brain, []ValidationError, error) {
	opts = opts.withDefaults()

	brain, errs, err := ValidateBrainDir(dir)
	if err != nil {
		return nil, nil, err
	}

	// 1. Core file budgets & links for AGENTS.md and STYLE.md.
	if brain.AgentsMD != "" {
		errs = append(errs, checkFileBudget(brain.AgentsPath, "AGENTS.md", brain.AgentsMD, opts.MaxAgentsLines, opts.MaxAgentsTokens)...)
		errs = append(errs, validateRelativeLinksInFile(brain.Dir, brain.AgentsPath, brain.AgentsMD, false)...)
	}

	if brain.StyleMD != "" {
		errs = append(errs, checkFileBudget(brain.StylePath, "STYLE.md", brain.StyleMD, opts.MaxStyleLines, opts.MaxStyleTokens)...)
		if rules := style.CountRules(brain.StyleMD); rules > opts.MaxStyleRules {
			errs = append(errs, ValidationError{
				File:    brain.StylePath,
				Field:   "budget",
				Message: fmt.Sprintf("STYLE.md has %d rules (max %d); prune rules with `relic forget` to keep context lean", rules, opts.MaxStyleRules),
			})
		}
		errs = append(errs, validateRelativeLinksInFile(brain.Dir, brain.StylePath, brain.StyleMD, false)...)
	}

	// 2. Strict SKILL.md frontmatter, skill budgets, and links across skills/*.
	for _, s := range brain.Skills {
		rawData, readErr := os.ReadFile(s.FilePath)
		if readErr != nil {
			continue
		}
		rawContent := normalizeLineEndings(strings.TrimPrefix(string(rawData), "\uFEFF"))
		errs = append(errs, checkFileBudget(s.FilePath, "SKILL.md", rawContent, opts.MaxSkillLines, opts.MaxSkillTokens)...)
		errs = append(errs, validateStrictFrontmatter(s, rawContent, opts)...)
	}
	errs = append(errs, validateMarkdownLinksInTree(brain.Dir, filepath.Join(brain.Dir, "skills"))...)

	// 3. Project memory file budgets and links across projects/*.
	for _, projName := range brain.ProjectNames {
		projDir := filepath.Join(brain.ProjectsDir, projName)
		for _, doc := range projectDocFiles {
			docPath := filepath.Join(projDir, doc)
			rawContent, ok := readRegularMarkdown(docPath)
			if !ok {
				continue
			}
			errs = append(errs, checkFileBudget(docPath, doc, rawContent, opts.MaxProjectFileLines, opts.MaxProjectFileTokens)...)
		}
		errs = append(errs, validateMarkdownLinksInTree(brain.Dir, projDir)...)
	}

	return brain, errs, nil
}

func checkFileBudget(filePath, label, content string, maxLines, maxTokens int) []ValidationError {
	var errs []ValidationError
	if lines := CountLines(content); lines > maxLines {
		errs = append(errs, ValidationError{
			File:    filePath,
			Field:   "budget",
			Message: fmt.Sprintf("%s has %d lines (max %d); keep brain files concise for agent context windows", label, lines, maxLines),
		})
	}
	if tokens := EstimateTokens(content); tokens > maxTokens {
		errs = append(errs, ValidationError{
			File:    filePath,
			Field:   "budget",
			Message: fmt.Sprintf("%s has ~%d estimated tokens (max %d); trim or move details into references", label, tokens, maxTokens),
		})
	}
	return errs
}

func validateStrictFrontmatter(s *Skill, rawContent string, opts StrictOptions) []ValidationError {
	lines := strings.Split(rawContent, "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return nil
	}
	endIdx := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			endIdx = i
			break
		}
	}
	if endIdx == -1 {
		return nil
	}

	yamlBlock := strings.Join(lines[1:endIdx], "\n")
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(yamlBlock), &doc); err != nil {
		// Baseline ParseFile already reports YAML syntax errors.
		return nil
	}

	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return []ValidationError{{
			Skill:   s.Name,
			File:    s.FilePath,
			Line:    2,
			Field:   "frontmatter",
			Message: "YAML frontmatter must be a key-value mapping",
		}}
	}

	mapping := doc.Content[0]
	var errs []ValidationError
	seenKeys := make(map[string]int)
	var descLine int

	for i := 0; i+1 < len(mapping.Content); i += 2 {
		keyNode := mapping.Content[i]
		valNode := mapping.Content[i+1]
		key := keyNode.Value
		fileLine := keyNode.Line + 1 // +1 for opening "---" line

		if prevLine, dup := seenKeys[key]; dup {
			errs = append(errs, ValidationError{
				Skill:   s.Name,
				File:    s.FilePath,
				Line:    fileLine,
				Field:   "frontmatter",
				Message: fmt.Sprintf("duplicate frontmatter key %q (first defined on line %d)", key, prevLine),
			})
			continue
		}
		seenKeys[key] = fileLine

		if _, allowed := allowedFrontmatterKeys[key]; !allowed {
			errs = append(errs, ValidationError{
				Skill:   s.Name,
				File:    s.FilePath,
				Line:    fileLine,
				Field:   "frontmatter",
				Message: fmt.Sprintf("unknown frontmatter key %q (allowed: name, description, license, profiles, disable-model-invocation)", key),
			})
			continue
		}

		switch key {
		case "name":
			if valNode.Kind != yaml.ScalarNode || valNode.Tag != "!!str" {
				errs = append(errs, ValidationError{
					Skill:   s.Name,
					File:    s.FilePath,
					Line:    valNode.Line + 1,
					Field:   "name",
					Message: "name must be a string scalar",
				})
			}
		case "description":
			descLine = valNode.Line + 1
			if valNode.Kind != yaml.ScalarNode || valNode.Tag != "!!str" {
				errs = append(errs, ValidationError{
					Skill:   s.Name,
					File:    s.FilePath,
					Line:    descLine,
					Field:   "description",
					Message: "description must be a string scalar",
				})
			}
		case "license":
			if valNode.Kind != yaml.ScalarNode || valNode.Tag != "!!str" || strings.TrimSpace(valNode.Value) == "" {
				errs = append(errs, ValidationError{
					Skill:   s.Name,
					File:    s.FilePath,
					Line:    valNode.Line + 1,
					Field:   "license",
					Message: "license must be a non-empty string",
				})
			}
		case "disable-model-invocation":
			if valNode.Kind != yaml.ScalarNode || valNode.Tag != "!!bool" {
				errs = append(errs, ValidationError{
					Skill:   s.Name,
					File:    s.FilePath,
					Line:    valNode.Line + 1,
					Field:   "disable-model-invocation",
					Message: "disable-model-invocation must be a boolean (true or false)",
				})
			}
		case "profiles":
			if valNode.Kind != yaml.SequenceNode {
				errs = append(errs, ValidationError{
					Skill:   s.Name,
					File:    s.FilePath,
					Line:    valNode.Line + 1,
					Field:   "profiles",
					Message: "profiles must be a YAML list of strings",
				})
				continue
			}
			seenProfiles := make(map[string]struct{})
			for idx, item := range valNode.Content {
				itemLine := item.Line + 1
				if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
					errs = append(errs, ValidationError{
						Skill:   s.Name,
						File:    s.FilePath,
						Line:    itemLine,
						Field:   fmt.Sprintf("profiles[%d]", idx),
						Message: "profile entry must be a string",
					})
					continue
				}
				if _, dup := seenProfiles[item.Value]; dup {
					errs = append(errs, ValidationError{
						Skill:   s.Name,
						File:    s.FilePath,
						Line:    itemLine,
						Field:   fmt.Sprintf("profiles[%d]", idx),
						Message: fmt.Sprintf("duplicate profile %q", item.Value),
					})
				} else {
					seenProfiles[item.Value] = struct{}{}
				}
			}
		}
	}

	// Description length bounds (baseline already checks empty and > MaxDescriptionLength=1024).
	trimmedDesc := strings.TrimSpace(s.Description)
	if descCount := utf8.RuneCountInString(trimmedDesc); descCount > 0 {
		if descCount < opts.MinDescriptionLength {
			errs = append(errs, ValidationError{
				Skill:   s.Name,
				File:    s.FilePath,
				Line:    descLine,
				Field:   "description",
				Message: fmt.Sprintf("description is too short (%d characters; minimum %d) — explain what the skill does and when to trigger it", descCount, opts.MinDescriptionLength),
			})
		} else if descCount > opts.MaxDescriptionLength && descCount <= MaxDescriptionLength {
			errs = append(errs, ValidationError{
				Skill:   s.Name,
				File:    s.FilePath,
				Line:    descLine,
				Field:   "description",
				Message: fmt.Sprintf("description is too long for strict mode (%d characters; max %d)", descCount, opts.MaxDescriptionLength),
			})
		}
	}

	return errs
}

func validateMarkdownLinksInTree(brainRoot, subtree string) []ValidationError {
	info, err := os.Lstat(subtree)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil
	}

	var mdFiles []string
	_ = filepath.WalkDir(subtree, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".md") {
			mdFiles = append(mdFiles, path)
		}
		return nil
	})

	sort.Strings(mdFiles)
	var errs []ValidationError
	for _, path := range mdFiles {
		content, ok := readRegularMarkdown(path)
		if !ok {
			continue
		}
		skipFM := strings.EqualFold(filepath.Base(path), "SKILL.md")
		errs = append(errs, validateRelativeLinksInFile(brainRoot, path, content, skipFM)...)
	}
	return errs
}

func readRegularMarkdown(path string) (string, bool) {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || info.IsDir() || info.Size() > MaxMarkdownBytes {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return normalizeLineEndings(strings.TrimPrefix(string(data), "\uFEFF")), true
}
