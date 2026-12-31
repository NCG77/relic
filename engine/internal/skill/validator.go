package skill

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/NCG77/relic/engine/internal/config"
)

// ErrSkillNotFound is returned by LoadSingleSkill when no skill with the requested name exists.
var ErrSkillNotFound = errors.New("skill not found")

// OnValidateBrainDir, if non-nil, is called once at the start of each ValidateBrainDir invocation.
var OnValidateBrainDir func(dir string)

// OnSkillFileRead, if non-nil, is called once each time LoadSingleSkill reads a SKILL.md file from disk.
var OnSkillFileRead func(path string)

const (
	// MaxNameLength is the maximum length allowed for skill names and profile slugs.
	MaxNameLength = 64
	// MaxDescriptionLength is the maximum rune count allowed for skill descriptions.
	MaxDescriptionLength = 1024
	// MaxMarkdownBytes caps individual brain Markdown files to prevent memory DoS.
	MaxMarkdownBytes = 5 << 20 // 5 MiB
)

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

// Brain represents a validated brain directory containing AGENTS.md, optional STYLE.md, skills, and optional projects/.
type Brain struct {
	Dir          string
	AgentsPath   string
	AgentsMD     string
	StylePath    string
	StyleMD      string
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

// LoadInstructions validates and reads only AGENTS.md and optional STYLE.md under dir.
// It skips skills/ and projects/ while preserving all symlink, directory, and MaxMarkdownBytes checks.
func LoadInstructions(dir string) (*Brain, []ValidationError, error) {
	return loadInstructionsInto(dir)
}

// LoadSkills validates and reads AGENTS.md, optional STYLE.md, and all skills/*/SKILL.md files under dir
// without scanning projects/.
func LoadSkills(dir string) (*Brain, []ValidationError, error) {
	brain, errs, err := loadInstructionsInto(dir)
	if err != nil {
		return nil, nil, err
	}
	skillErrs, _, err := loadSkillsInto(brain)
	if err != nil {
		return nil, nil, err
	}
	errs = append(errs, skillErrs...)
	return brain, errs, nil
}

// LoadSingleSkill locates and safely reads one SKILL.md by name, returning the parsed Skill and raw file content.
// It tries a direct directory match at skills/<name>/SKILL.md first and only falls back to scanning skills/
// if the directory name does not match the frontmatter name.
func LoadSingleSkill(dir, name string) (*Skill, string, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, "", fmt.Errorf("stat brain directory %q: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, "", fmt.Errorf("brain path %q is not a directory", dir)
	}

	realBrain, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, "", fmt.Errorf("resolve brain directory %q: %w", dir, err)
	}

	skillName := strings.TrimSpace(name)
	if skillName == "" {
		return nil, "", errors.New("skill name must not be empty")
	}
	if strings.Contains(skillName, "..") || strings.ContainsAny(skillName, `/\`) {
		return nil, "", fmt.Errorf("invalid skill name %q: path traversal is not allowed", skillName)
	}

	skillsDir := filepath.Join(dir, "skills")
	skillsInfo, err := os.Lstat(skillsDir)
	if err != nil {
		return nil, "", fmt.Errorf("missing or unreadable skills directory: %w", err)
	}
	if skillsInfo.Mode()&os.ModeSymlink != 0 {
		return nil, "", errors.New("skills directory must not be a symlink")
	}
	if !skillsInfo.IsDir() {
		return nil, "", errors.New("skills path must be a directory")
	}

	// Fast path: direct directory match skills/<name>/SKILL.md.
	directDir := filepath.Join(skillsDir, skillName)
	if !config.IsWithinDir(skillsDir, directDir) || filepath.Clean(directDir) == filepath.Clean(skillsDir) {
		return nil, "", fmt.Errorf("skill path for %q escapes skills directory", skillName)
	}
	if directInfo, statErr := os.Lstat(directDir); statErr == nil {
		if directInfo.Mode()&os.ModeSymlink != 0 {
			return nil, "", fmt.Errorf("skill directory %q must not be a symlink", directDir)
		}
		if directInfo.IsDir() {
			skillPath := filepath.Join(directDir, "SKILL.md")
			parsed, raw, readErr := readAndParseSafeSkill(realBrain, skillPath, skillName)
			if readErr != nil {
				return nil, "", readErr
			}
			if parsed.Name == skillName {
				return parsed, raw, nil
			}
		}
	} else if !os.IsNotExist(statErr) {
		return nil, "", fmt.Errorf("stat skill directory %q: %w", directDir, statErr)
	}

	// Fallback: scan skills/ in case the directory name does not match frontmatter name.
	entries, err := os.ReadDir(skillsDir)
	if err != nil {
		return nil, "", fmt.Errorf("read skills directory %q: %w", skillsDir, err)
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == skillName {
			continue
		}
		skillPath := filepath.Join(skillsDir, entry.Name(), "SKILL.md")
		parsed, raw, readErr := readAndParseSafeSkill(realBrain, skillPath, entry.Name())
		if readErr != nil {
			continue
		}
		if parsed.Name == skillName {
			return parsed, raw, nil
		}
	}

	return nil, "", fmt.Errorf("%w: %q", ErrSkillNotFound, skillName)
}

func readAndParseSafeSkill(realBrain, skillPath, dirName string) (*Skill, string, error) {
	skillInfo, err := os.Lstat(skillPath)
	if err != nil {
		return nil, "", fmt.Errorf("missing or unreadable SKILL.md: %w", err)
	}
	if skillInfo.Mode()&os.ModeSymlink != 0 {
		return nil, "", errors.New("refusing to read symlinked SKILL.md")
	}
	if skillInfo.IsDir() {
		return nil, "", errors.New("SKILL.md must be a file, not a directory")
	}
	if skillInfo.Size() > MaxMarkdownBytes {
		return nil, "", fmt.Errorf("SKILL.md exceeds maximum size of %d bytes", MaxMarkdownBytes)
	}

	realSkill, err := filepath.EvalSymlinks(skillPath)
	if err != nil {
		return nil, "", err
	}
	if !config.IsWithinDir(realBrain, realSkill) {
		return nil, "", errors.New("SKILL.md path escapes brain directory")
	}

	if OnSkillFileRead != nil {
		OnSkillFileRead(skillPath)
	}
	data, err := os.ReadFile(realSkill)
	if err != nil {
		return nil, "", err
	}
	raw := string(data)
	parsed, err := Parse(raw, dirName, skillPath)
	if err != nil {
		return nil, "", err
	}
	return parsed, raw, nil
}

// ValidateStylePath verifies that dir is a directory and that STYLE.md (if present)
// is a regular non-symlink file within dir and within MaxMarkdownBytes.
func ValidateStylePath(dir string) (string, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("stat brain directory %q: %w", dir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("brain path %q is not a directory", dir)
	}

	realBrain, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("resolve brain directory %q: %w", dir, err)
	}

	stylePath := filepath.Join(filepath.Clean(dir), "STYLE.md")
	styleInfo, statErr := os.Lstat(stylePath)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return stylePath, nil
		}
		return "", fmt.Errorf("cannot stat STYLE.md: %w", statErr)
	}
	if styleInfo.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("STYLE.md must not be a symlink")
	}
	if styleInfo.IsDir() {
		return "", errors.New("STYLE.md must be a file, not a directory")
	}
	if styleInfo.Size() > MaxMarkdownBytes {
		return "", fmt.Errorf("STYLE.md exceeds maximum size of %d bytes", MaxMarkdownBytes)
	}
	realStyle, err := filepath.EvalSymlinks(stylePath)
	if err != nil {
		return "", err
	}
	if !config.IsWithinDir(realBrain, realStyle) {
		return "", errors.New("STYLE.md path escapes brain directory")
	}
	return stylePath, nil
}

// ValidateBrainDir validates AGENTS.md, optional STYLE.md, all skills/*/SKILL.md files, and optional projects/ under dir.
func ValidateBrainDir(dir string) (*Brain, []ValidationError, error) {
	if OnValidateBrainDir != nil {
		OnValidateBrainDir(dir)
	}

	brain, errs, err := loadInstructionsInto(dir)
	if err != nil {
		return nil, nil, err
	}

	skillErrs, skillsOK, err := loadSkillsInto(brain)
	if err != nil {
		return nil, nil, err
	}
	errs = append(errs, skillErrs...)
	if !skillsOK {
		return brain, errs, nil
	}

	brain.ProjectsDir = filepath.Join(dir, "projects")
	projNames, projErrs := validateProjectsDir(brain.ProjectsDir)
	brain.ProjectNames = projNames
	errs = append(errs, projErrs...)

	return brain, errs, nil
}

func loadInstructionsInto(dir string) (*Brain, []ValidationError, error) {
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
			}
		}
	} else if !os.IsNotExist(statErr) {
		errs = append(errs, ValidationError{
			File:    brain.StylePath,
			Field:   "STYLE.md",
			Message: fmt.Sprintf("cannot stat STYLE.md: %v", statErr),
		})
	}

	return brain, errs, nil
}

func loadSkillsInto(brain *Brain) ([]ValidationError, bool, error) {
	var errs []ValidationError

	skillsDir := filepath.Join(brain.Dir, "skills")
	skillsInfo, err := os.Lstat(skillsDir)
	if err != nil {
		errs = append(errs, ValidationError{
			File:    skillsDir,
			Field:   "skills",
			Message: fmt.Sprintf("missing or unreadable skills directory: %v", err),
		})
		return errs, false, nil
	}
	if skillsInfo.Mode()&os.ModeSymlink != 0 {
		errs = append(errs, ValidationError{
			File:    skillsDir,
			Field:   "skills",
			Message: "skills directory must not be a symlink",
		})
		return errs, false, nil
	}
	if !skillsInfo.IsDir() {
		errs = append(errs, ValidationError{
			File:    skillsDir,
			Field:   "skills",
			Message: "skills path must be a directory",
		})
		return errs, false, nil
	}

	entries, err := os.ReadDir(skillsDir)
	if err != nil {
		return nil, false, fmt.Errorf("read skills directory %q: %w", skillsDir, err)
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

	return errs, true, nil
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
			}
		}
		names = append(names, name)
	}
	return names, errs
}
