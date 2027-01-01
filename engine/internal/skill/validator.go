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

// Brain represents a validated brain directory containing AGENTS.md, optional STYLE.md, skills, optional commands/, optional agents/, and optional projects/.
type Brain struct {
	Dir          string
	AgentsPath   string
	AgentsMD     string
	StylePath    string
	StyleMD      string
	ProjectsDir  string
	ProjectNames []string
	Skills       []*Skill
	Commands     []*Command
	Agents       []*Agent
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

	brain.ProjectsDir = filepath.Join(dir, "projects")
	projNames, projErrs := validateProjectsDir(brain.ProjectsDir)
	brain.ProjectNames = projNames
	errs = append(errs, projErrs...)

	commands, cmdErrs := validateCommandsDir(filepath.Join(dir, "commands"))
	brain.Commands = commands
	errs = append(errs, cmdErrs...)

	agents, agentErrs := validateAgentsDir(filepath.Join(dir, "agents"))
	brain.Agents = agents
	errs = append(errs, agentErrs...)

	return brain, errs, nil
}

// ValidateCommand validates a parsed Command document.
func ValidateCommand(c *Command) []ValidationError {
	if c == nil {
		return []ValidationError{{Field: "command", Message: "command cannot be nil"}}
	}
	return validateArtifactFields("command", c.Slug, c.Name, c.Description, c.Body, c.Profiles, c.FilePath)
}

// ValidateAgent validates a parsed Agent document.
func ValidateAgent(a *Agent) []ValidationError {
	if a == nil {
		return []ValidationError{{Field: "agent", Message: "agent cannot be nil"}}
	}
	return validateArtifactFields("agent", a.Slug, a.Name, a.Description, a.Body, a.Profiles, a.FilePath)
}

func validateArtifactFields(kind, slug, name, description, body string, profiles []string, filePath string) []ValidationError {
	var errs []ValidationError

	if slug == "" {
		errs = append(errs, ValidationError{
			Skill:   name,
			File:    filePath,
			Field:   "filename",
			Message: fmt.Sprintf("%s filename slug is required", kind),
		})
	} else {
		if utf8.RuneCountInString(slug) > MaxNameLength || len(slug) > MaxNameLength {
			errs = append(errs, ValidationError{
				Skill:   slug,
				File:    filePath,
				Field:   "filename",
				Message: fmt.Sprintf("%s filename slug must be at most %d characters (got %d)", kind, MaxNameLength, utf8.RuneCountInString(slug)),
			})
		}
		if !skillNamePattern.MatchString(slug) {
			errs = append(errs, ValidationError{
				Skill:   slug,
				File:    filePath,
				Field:   "filename",
				Message: fmt.Sprintf("%s filename slug %q must contain only lowercase ASCII letters, digits, and single non-leading/non-trailing hyphens", kind, slug),
			})
		}
	}

	if name == "" {
		errs = append(errs, ValidationError{
			Skill:   slug,
			File:    filePath,
			Field:   "name",
			Message: "name is required",
		})
	} else {
		if utf8.RuneCountInString(name) > MaxNameLength || len(name) > MaxNameLength {
			errs = append(errs, ValidationError{
				Skill:   name,
				File:    filePath,
				Field:   "name",
				Message: fmt.Sprintf("name must be at most %d characters (got %d)", MaxNameLength, utf8.RuneCountInString(name)),
			})
		}
		if !skillNamePattern.MatchString(name) {
			errs = append(errs, ValidationError{
				Skill:   name,
				File:    filePath,
				Field:   "name",
				Message: "name must contain only lowercase ASCII letters, digits, and single non-leading/non-trailing hyphens",
			})
		}
		if slug != "" && name != slug {
			errs = append(errs, ValidationError{
				Skill:   name,
				File:    filePath,
				Field:   "name",
				Message: fmt.Sprintf("name %q must match filename slug %q", name, slug),
			})
		}
	}

	trimmedDesc := strings.TrimSpace(description)
	if trimmedDesc == "" {
		errs = append(errs, ValidationError{
			Skill:   name,
			File:    filePath,
			Field:   "description",
			Message: "description is required",
		})
	} else if count := utf8.RuneCountInString(trimmedDesc); count > MaxDescriptionLength {
		errs = append(errs, ValidationError{
			Skill:   name,
			File:    filePath,
			Field:   "description",
			Message: fmt.Sprintf("description must be at most %d characters (got %d)", MaxDescriptionLength, count),
		})
	}
	if containsRelicMarker(description) {
		errs = append(errs, ValidationError{
			Skill:   name,
			File:    filePath,
			Field:   "description",
			Message: fmt.Sprintf("description must not contain reserved Relic markers (%s or %s)", relicStartMarker, relicEndMarker),
		})
	}

	if strings.TrimSpace(body) == "" {
		errs = append(errs, ValidationError{
			Skill:   name,
			File:    filePath,
			Field:   "body",
			Message: "markdown body must not be empty",
		})
	}
	if containsRelicMarker(body) {
		errs = append(errs, ValidationError{
			Skill:   name,
			File:    filePath,
			Field:   "body",
			Message: fmt.Sprintf("markdown body must not contain reserved Relic markers (%s or %s)", relicStartMarker, relicEndMarker),
		})
	}

	for i, profile := range profiles {
		if profile == "" || strings.Contains(profile, "..") || strings.ContainsAny(profile, `/\`) {
			errs = append(errs, ValidationError{
				Skill:   name,
				File:    filePath,
				Field:   fmt.Sprintf("profiles[%d]", i),
				Message: fmt.Sprintf("invalid profile %q: must be a non-empty slug without path traversal characters", profile),
			})
			continue
		}
		if len(profile) > MaxNameLength || !profileSlugPattern.MatchString(profile) {
			errs = append(errs, ValidationError{
				Skill:   name,
				File:    filePath,
				Field:   fmt.Sprintf("profiles[%d]", i),
				Message: fmt.Sprintf("invalid profile %q: must match lowercase slug pattern", profile),
			})
		}
	}

	return errs
}

func validateCommandsDir(commandsDir string) ([]*Command, []ValidationError) {
	entries, dirErrs, ok := readOptionalArtifactDir(commandsDir, "commands")
	if !ok {
		return nil, dirErrs
	}

	var commands []*Command
	var errs []ValidationError
	seenNames := make(map[string]string)

	for _, entry := range entries {
		entryPath := filepath.Join(commandsDir, entry.Name())
		slug, raw, skip, fileErrs := readArtifactMarkdownEntry(entry, entryPath, "commands")
		errs = append(errs, fileErrs...)
		if skip {
			continue
		}

		parsed, parseErr := ParseCommand(raw, slug, entryPath)
		if parseErr != nil {
			errs = append(errs, ValidationError{
				Skill:   slug,
				File:    entryPath,
				Field:   "frontmatter",
				Message: parseErr.Error(),
			})
			continue
		}

		errs = append(errs, ValidateCommand(parsed)...)
		if prevFile, exists := seenNames[parsed.Name]; exists && parsed.Name != "" {
			errs = append(errs, ValidationError{
				Skill:   parsed.Name,
				File:    entryPath,
				Field:   "name",
				Message: fmt.Sprintf("duplicate command name %q (already defined in %s)", parsed.Name, prevFile),
			})
		} else if parsed.Name != "" {
			seenNames[parsed.Name] = entryPath
		}
		commands = append(commands, parsed)
	}

	sort.Slice(commands, func(i, j int) bool {
		return commands[i].Name < commands[j].Name
	})
	return commands, errs
}

func validateAgentsDir(agentsDir string) ([]*Agent, []ValidationError) {
	entries, dirErrs, ok := readOptionalArtifactDir(agentsDir, "agents")
	if !ok {
		return nil, dirErrs
	}

	var agents []*Agent
	var errs []ValidationError
	seenNames := make(map[string]string)

	for _, entry := range entries {
		entryPath := filepath.Join(agentsDir, entry.Name())
		slug, raw, skip, fileErrs := readArtifactMarkdownEntry(entry, entryPath, "agents")
		errs = append(errs, fileErrs...)
		if skip {
			continue
		}

		parsed, parseErr := ParseAgent(raw, slug, entryPath)
		if parseErr != nil {
			errs = append(errs, ValidationError{
				Skill:   slug,
				File:    entryPath,
				Field:   "frontmatter",
				Message: parseErr.Error(),
			})
			continue
		}

		errs = append(errs, ValidateAgent(parsed)...)
		if prevFile, exists := seenNames[parsed.Name]; exists && parsed.Name != "" {
			errs = append(errs, ValidationError{
				Skill:   parsed.Name,
				File:    entryPath,
				Field:   "name",
				Message: fmt.Sprintf("duplicate agent name %q (already defined in %s)", parsed.Name, prevFile),
			})
		} else if parsed.Name != "" {
			seenNames[parsed.Name] = entryPath
		}
		agents = append(agents, parsed)
	}

	sort.Slice(agents, func(i, j int) bool {
		return agents[i].Name < agents[j].Name
	})
	return agents, errs
}

func readOptionalArtifactDir(dir, field string) ([]os.DirEntry, []ValidationError, bool) {
	info, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, false
		}
		return nil, []ValidationError{{
			File:    dir,
			Field:   field,
			Message: fmt.Sprintf("cannot stat %s directory: %v", field, err),
		}}, false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, []ValidationError{{
			File:    dir,
			Field:   field,
			Message: fmt.Sprintf("%s directory must not be a symlink", field),
		}}, false
	}
	if !info.IsDir() {
		return nil, []ValidationError{{
			File:    dir,
			Field:   field,
			Message: fmt.Sprintf("%s path must be a directory", field),
		}}, false
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, []ValidationError{{
			File:    dir,
			Field:   field,
			Message: fmt.Sprintf("cannot read %s directory: %v", field, err),
		}}, false
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})
	return entries, nil, true
}

func readArtifactMarkdownEntry(entry os.DirEntry, entryPath, field string) (slug string, raw string, skip bool, errs []ValidationError) {
	info, statErr := os.Lstat(entryPath)
	if statErr != nil {
		return "", "", true, []ValidationError{{
			File:    entryPath,
			Field:   field,
			Message: fmt.Sprintf("cannot stat %s: %v", entry.Name(), statErr),
		}}
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", "", true, []ValidationError{{
			File:    entryPath,
			Field:   field,
			Message: fmt.Sprintf("%s must not be a symlink", entry.Name()),
		}}
	}
	if info.IsDir() {
		return "", "", true, nil
	}

	name := entry.Name()
	if !strings.HasSuffix(strings.ToLower(name), ".md") {
		return "", "", true, nil
	}
	if !strings.HasSuffix(name, ".md") {
		return "", "", true, []ValidationError{{
			File:    entryPath,
			Field:   "filename",
			Message: fmt.Sprintf("filename %q must use lowercase .md extension", name),
		}}
	}
	slug = strings.TrimSuffix(name, ".md")

	if info.Size() > MaxMarkdownBytes {
		return "", "", true, []ValidationError{{
			Skill:   slug,
			File:    entryPath,
			Field:   field,
			Message: fmt.Sprintf("%s exceeds maximum size of %d bytes", name, MaxMarkdownBytes),
		}}
	}

	data, readErr := os.ReadFile(entryPath)
	if readErr != nil {
		return "", "", true, []ValidationError{{
			Skill:   slug,
			File:    entryPath,
			Field:   field,
			Message: fmt.Sprintf("cannot read %s: %v", name, readErr),
		}}
	}

	raw = normalizeLineEndings(strings.TrimPrefix(string(data), "\uFEFF"))
	if containsRelicMarker(raw) {
		errs = append(errs, ValidationError{
			Skill:   slug,
			File:    entryPath,
			Field:   field,
			Message: fmt.Sprintf("%s must not contain reserved Relic markers (%s or %s)", name, relicStartMarker, relicEndMarker),
		})
	}
	return slug, raw, false, errs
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
