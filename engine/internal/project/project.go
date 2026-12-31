package project

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/memory"
	"github.com/NCG77/relic/engine/internal/style"
)

const (
	// DirName is the directory inside a Relic brain repo that stores per-project shared memory.
	DirName = "projects"

	// FileStatus stores the live handoff snapshot (current goal, completed, next steps, blockers).
	FileStatus = "STATUS.md"
	// FilePlan stores the project's architecture and roadmap.
	FilePlan = "PLAN.md"
	// FileDecisions stores an append-oriented log of discussions and architectural decisions.
	FileDecisions = "DECISIONS.md"
	// FileStyle stores project-specific coding style overrides.
	FileStyle = "STYLE.md"

	// MaxSlugLength limits project folder names to clean, portable slugs.
	MaxSlugLength = 64
	// MaxBytes caps individual project memory Markdown files.
	MaxBytes = 5 << 20 // 5 MiB
)

var (
	// KnownFiles lists the structured Markdown files inside each project directory in display order.
	KnownFiles = []string{FileStatus, FilePlan, FileDecisions, FileStyle}

	slugPattern     = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9._-]{0,62}[a-z0-9])?$`)
	nonSlugRunRegex = regexp.MustCompile(`[^a-z0-9._-]+`)
)

// Context holds the loaded Markdown documents for a single project under <brainDir>/projects/<slug>/.
type Context struct {
	Slug      string
	Dir       string
	Status    string
	Plan      string
	Decisions string
	Style     string
}

// HasContent reports whether at least one project file contains non-whitespace text.
func (c *Context) HasContent() bool {
	if c == nil {
		return false
	}
	return strings.TrimSpace(c.Status) != "" ||
		strings.TrimSpace(c.Plan) != "" ||
		strings.TrimSpace(c.Decisions) != "" ||
		strings.TrimSpace(c.Style) != ""
}

// ResolveFileName maps a logical file name ("status", "plan", "decisions", "style")
// or exact filename to its canonical project Markdown filename.
func ResolveFileName(name string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "status", "status.md":
		return FileStatus, nil
	case "plan", "plan.md":
		return FilePlan, nil
	case "decision", "decisions", "decisions.md":
		return FileDecisions, nil
	case "style", "style.md":
		return FileStyle, nil
	default:
		return "", fmt.Errorf("unknown project file %q (expected status, plan, decisions, or style)", name)
	}
}

// FileContent returns the content for a logical file name ("status", "plan", "decisions", "style")
// or exact filename.
func (c *Context) FileContent(name string) (filename, content string, err error) {
	if c == nil {
		return "", "", errors.New("project context is nil")
	}
	filename, err = ResolveFileName(name)
	if err != nil {
		return "", "", err
	}
	switch filename {
	case FileStatus:
		return FileStatus, c.Status, nil
	case FilePlan:
		return FilePlan, c.Plan, nil
	case FileDecisions:
		return FileDecisions, c.Decisions, nil
	case FileStyle:
		return FileStyle, c.Style, nil
	default:
		return "", "", fmt.Errorf("unknown project file %q (expected status, plan, decisions, or style)", name)
	}
}

// ValidateSlug checks that slug is a safe, portable lowercase project directory name.
func ValidateSlug(slug string) error {
	if slug == "" {
		return errors.New("project name must not be empty")
	}
	if len(slug) > MaxSlugLength {
		return fmt.Errorf("project name %q exceeds maximum length of %d characters", slug, MaxSlugLength)
	}
	if strings.Contains(slug, "..") || strings.ContainsAny(slug, `/\`) {
		return fmt.Errorf("invalid project name %q: path traversal is not allowed", slug)
	}
	if !slugPattern.MatchString(slug) {
		return fmt.Errorf("invalid project name %q: use lowercase letters, digits, '.', '_' or '-' (no leading/trailing punctuation)", slug)
	}
	return nil
}

// SanitizeSlug converts an arbitrary repo or directory name into a safe lowercase slug.
func SanitizeSlug(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimSuffix(s, ".git")
	s = nonSlugRunRegex.ReplaceAllString(s, "-")
	for strings.Contains(s, "..") {
		s = strings.ReplaceAll(s, "..", "-")
	}
	s = strings.Trim(s, ".-_")
	if len(s) > MaxSlugLength {
		s = strings.Trim(s[:MaxSlugLength], ".-_")
	}
	if err := ValidateSlug(s); err != nil {
		return "", fmt.Errorf("cannot derive valid project name from %q: %w", raw, err)
	}
	return s, nil
}

// DetectSlug derives a project slug from projectDir's git origin repo name,
// falling back to the directory basename when no origin remote is configured.
func DetectSlug(projectDir string) (string, error) {
	dir := strings.TrimSpace(projectDir)
	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("get working directory: %w", err)
		}
		dir = cwd
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve project directory %q: %w", dir, err)
	}

	if gitops.IsGitRepo(absDir) {
		if origin := gitops.OriginURL(absDir); origin != "" {
			if repoName := repoNameFromOrigin(origin); repoName != "" {
				if slug, sErr := SanitizeSlug(repoName); sErr == nil {
					return slug, nil
				}
			}
		}
		if root, rErr := gitops.RepoRoot(absDir); rErr == nil && strings.TrimSpace(root) != "" {
			if slug, sErr := SanitizeSlug(filepath.Base(root)); sErr == nil {
				return slug, nil
			}
		}
	}

	return SanitizeSlug(filepath.Base(absDir))
}

// ResolveSlug validates explicit when non-empty; otherwise detects a slug from projectDir.
func ResolveSlug(explicit, projectDir string) (string, error) {
	trimmed := strings.TrimSpace(explicit)
	if trimmed != "" {
		if err := ValidateSlug(trimmed); err != nil {
			return "", err
		}
		return trimmed, nil
	}
	return DetectSlug(projectDir)
}

func repoNameFromOrigin(origin string) string {
	raw := strings.TrimSpace(origin)
	if raw == "" {
		return ""
	}
	raw = strings.TrimSuffix(raw, "/")
	if strings.Contains(raw, "://") {
		if u, err := url.Parse(raw); err == nil {
			raw = strings.Trim(u.Path, "/")
		}
	} else if idx := strings.Index(raw, ":"); idx >= 0 {
		raw = strings.Trim(raw[idx+1:], "/")
	}
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, "/")
	return strings.TrimSuffix(parts[len(parts)-1], ".git")
}

// Root returns <brainDir>/projects.
func Root(brainDir string) string {
	return filepath.Join(filepath.Clean(brainDir), DirName)
}

// Dir validates slug and returns <brainDir>/projects/<slug>, enforcing containment inside projects/.
func Dir(brainDir, slug string) (string, error) {
	if err := ValidateSlug(slug); err != nil {
		return "", err
	}
	root := Root(brainDir)
	dir := filepath.Join(root, slug)
	if !config.IsWithinDir(root, dir) || filepath.Clean(dir) == filepath.Clean(root) {
		return "", fmt.Errorf("project path for %q escapes %q", slug, root)
	}
	return dir, nil
}

// FilePath validates slug and joins filename onto <brainDir>/projects/<slug>/.
func FilePath(brainDir, slug, filename string) (string, error) {
	dir, err := Dir(brainDir, slug)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, filename), nil
}

// List returns sorted valid project slugs inside <brainDir>/projects/.
// Returns nil, nil when the projects directory does not exist.
func List(brainDir string) ([]string, error) {
	root := Root(brainDir)
	info, err := os.Lstat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("stat projects directory %q: %w", root, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing to read symlinked directory %q", root)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%q is not a directory", root)
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("read projects directory %q: %w", root, err)
	}

	var slugs []string
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 || !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if ValidateSlug(name) != nil {
			continue
		}
		slugs = append(slugs, name)
	}
	sort.Strings(slugs)
	return slugs, nil
}

func resolveExistingDir(brainDir, slug string) (string, bool, error) {
	dir, err := Dir(brainDir, slug)
	if err != nil {
		return "", false, err
	}
	if err := checkDirNoSymlink(Root(brainDir)); err != nil {
		return "", false, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("stat project directory %q: %w", dir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", false, fmt.Errorf("refusing to read symlinked project directory %q", dir)
	}
	if !info.IsDir() {
		return "", false, fmt.Errorf("%q is not a directory", dir)
	}
	return dir, true, nil
}

// ReadFile loads a single project file for slug from brainDir.
// Symlinks, non-regular files, and files exceeding MaxBytes are rejected.
// Returns exists=false when the project directory does not exist.
func ReadFile(brainDir, slug, fileKey string) (filename, content string, exists bool, err error) {
	filename, err = ResolveFileName(fileKey)
	if err != nil {
		return "", "", false, err
	}
	dir, exists, err := resolveExistingDir(brainDir, slug)
	if err != nil || !exists {
		return filename, "", false, err
	}
	content, err = readOptionalFile(filepath.Join(dir, filename))
	if err != nil {
		return filename, "", false, err
	}
	return filename, content, true, nil
}

// Read loads all present project files for slug from brainDir.
// Symlinks, non-regular files, and files exceeding MaxBytes are rejected.
func Read(brainDir, slug string) (*Context, bool, error) {
	dir, exists, err := resolveExistingDir(brainDir, slug)
	if err != nil || !exists {
		return nil, false, err
	}

	ctx := &Context{Slug: slug, Dir: dir}
	var readErr error
	ctx.Status, readErr = readOptionalFile(filepath.Join(dir, FileStatus))
	if readErr != nil {
		return nil, false, readErr
	}
	ctx.Plan, readErr = readOptionalFile(filepath.Join(dir, FilePlan))
	if readErr != nil {
		return nil, false, readErr
	}
	ctx.Decisions, readErr = readOptionalFile(filepath.Join(dir, FileDecisions))
	if readErr != nil {
		return nil, false, readErr
	}
	ctx.Style, readErr = readOptionalFile(filepath.Join(dir, FileStyle))
	if readErr != nil {
		return nil, false, readErr
	}
	return ctx, true, nil
}

// Init creates <brainDir>/projects/<slug>/ with starter Markdown files for any missing files.
// Existing files are never overwritten.
func Init(brainDir, slug string) ([]string, error) {
	dir, err := Dir(brainDir, slug)
	if err != nil {
		return nil, err
	}
	if err := checkNoSymlinks(brainDir, slug); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create project directory %q: %w", dir, err)
	}

	defaults := map[string]string{
		FileStatus:    fmt.Sprintf("# Project Status: %s\n\n> Updated: %s\n\n## %s\n\nInitial project memory created.\n", slug, time.Now().UTC().Format(time.RFC3339), memory.SectionGoal),
		FilePlan:      fmt.Sprintf("# Project Plan: %s\n\n## Architecture\n\n## Roadmap\n", slug),
		FileDecisions: fmt.Sprintf("# Project Decisions: %s\n", slug),
		FileStyle:     fmt.Sprintf("# Project Code Style: %s\n", slug),
	}

	var created []string
	for _, filename := range KnownFiles {
		p := filepath.Join(dir, filename)
		if _, statErr := os.Lstat(p); statErr == nil {
			continue
		} else if !os.IsNotExist(statErr) {
			return nil, fmt.Errorf("stat %q: %w", p, statErr)
		}
		if err := writeAtomic(p, defaults[filename]); err != nil {
			return nil, err
		}
		created = append(created, p)
	}
	return created, nil
}

// SaveStatus writes a structured live handoff snapshot to <brainDir>/projects/<slug>/STATUS.md.
func SaveStatus(brainDir, slug string, entry memory.Entry, projectDir string) (string, error) {
	if err := checkNoSymlinks(brainDir, slug); err != nil {
		return "", err
	}
	target, err := FilePath(brainDir, slug, FileStatus)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(entry.Goal) == "" &&
		len(entry.Decisions) == 0 &&
		len(entry.Completed) == 0 &&
		len(entry.NextSteps) == 0 &&
		len(entry.Blockers) == 0 {
		return "", errors.New("provide at least one of goal, decisions, completed, next_steps, or blockers")
	}
	if strings.ContainsRune(entry.Goal, '\x00') {
		return "", errors.New("goal must not contain NUL bytes")
	}
	for _, list := range [][]string{entry.Decisions, entry.Completed, entry.NextSteps, entry.Blockers} {
		for _, item := range list {
			if strings.ContainsAny(item, "\r\n\x00") {
				return "", errors.New("status items must be single lines without NUL or newline characters")
			}
			if strings.TrimSpace(item) == "" {
				return "", errors.New("status items must not be empty")
			}
		}
	}
	if entry.UpdatedAt.IsZero() {
		entry.UpdatedAt = time.Now().UTC()
	}
	if strings.TrimSpace(entry.Branch) == "" && strings.TrimSpace(projectDir) != "" && gitops.IsGitRepo(projectDir) {
		if b := gitops.CurrentBranch(projectDir); b != "" {
			entry.Branch = b
		}
	}

	rendered := memory.Render(entry)
	rendered = strings.Replace(rendered, "# Project Memory & Handoff", "# Project Status: "+slug, 1)
	if len(rendered) > MaxBytes {
		return "", fmt.Errorf("project status exceeds maximum size of %d bytes", MaxBytes)
	}
	if err := writeAtomic(target, rendered); err != nil {
		return "", err
	}
	return target, nil
}

// AppendStatusNote appends a single-line bullet under section in STATUS.md.
func AppendStatusNote(brainDir, slug, section, text, agent, projectDir string) (string, error) {
	cleaned, err := sanitizeBullet(text)
	if err != nil {
		return "", err
	}
	if err := checkNoSymlinks(brainDir, slug); err != nil {
		return "", err
	}
	target, err := FilePath(brainDir, slug, FileStatus)
	if err != nil {
		return "", err
	}
	canonical := normalizeStatusSection(section)

	existing, err := readOptionalFile(target)
	if err != nil {
		return "", err
	}
	var updated string
	if strings.TrimSpace(existing) == "" {
		entry := memory.Entry{
			Agent:     sanitizeMeta(agent),
			UpdatedAt: time.Now().UTC(),
		}
		if strings.TrimSpace(projectDir) != "" && gitops.IsGitRepo(projectDir) {
			if b := gitops.CurrentBranch(projectDir); b != "" {
				entry.Branch = b
			}
		}
		switch canonical {
		case memory.SectionGoal:
			entry.Goal = cleaned
		case memory.SectionDecisions:
			entry.Decisions = []string{cleaned}
		case memory.SectionCompleted:
			entry.Completed = []string{cleaned}
		case memory.SectionBlockers:
			entry.Blockers = []string{cleaned}
		default:
			entry.NextSteps = []string{cleaned}
		}
		updated = strings.Replace(memory.Render(entry), "# Project Memory & Handoff", "# Project Status: "+slug, 1)
	} else {
		updated = insertStatusBullet(existing, canonical, cleaned, agent, projectDir)
	}

	if len(updated) > MaxBytes {
		return "", fmt.Errorf("project status exceeds maximum size of %d bytes", MaxBytes)
	}
	if err := writeAtomic(target, updated); err != nil {
		return "", err
	}
	return target, nil
}

// SavePlan writes or appends Markdown content to <brainDir>/projects/<slug>/PLAN.md.
func SavePlan(brainDir, slug, content string, appendMode bool) (string, error) {
	if strings.ContainsRune(content, '\x00') {
		return "", errors.New("plan content must not contain NUL bytes")
	}
	cleaned := normalizeLineEndings(content)
	if strings.TrimSpace(cleaned) == "" {
		return "", errors.New("plan content must not be empty")
	}
	if err := checkNoSymlinks(brainDir, slug); err != nil {
		return "", err
	}
	target, err := FilePath(brainDir, slug, FilePlan)
	if err != nil {
		return "", err
	}

	var updated string
	if appendMode {
		existing, readErr := readOptionalFile(target)
		if readErr != nil {
			return "", readErr
		}
		if strings.TrimSpace(existing) == "" {
			updated = fmt.Sprintf("# Project Plan: %s\n\n%s\n", slug, strings.TrimSpace(cleaned))
		} else {
			updated = strings.TrimRight(existing, "\n") + "\n\n" + strings.TrimSpace(cleaned) + "\n"
		}
	} else {
		trimmed := strings.TrimSpace(cleaned)
		if !strings.HasPrefix(trimmed, "# ") {
			updated = fmt.Sprintf("# Project Plan: %s\n\n%s\n", slug, trimmed)
		} else {
			updated = trimmed + "\n"
		}
	}

	if len(updated) > MaxBytes {
		return "", fmt.Errorf("project plan exceeds maximum size of %d bytes", MaxBytes)
	}
	if err := writeAtomic(target, updated); err != nil {
		return "", err
	}
	return target, nil
}

// AppendDecision adds a dated single-line bullet to <brainDir>/projects/<slug>/DECISIONS.md,
// skipping case-insensitive duplicate decision text (ignoring date/agent suffix).
func AppendDecision(brainDir, slug, text, agent string) (path string, added bool, err error) {
	cleaned, err := sanitizeBullet(text)
	if err != nil {
		return "", false, err
	}
	if err := checkNoSymlinks(brainDir, slug); err != nil {
		return "", false, err
	}
	target, err := FilePath(brainDir, slug, FileDecisions)
	if err != nil {
		return "", false, err
	}

	existing, err := readOptionalFile(target)
	if err != nil {
		return "", false, err
	}
	if strings.TrimSpace(existing) == "" {
		existing = fmt.Sprintf("# Project Decisions: %s\n", slug)
	}

	lowerTarget := strings.ToLower(cleaned)
	for _, line := range strings.Split(existing, "\n") {
		if body, ok := extractDecisionBody(line); ok && strings.ToLower(body) == lowerTarget {
			return target, false, nil
		}
	}

	datePrefix := time.Now().UTC().Format("2006-01-02")
	entry := fmt.Sprintf("- [%s] %s", datePrefix, cleaned)
	if a := sanitizeMeta(agent); a != "" {
		entry += fmt.Sprintf(" (%s)", a)
	}

	updated := strings.TrimRight(existing, "\n") + "\n\n" + entry + "\n"
	if strings.Contains(existing, "\n- ") {
		updated = strings.TrimRight(existing, "\n") + "\n" + entry + "\n"
	}
	if len(updated) > MaxBytes {
		return "", false, fmt.Errorf("project decisions exceed maximum size of %d bytes", MaxBytes)
	}
	if err := writeAtomic(target, updated); err != nil {
		return "", false, err
	}
	return target, true, nil
}

// StylePath returns <brainDir>/projects/<slug>/STYLE.md after symlink validation.
func StylePath(brainDir, slug string) (string, error) {
	if err := checkNoSymlinks(brainDir, slug); err != nil {
		return "", err
	}
	return FilePath(brainDir, slug, FileStyle)
}

// AppendStyleRule adds a single-line rule to the project's STYLE.md via internal/style,
// initializing the file with a project-scoped header if it does not yet exist.
func AppendStyleRule(brainDir, slug, section, rule string) (path string, added bool, err error) {
	p, err := StylePath(brainDir, slug)
	if err != nil {
		return "", false, err
	}
	if _, statErr := os.Lstat(p); os.IsNotExist(statErr) {
		if writeErr := writeAtomic(p, fmt.Sprintf("# Project Code Style: %s\n", slug)); writeErr != nil {
			return "", false, writeErr
		}
	} else if statErr != nil {
		return "", false, fmt.Errorf("stat %q: %w", p, statErr)
	}
	added, err = style.AppendRule(p, section, rule)
	if err != nil {
		return "", false, err
	}
	return p, added, nil
}

// RenderProject formats the non-empty files of ctx as a cohesive Markdown section.
func RenderProject(ctx *Context) string {
	if ctx == nil || !ctx.HasContent() {
		return ""
	}
	var sections []string
	for _, pair := range []struct {
		name string
		body string
	}{
		{FileStatus, ctx.Status},
		{FilePlan, ctx.Plan},
		{FileDecisions, ctx.Decisions},
		{FileStyle, ctx.Style},
	} {
		trimmed := strings.TrimSpace(pair.body)
		if trimmed == "" {
			continue
		}
		sections = append(sections, trimmed)
	}
	return fmt.Sprintf("# Shared Project Memory: `%s`\n\n%s\n", ctx.Slug, strings.Join(sections, "\n\n---\n\n"))
}

// RenderBundle formats a paste-ready handoff snapshot for Claude/GPT/Codex/Cursor.
// When includeBrain is true and brainInstructions is non-empty, global brain rules precede project memory.
func RenderBundle(brainInstructions string, ctx *Context, includeBrain bool) string {
	var parts []string
	if includeBrain {
		if trimmed := strings.TrimSpace(brainInstructions); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	if proj := strings.TrimSpace(RenderProject(ctx)); proj != "" {
		parts = append(parts, proj)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "\n\n---\n\n") + "\n"
}

func checkNoSymlinks(brainDir, slug string) error {
	if err := checkDirNoSymlink(Root(brainDir)); err != nil {
		return err
	}
	dir, err := Dir(brainDir, slug)
	if err != nil {
		return err
	}
	if err := checkDirNoSymlink(dir); err != nil {
		return err
	}
	for _, name := range KnownFiles {
		p := filepath.Join(dir, name)
		if info, statErr := os.Lstat(p); statErr == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing to use symlinked file %q", p)
			}
			if info.IsDir() {
				return fmt.Errorf("%q is a directory, not a file", p)
			}
		} else if !os.IsNotExist(statErr) {
			return fmt.Errorf("stat %q: %w", p, statErr)
		}
	}
	return nil
}

func checkDirNoSymlink(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat %q: %w", dir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to use symlinked directory %q", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("%q is not a directory", dir)
	}
	return nil
}

func readOptionalFile(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("stat %q: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing to read symlink %q", path)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("refusing to read non-regular file %q", path)
	}
	if info.Size() > MaxBytes {
		return "", fmt.Errorf("%q exceeds maximum size of %d bytes", path, MaxBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %q: %w", path, err)
	}
	return normalizeLineEndings(strings.TrimPrefix(string(data), "\uFEFF")), nil
}

func writeAtomic(target, content string) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create directory %q: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".project-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file for %q: %w", target, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return fmt.Errorf("replace %q: %w", target, err)
	}
	cleanup = false
	return nil
}

func extractDecisionBody(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "- ") {
		return "", false
	}
	body := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
	if len(body) >= 12 && body[0] == '[' && body[11] == ']' {
		body = strings.TrimSpace(body[12:])
	}
	if strings.HasSuffix(body, ")") {
		if idx := strings.LastIndex(body, " ("); idx > 0 {
			body = strings.TrimSpace(body[:idx])
		}
	}
	return body, body != ""
}

func sanitizeBullet(raw string) (string, error) {
	if strings.ContainsAny(raw, "\r\n\x00") {
		return "", errors.New("note must be a single line without NUL or newline characters")
	}
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "- ") || strings.HasPrefix(s, "* ") {
		s = strings.TrimSpace(s[2:])
	}
	if s == "" || s == "-" || s == "*" {
		return "", errors.New("note must not be empty")
	}
	return s, nil
}

func sanitizeMeta(raw string) string {
	s := strings.ReplaceAll(raw, "|", "/")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\x00", "")
	return strings.TrimSpace(s)
}

func normalizeLineEndings(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func normalizeStatusSection(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "next", "next steps", "next_steps", "todo":
		return memory.SectionNext
	case "goal", "current goal", "current_goal":
		return memory.SectionGoal
	case "decision", "decisions", "context", "decisions & context":
		return memory.SectionDecisions
	case "done", "completed", "completed so far":
		return memory.SectionCompleted
	case "blocker", "blockers", "notes", "blockers & notes":
		return memory.SectionBlockers
	default:
		return strings.TrimSpace(raw)
	}
}

func insertStatusBullet(existing, section, bullet, agent, projectDir string) string {
	norm := normalizeLineEndings(existing)
	lines := strings.Split(norm, "\n")

	metaParts := []string{"Updated: " + time.Now().UTC().Format(time.RFC3339)}
	if a := sanitizeMeta(agent); a != "" {
		metaParts = append(metaParts, "Agent: "+a)
	}
	if strings.TrimSpace(projectDir) != "" && gitops.IsGitRepo(projectDir) {
		if br := sanitizeMeta(gitops.CurrentBranch(projectDir)); br != "" {
			metaParts = append(metaParts, "Branch: "+br)
		}
	}
	metaLine := "> " + strings.Join(metaParts, " | ")
	for i, line := range lines {
		if strings.HasPrefix(line, "> Updated:") {
			lines[i] = metaLine
			break
		}
	}

	targetHeading := "## " + section
	headingIdx := -1
	for i, line := range lines {
		if strings.EqualFold(strings.TrimSpace(line), targetHeading) {
			headingIdx = i
			break
		}
	}
	if headingIdx == -1 {
		out := strings.TrimRight(strings.Join(lines, "\n"), "\n")
		return out + "\n\n" + targetHeading + "\n\n- " + bullet + "\n"
	}

	insertAt := len(lines)
	for i := headingIdx + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			insertAt = i
			break
		}
	}
	for insertAt > headingIdx+1 && strings.TrimSpace(lines[insertAt-1]) == "" {
		insertAt--
	}

	var out []string
	out = append(out, lines[:insertAt]...)
	out = append(out, "- "+bullet)
	if insertAt < len(lines) {
		out = append(out, "")
		out = append(out, lines[insertAt:]...)
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
}
