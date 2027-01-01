package skill

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/NCG77/relic/engine/internal/config"
	"gopkg.in/yaml.v3"
)

// RuleFrontmatter represents the YAML metadata block at the top of a rules/<name>.md file.
type RuleFrontmatter struct {
	Description string   `yaml:"description"`
	Globs       []string `yaml:"globs,omitempty"`
	Paths       []string `yaml:"paths,omitempty"`
	AlwaysApply bool     `yaml:"alwaysApply,omitempty"`
	Subdir      string   `yaml:"subdir,omitempty"`
	Profiles    []string `yaml:"profiles,omitempty"`
}

// Rule holds a parsed rules/<name>.md document and its source location metadata.
type Rule struct {
	RuleFrontmatter
	Name     string
	Body     string
	FilePath string
}

// EffectiveGlobs returns the merged, deduplicated list of globs from both `globs` and `paths`.
func (r *Rule) EffectiveGlobs() []string {
	if r == nil {
		return nil
	}
	seen := make(map[string]bool, len(r.Globs)+len(r.Paths))
	var out []string
	for _, g := range append(append([]string(nil), r.Globs...), r.Paths...) {
		trimmed := strings.TrimSpace(g)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

// ParseRuleFile reads a rules/<name>.md file from disk and parses its frontmatter and body.
func ParseRuleFile(filePath string) (*Rule, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read rule file %q: %w", filePath, err)
	}
	base := filepath.Base(filePath)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	return ParseRule(string(data), name, filePath)
}

// ParseRule extracts YAML frontmatter and the Markdown body from raw rules/<name>.md content.
func ParseRule(content, name, filePath string) (*Rule, error) {
	normalized := normalizeLineEndings(strings.TrimPrefix(content, "\uFEFF"))
	lines := strings.Split(normalized, "\n")

	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return nil, fmt.Errorf("rule %q must begin with YAML frontmatter delimiter '---'", filePath)
	}

	endIdx := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			endIdx = i
			break
		}
	}
	if endIdx == -1 {
		return nil, fmt.Errorf("rule %q is missing closing YAML frontmatter delimiter '---'", filePath)
	}

	yamlBlock := strings.Join(lines[1:endIdx], "\n")
	var fm RuleFrontmatter
	if err := yaml.Unmarshal([]byte(yamlBlock), &fm); err != nil {
		return nil, fmt.Errorf("parse frontmatter in %q: %w", filePath, err)
	}

	body := strings.Trim(strings.Join(lines[endIdx+1:], "\n"), "\n")

	return &Rule{
		RuleFrontmatter: fm,
		Name:            name,
		Body:            body,
		FilePath:        filePath,
	}, nil
}

// ValidateRule validates a parsed Rule's slug name, frontmatter fields, and Markdown body.
func ValidateRule(r *Rule) []ValidationError {
	if r == nil {
		return []ValidationError{{Field: "rule", Message: "rule cannot be nil"}}
	}

	var errs []ValidationError

	// Validate slug name.
	if r.Name == "" {
		errs = append(errs, ValidationError{
			File:    r.FilePath,
			Field:   "name",
			Message: "rule filename slug is required",
		})
	} else {
		if utf8.RuneCountInString(r.Name) > MaxNameLength || len(r.Name) > MaxNameLength {
			errs = append(errs, ValidationError{
				File:    r.FilePath,
				Field:   "name",
				Message: fmt.Sprintf("rule name must be at most %d characters (got %d)", MaxNameLength, utf8.RuneCountInString(r.Name)),
			})
		}
		if !skillNamePattern.MatchString(r.Name) {
			errs = append(errs, ValidationError{
				File:    r.FilePath,
				Field:   "name",
				Message: "rule name must contain only lowercase ASCII letters, digits, and single non-leading/non-trailing hyphens",
			})
		}
	}

	// Validate description.
	desc := strings.TrimSpace(r.Description)
	if desc == "" {
		errs = append(errs, ValidationError{
			File:    r.FilePath,
			Field:   "description",
			Message: "description is required",
		})
	} else if count := utf8.RuneCountInString(desc); count > MaxDescriptionLength {
		errs = append(errs, ValidationError{
			File:    r.FilePath,
			Field:   "description",
			Message: fmt.Sprintf("description must be at most %d characters (got %d)", MaxDescriptionLength, count),
		})
	} else if containsRelicMarker(desc) {
		errs = append(errs, ValidationError{
			File:    r.FilePath,
			Field:   "description",
			Message: fmt.Sprintf("description must not contain reserved Relic markers (%s or %s)", relicStartMarker, relicEndMarker),
		})
	}

	// Validate body.
	if strings.TrimSpace(r.Body) == "" {
		errs = append(errs, ValidationError{
			File:    r.FilePath,
			Field:   "body",
			Message: "markdown body must not be empty",
		})
	} else if containsRelicMarker(r.Body) {
		errs = append(errs, ValidationError{
			File:    r.FilePath,
			Field:   "body",
			Message: fmt.Sprintf("rule body must not contain reserved Relic markers (%s or %s)", relicStartMarker, relicEndMarker),
		})
	}

	// Validate globs and paths entries.
	for i, g := range r.Globs {
		if strings.TrimSpace(g) == "" || strings.ContainsAny(g, "\x00\r\n") {
			errs = append(errs, ValidationError{
				File:    r.FilePath,
				Field:   fmt.Sprintf("globs[%d]", i),
				Message: fmt.Sprintf("invalid glob pattern %q", g),
			})
		}
	}
	for i, p := range r.Paths {
		if strings.TrimSpace(p) == "" || strings.ContainsAny(p, "\x00\r\n") {
			errs = append(errs, ValidationError{
				File:    r.FilePath,
				Field:   fmt.Sprintf("paths[%d]", i),
				Message: fmt.Sprintf("invalid path pattern %q", p),
			})
		}
	}

	// Validate subdir.
	if trimmedSubdir := strings.TrimSpace(r.Subdir); trimmedSubdir != "" {
		if err := config.ValidateSubpath(trimmedSubdir); err != nil {
			errs = append(errs, ValidationError{
				File:    r.FilePath,
				Field:   "subdir",
				Message: err.Error(),
			})
		} else {
			cleaned := path.Clean(trimmedSubdir)
			if cleaned == "." || cleaned == "" || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "..") {
				errs = append(errs, ValidationError{
					File:    r.FilePath,
					Field:   "subdir",
					Message: fmt.Sprintf("invalid subdir %q: must point to a nested subdirectory", r.Subdir),
				})
			}
		}
	}

	// Validate profiles.
	for i, profile := range r.Profiles {
		if profile == "" || strings.Contains(profile, "..") || strings.ContainsAny(profile, `/\`) {
			errs = append(errs, ValidationError{
				File:    r.FilePath,
				Field:   fmt.Sprintf("profiles[%d]", i),
				Message: fmt.Sprintf("invalid profile %q: must be a non-empty slug without path traversal characters", profile),
			})
			continue
		}
		if len(profile) > MaxNameLength || !profileSlugPattern.MatchString(profile) {
			errs = append(errs, ValidationError{
				File:    r.FilePath,
				Field:   fmt.Sprintf("profiles[%d]", i),
				Message: fmt.Sprintf("invalid profile %q: must match lowercase slug pattern", profile),
			})
		}
	}

	return errs
}
