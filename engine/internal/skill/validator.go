package skill

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	// MaxNameLength is the maximum length allowed for skill names and profile slugs.
	MaxNameLength = 64
	// MaxDescriptionLength is the maximum rune count allowed for skill descriptions.
	MaxDescriptionLength = 1024
	// MaxMarkdownBytes caps individual brain Markdown files to prevent memory DoS.
	MaxMarkdownBytes = 5 << 20 // 5 MiB

	relicStartMarker = "<!-- relic:start -->"
	relicEndMarker   = "<!-- relic:end -->"
)

func containsRelicMarker(content string) bool {
	return strings.Contains(content, relicStartMarker) || strings.Contains(content, relicEndMarker)
}

var (
	skillNamePattern   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	profileSlugPattern = regexp.MustCompile(`^[a-z0-9]+([_-][a-z0-9]+)*$`)
	projectSlugPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9._-]{0,62}[a-z0-9])?$`)
	projectDocFiles    = []string{"STATUS.md", "PLAN.md", "DECISIONS.md", "STYLE.md"}
)

// ValidationError describes a single Agent Skills Spec violation for a skill or brain.
type ValidationError struct {
	Skill   string
	File    string
	Field   string
	Message string
}

// Error formats the validation failure with its file, skill, and field context.
func (e ValidationError) Error() string {
	location := e.File
	if location == "" {
		location = e.Skill
	}
	if location != "" && e.Field != "" {
		return fmt.Sprintf("%s [%s]: %s", location, e.Field, e.Message)
	}
	if location != "" {
		return fmt.Sprintf("%s: %s", location, e.Message)
	}
	if e.Field != "" {
		return fmt.Sprintf("[%s]: %s", e.Field, e.Message)
	}
	return e.Message
}

// Brain represents a validated brain directory containing AGENTS.md, optional STYLE.md, skills, optional rules/, and optional projects/.
type Brain struct {
	Dir          string
	AgentsPath   string
	AgentsMD     string
	StylePath    string
	StyleMD      string
	RulesDir     string
	Rules        []*Rule
	ProjectsDir  string
	ProjectNames []string
	Skills       []*Skill
}

// CombinedInstructions returns AGENTS.md merged with STYLE.md (when present).
func (b *Brain) CombinedInstructions() string {
	if b == nil {
		return ""
	}
	agents := strings.TrimRight(b.AgentsMD, "\n")
	style := strings.TrimSpace(b.StyleMD)
	if style == "" {
		if agents == "" {
			return ""
		}
		return agents + "\n"
	}
	if agents == "" {
		return style + "\n"
	}
	return agents + "\n\n" + style + "\n"
}

// ValidateSkill validates a parsed Skill against the Agent Skills Spec.
func ValidateSkill(s *Skill) []ValidationError {
	if s == nil {
		return []ValidationError{{Field: "skill", Message: "skill cannot be nil"}}
	}

	var errs []ValidationError
	errs = append(errs, validateName(s)...)
	errs = append(errs, validateDescription(s)...)
	errs = append(errs, validateBody(s)...)
	errs = append(errs, validateProfiles(s)...)
	return errs
}

func validateName(s *Skill) []ValidationError {
	var errs []ValidationError
	name := s.Name

	if name == "" {
		return []ValidationError{{
			Skill:   s.DirName,
			File:    s.FilePath,
			Field:   "name",
			Message: "name is required",
		}}
	}

	if utf8.RuneCountInString(name) > MaxNameLength || len(name) > MaxNameLength {
		errs = append(errs, ValidationError{
			Skill:   name,
			File:    s.FilePath,
			Field:   "name",
			Message: fmt.Sprintf("name must be at most %d characters (got %d)", MaxNameLength, utf8.RuneCountInString(name)),
		})
	}

	if !skillNamePattern.MatchString(name) {
		errs = append(errs, ValidationError{
			Skill:   name,
			File:    s.FilePath,
			Field:   "name",
			Message: "name must contain only lowercase ASCII letters, digits, and single non-leading/non-trailing hyphens",
		})
	}

	if s.DirName != "" && name != s.DirName {
		errs = append(errs, ValidationError{
			Skill:   name,
			File:    s.FilePath,
			Field:   "name",
			Message: fmt.Sprintf("name %q must match parent directory name %q", name, s.DirName),
		})
	}

	return errs
}

func validateDescription(s *Skill) []ValidationError {
	trimmed := strings.TrimSpace(s.Description)
	if trimmed == "" {
		return []ValidationError{{
			Skill:   s.Name,
			File:    s.FilePath,
			Field:   "description",
			Message: "description is required",
		}}
	}

	if count := utf8.RuneCountInString(trimmed); count > MaxDescriptionLength {
		return []ValidationError{{
			Skill:   s.Name,
			File:    s.FilePath,
			Field:   "description",
			Message: fmt.Sprintf("description must be at most %d characters (got %d)", MaxDescriptionLength, count),
		}}
	}

	return nil
}

func validateBody(s *Skill) []ValidationError {
	if strings.TrimSpace(s.Body) == "" {
		return []ValidationError{{
			Skill:   s.Name,
			File:    s.FilePath,
			Field:   "body",
			Message: "markdown body must not be empty",
		}}
	}
	return nil
}

func validateProfiles(s *Skill) []ValidationError {
	var errs []ValidationError
	for i, profile := range s.Profiles {
		if profile == "" || strings.Contains(profile, "..") || strings.ContainsAny(profile, `/\`) {
			errs = append(errs, ValidationError{
				Skill:   s.Name,
				File:    s.FilePath,
				Field:   fmt.Sprintf("profiles[%d]", i),
				Message: fmt.Sprintf("invalid profile %q: must be a non-empty slug without path traversal characters", profile),
			})
			continue
		}
		if len(profile) > MaxNameLength || !profileSlugPattern.MatchString(profile) {
			errs = append(errs, ValidationError{
				Skill:   s.Name,
				File:    s.FilePath,
				Field:   fmt.Sprintf("profiles[%d]", i),
				Message: fmt.Sprintf("invalid profile %q: must match lowercase slug pattern", profile),
			})
		}
	}
	return errs
}

// ValidateBrainDir validates AGENTS.md, optional STYLE.md, and all skills/*/SKILL.md files under dir.
func ValidateBrainDir(dir string) (*Brain, []ValidationError, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("stat brain directory %q: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, nil, fmt.Errorf("brain path %q is not a directory", dir)
	}

	brain := &Brain{
		Dir:        filepath.Clean(dir),
		AgentsPath: filepath.Join(dir, "AGENTS.md"),
		StylePath:  filepath.Join(dir, "STYLE.md"),
	}
	var errs []ValidationError

	agentsInfo, err := os.Lstat(brain.AgentsPath)
	if err != nil {
		errs = append(errs, ValidationError{
			File:    brain.AgentsPath,
			Field:   "AGENTS.md",
			Message: fmt.Sprintf("missing or unreadable AGENTS.md: %v", err),
		})
	} else if agentsInfo.Mode()&os.ModeSymlink != 0 {
		errs = append(errs, ValidationError{
			File:    brain.AgentsPath,
			Field:   "AGENTS.md",
			Message: "AGENTS.md must not be a symlink",
		})
	} else if agentsInfo.IsDir() {
		errs = append(errs, ValidationError{
			File:    brain.AgentsPath,
			Field:   "AGENTS.md",
			Message: "AGENTS.md must be a file, not a directory",
		})
	} else if agentsInfo.Size() > MaxMarkdownBytes {
		errs = append(errs, ValidationError{
			File:    brain.AgentsPath,
			Field:   "AGENTS.md",
			Message: fmt.Sprintf("AGENTS.md exceeds maximum size of %d bytes", MaxMarkdownBytes),
		})
	} else {
		agentsData, readErr := os.ReadFile(brain.AgentsPath)
		if readErr != nil {
			errs = append(errs, ValidationError{
				File:    brain.AgentsPath,
				Field:   "AGENTS.md",
				Message: fmt.Sprintf("cannot read AGENTS.md: %v", readErr),
			})
		} else {
			brain.AgentsMD = normalizeLineEndings(strings.TrimPrefix(string(agentsData), "\uFEFF"))
			if strings.TrimSpace(brain.AgentsMD) == "" {
				errs = append(errs, ValidationError{
					File:    brain.AgentsPath,
					Field:   "AGENTS.md",
					Message: "AGENTS.md must not be empty",
				})
			} else if containsRelicMarker(brain.AgentsMD) {
				errs = append(errs, ValidationError{
					File:    brain.AgentsPath,
					Field:   "AGENTS.md",
					Message: fmt.Sprintf("AGENTS.md must not contain reserved Relic markers (%s or %s)", relicStartMarker, relicEndMarker),
				})
			}
		}
	}

	if styleInfo, statErr := os.Lstat(brain.StylePath); statErr == nil {
		if styleInfo.Mode()&os.ModeSymlink != 0 {
			errs = append(errs, ValidationError{
				File:    brain.StylePath,
				Field:   "STYLE.md",
				Message: "STYLE.md must not be a symlink",
			})
		} else if styleInfo.IsDir() {
			errs = append(errs, ValidationError{
				File:    brain.StylePath,
				Field:   "STYLE.md",
				Message: "STYLE.md must be a file, not a directory",
			})
		} else if styleInfo.Size() > MaxMarkdownBytes {
			errs = append(errs, ValidationError{
				File:    brain.StylePath,
				Field:   "STYLE.md",
				Message: fmt.Sprintf("STYLE.md exceeds maximum size of %d bytes", MaxMarkdownBytes),
			})
		} else {
			styleData, readErr := os.ReadFile(brain.StylePath)
			if readErr != nil {
				errs = append(errs, ValidationError{
					File:    brain.StylePath,
					Field:   "STYLE.md",
					Message: fmt.Sprintf("cannot read STYLE.md: %v", readErr),
				})
			} else {
				brain.StyleMD = normalizeLineEndings(strings.TrimPrefix(string(styleData), "\uFEFF"))
				if containsRelicMarker(brain.StyleMD) {
					errs = append(errs, ValidationError{
						File:    brain.StylePath,
						Field:   "STYLE.md",
						Message: fmt.Sprintf("STYLE.md must not contain reserved Relic markers (%s or %s)", relicStartMarker, relicEndMarker),
					})
				}
			}
		}
	} else if !os.IsNotExist(statErr) {
		errs = append(errs, ValidationError{
			File:    brain.StylePath,
			Field:   "STYLE.md",
			Message: fmt.Sprintf("cannot stat STYLE.md: %v", statErr),
		})
	}

	skillsDir := filepath.Join(dir, "skills")
	skillsInfo, err := os.Lstat(skillsDir)
	if err != nil {
		errs = append(errs, ValidationError{
			File:    skillsDir,
			Field:   "skills",
			Message: fmt.Sprintf("missing or unreadable skills directory: %v", err),
		})
		return brain, errs, nil
	}
	if skillsInfo.Mode()&os.ModeSymlink != 0 {
		errs = append(errs, ValidationError{
			File:    skillsDir,
			Field:   "skills",
			Message: "skills directory must not be a symlink",
		})
		return brain, errs, nil
	}
	if !skillsInfo.IsDir() {
		errs = append(errs, ValidationError{
			File:    skillsDir,
			Field:   "skills",
			Message: "skills path must be a directory",
		})
		return brain, errs, nil
	}

	entries, err := os.ReadDir(skillsDir)
	if err != nil {
		return nil, nil, fmt.Errorf("read skills directory %q: %w", skillsDir, err)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	seenNames := make(map[string]string)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		skillDir := filepath.Join(skillsDir, entry.Name())
		skillPath := filepath.Join(skillDir, "SKILL.md")

		skillInfo, statErr := os.Lstat(skillPath)
		if statErr != nil || skillInfo.IsDir() {
			errs = append(errs, ValidationError{
				Skill:   entry.Name(),
				File:    skillPath,
				Field:   "SKILL.md",
				Message: "missing SKILL.md in skill directory",
			})
			continue
		}
		if skillInfo.Mode()&os.ModeSymlink != 0 {
			errs = append(errs, ValidationError{
				Skill:   entry.Name(),
				File:    skillPath,
				Field:   "SKILL.md",
				Message: "SKILL.md must not be a symlink",
			})
			continue
		}
		if skillInfo.Size() > MaxMarkdownBytes {
			errs = append(errs, ValidationError{
				Skill:   entry.Name(),
				File:    skillPath,
				Field:   "SKILL.md",
				Message: fmt.Sprintf("SKILL.md exceeds maximum size of %d bytes", MaxMarkdownBytes),
			})
			continue
		}

		parsed, parseErr := ParseFile(skillPath)
		if parseErr != nil {
			errs = append(errs, ValidationError{
				Skill:   entry.Name(),
				File:    skillPath,
				Field:   "frontmatter",
				Message: parseErr.Error(),
			})
			continue
		}

		skillErrs := ValidateSkill(parsed)
		errs = append(errs, skillErrs...)

		if prevFile, exists := seenNames[parsed.Name]; exists && parsed.Name != "" {
			errs = append(errs, ValidationError{
				Skill:   parsed.Name,
				File:    skillPath,
				Field:   "name",
				Message: fmt.Sprintf("duplicate skill name %q (already defined in %s)", parsed.Name, prevFile),
			})
		} else if parsed.Name != "" {
			seenNames[parsed.Name] = skillPath
		}

		brain.Skills = append(brain.Skills, parsed)
	}

	sort.Slice(brain.Skills, func(i, j int) bool {
		return brain.Skills[i].Name < brain.Skills[j].Name
	})

	brain.RulesDir = filepath.Join(dir, "rules")
	rules, ruleErrs := validateRulesDir(brain.RulesDir)
	brain.Rules = rules
	errs = append(errs, ruleErrs...)

	brain.ProjectsDir = filepath.Join(dir, "projects")
	projNames, projErrs := validateProjectsDir(brain.ProjectsDir)
	brain.ProjectNames = projNames
	errs = append(errs, projErrs...)

	return brain, errs, nil
}

func validateRulesDir(rulesDir string) ([]*Rule, []ValidationError) {
	info, err := os.Lstat(rulesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, []ValidationError{{
			File:    rulesDir,
			Field:   "rules",
			Message: fmt.Sprintf("cannot stat rules directory: %v", err),
		}}
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, []ValidationError{{
			File:    rulesDir,
			Field:   "rules",
			Message: "rules directory must not be a symlink",
		}}
	}
	if !info.IsDir() {
		return nil, []ValidationError{{
			File:    rulesDir,
			Field:   "rules",
			Message: "rules path must be a directory",
		}}
	}

	entries, err := os.ReadDir(rulesDir)
	if err != nil {
		return nil, []ValidationError{{
			File:    rulesDir,
			Field:   "rules",
			Message: fmt.Sprintf("cannot read rules directory: %v", err),
		}}
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	var rules []*Rule
	var errs []ValidationError
	seenNames := make(map[string]string)

	for _, entry := range entries {
		entryPath := filepath.Join(rulesDir, entry.Name())
		entryInfo, statErr := os.Lstat(entryPath)
		if statErr != nil {
			errs = append(errs, ValidationError{
				File:    entryPath,
				Field:   "rules",
				Message: fmt.Sprintf("cannot stat rule entry: %v", statErr),
			})
			continue
		}
		if entryInfo.Mode()&os.ModeSymlink != 0 {
			errs = append(errs, ValidationError{
				File:    entryPath,
				Field:   "rules",
				Message: "rule entry must not be a symlink",
			})
			continue
		}
		if entryInfo.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.EqualFold(filepath.Ext(name), ".md") {
			continue
		}
		if !strings.HasSuffix(name, ".md") {
			errs = append(errs, ValidationError{
				File:    entryPath,
				Field:   "name",
				Message: fmt.Sprintf("rule file %q must use lowercase .md extension", name),
			})
			continue
		}
		if entryInfo.Size() > MaxMarkdownBytes {
			errs = append(errs, ValidationError{
				File:    entryPath,
				Field:   "rules",
				Message: fmt.Sprintf("%s exceeds maximum size of %d bytes", name, MaxMarkdownBytes),
			})
			continue
		}

		data, readErr := os.ReadFile(entryPath)
		if readErr != nil {
			errs = append(errs, ValidationError{
				File:    entryPath,
				Field:   "rules",
				Message: fmt.Sprintf("cannot read %s: %v", name, readErr),
			})
			continue
		}
		raw := string(data)
		if containsRelicMarker(raw) {
			errs = append(errs, ValidationError{
				File:    entryPath,
				Field:   "rules",
				Message: fmt.Sprintf("%s must not contain reserved Relic markers (%s or %s)", name, relicStartMarker, relicEndMarker),
			})
			continue
		}

		ruleSlug := strings.TrimSuffix(name, ".md")
		parsed, parseErr := ParseRule(raw, ruleSlug, entryPath)
		if parseErr != nil {
			errs = append(errs, ValidationError{
				File:    entryPath,
				Field:   "frontmatter",
				Message: parseErr.Error(),
			})
			continue
		}

		ruleErrs := ValidateRule(parsed)
		errs = append(errs, ruleErrs...)

		if prevFile, exists := seenNames[parsed.Name]; exists && parsed.Name != "" {
			errs = append(errs, ValidationError{
				File:    entryPath,
				Field:   "name",
				Message: fmt.Sprintf("duplicate rule name %q (already defined in %s)", parsed.Name, prevFile),
			})
		} else if parsed.Name != "" {
			seenNames[parsed.Name] = entryPath
		}

		rules = append(rules, parsed)
	}

	sort.Slice(rules, func(i, j int) bool {
		return rules[i].Name < rules[j].Name
	})

	return rules, errs
}

func validateProjectsDir(projectsDir string) ([]string, []ValidationError) {
	info, err := os.Lstat(projectsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, []ValidationError{{
			File:    projectsDir,
			Field:   "projects",
			Message: fmt.Sprintf("cannot stat projects directory: %v", err),
		}}
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, []ValidationError{{
			File:    projectsDir,
			Field:   "projects",
			Message: "projects directory must not be a symlink",
		}}
	}
	if !info.IsDir() {
		return nil, []ValidationError{{
			File:    projectsDir,
			Field:   "projects",
			Message: "projects path must be a directory",
		}}
	}

	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		return nil, []ValidationError{{
			File:    projectsDir,
			Field:   "projects",
			Message: fmt.Sprintf("cannot read projects directory: %v", err),
		}}
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	var names []string
	var errs []ValidationError
	for _, entry := range entries {
		entryPath := filepath.Join(projectsDir, entry.Name())
		if entry.Type()&os.ModeSymlink != 0 {
			errs = append(errs, ValidationError{
				File:    entryPath,
				Field:   "projects",
				Message: "project entry must not be a symlink",
			})
			continue
		}
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.Contains(name, "..") || !projectSlugPattern.MatchString(name) {
			errs = append(errs, ValidationError{
				File:    entryPath,
				Field:   "projects",
				Message: fmt.Sprintf("invalid project directory name %q", name),
			})
			continue
		}
		for _, doc := range projectDocFiles {
			docPath := filepath.Join(entryPath, doc)
			docInfo, statErr := os.Lstat(docPath)
			if statErr != nil {
				if os.IsNotExist(statErr) {
					continue
				}
				errs = append(errs, ValidationError{
					File:    docPath,
					Field:   "projects",
					Message: fmt.Sprintf("cannot stat %s: %v", doc, statErr),
				})
				continue
			}
			if docInfo.Mode()&os.ModeSymlink != 0 {
				errs = append(errs, ValidationError{
					File:    docPath,
					Field:   "projects",
					Message: fmt.Sprintf("%s must not be a symlink", doc),
				})
				continue
			}
			if docInfo.IsDir() {
				errs = append(errs, ValidationError{
					File:    docPath,
					Field:   "projects",
					Message: fmt.Sprintf("%s must be a file, not a directory", doc),
				})
				continue
			}
			if docInfo.Size() > MaxMarkdownBytes {
				errs = append(errs, ValidationError{
					File:    docPath,
					Field:   "projects",
					Message: fmt.Sprintf("%s exceeds maximum size of %d bytes", doc, MaxMarkdownBytes),
				})
				continue
			}
			docData, readErr := os.ReadFile(docPath)
			if readErr != nil {
				errs = append(errs, ValidationError{
					File:    docPath,
					Field:   "projects",
					Message: fmt.Sprintf("cannot read %s: %v", doc, readErr),
				})
				continue
			}
			if containsRelicMarker(string(docData)) {
				errs = append(errs, ValidationError{
					File:    docPath,
					Field:   "projects",
					Message: fmt.Sprintf("%s must not contain reserved Relic markers (%s or %s)", doc, relicStartMarker, relicEndMarker),
				})
			}
		}
		names = append(names, name)
	}
	return names, errs
}
