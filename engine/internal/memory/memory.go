package memory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NCG77/relic/engine/internal/gitops"
)

const (
	// DirName is the per-project Relic metadata directory name.
	DirName = ".relic"
	// FileName is the project memory and cross-agent handoff filename inside DirName.
	FileName = "memory.md"
	// MaxBytes caps project memory files to prevent unbounded context or disk usage.
	MaxBytes = 5 << 20

	excludeStartMarker = "# relic:memory:start"
	excludeEndMarker   = "# relic:memory:end"
	excludeEntry       = ".relic/memory.md"
)

// Section order matches the rendered Markdown layout.
const (
	SectionGoal      = "Current Goal"
	SectionDecisions = "Decisions & Context"
	SectionCompleted = "Completed So Far"
	SectionNext      = "Next Steps"
	SectionBlockers  = "Blockers & Notes"
)

var orderedSections = []string{
	SectionGoal,
	SectionDecisions,
	SectionCompleted,
	SectionNext,
	SectionBlockers,
}

// Entry represents a structured cross-agent handoff snapshot for a project repository.
type Entry struct {
	Goal      string
	Decisions []string
	Completed []string
	NextSteps []string
	Blockers  []string
	Agent     string
	Branch    string
	UpdatedAt time.Time
}

// Path returns <projectDir>/.relic/memory.md.
func Path(projectDir string) string {
	return filepath.Join(filepath.Clean(projectDir), DirName, FileName)
}

// Read returns the contents of .relic/memory.md if present.
// Symlinks on .relic/ or memory.md and oversized files are rejected.
func Read(projectDir string) (string, bool, error) {
	if err := checkNoSymlinks(projectDir); err != nil {
		return "", false, err
	}
	p := Path(projectDir)
	info, err := os.Lstat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("stat project memory: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", false, fmt.Errorf("refusing to read non-regular file %q", p)
	}
	if info.Size() > MaxBytes {
		return "", false, fmt.Errorf("project memory %q exceeds maximum size of %d bytes", p, MaxBytes)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return "", false, fmt.Errorf("read project memory: %w", err)
	}
	return string(data), true, nil
}

// Save atomically writes a structured handoff snapshot to <projectDir>/.relic/memory.md.
func Save(projectDir string, entry Entry) (string, error) {
	if err := checkNoSymlinks(projectDir); err != nil {
		return "", err
	}
	if err := validateEntry(entry); err != nil {
		return "", err
	}
	if entry.UpdatedAt.IsZero() {
		entry.UpdatedAt = time.Now().UTC()
	}
	if strings.TrimSpace(entry.Branch) == "" && gitops.IsGitRepo(projectDir) {
		if b := gitops.CurrentBranch(projectDir); b != "" {
			entry.Branch = b
		}
	}
	content := Render(entry)
	if len(content) > MaxBytes {
		return "", fmt.Errorf("project memory exceeds maximum size of %d bytes", MaxBytes)
	}
	return writeAtomic(projectDir, content)
}

// AppendNote adds a single-line bullet under section in .relic/memory.md,
// creating the file if it does not yet exist.
func AppendNote(projectDir, section, text, agent string) (string, error) {
	cleaned, err := SanitizeLine(text)
	if err != nil {
		return "", err
	}
	canonicalSection := NormalizeSection(section)

	existing, exists, err := Read(projectDir)
	if err != nil {
		return "", err
	}

	var updated string
	if !exists || strings.TrimSpace(existing) == "" {
		entry := NewSingleNoteEntry(canonicalSection, cleaned, agent, projectDir)
		updated = Render(entry)
	} else {
		updated = InsertBullet(existing, canonicalSection, cleaned, agent, projectDir)
	}

	if len(updated) > MaxBytes {
		return "", fmt.Errorf("project memory exceeds maximum size of %d bytes", MaxBytes)
	}
	return writeAtomic(projectDir, updated)
}

// NewSingleNoteEntry constructs an initial handoff Entry with a single note in
// the normalized target section, sanitized agent metadata, UTC timestamp, and
// the current Git branch when projectDir is a non-empty Git repository path.
func NewSingleNoteEntry(section, text, agent, projectDir string) Entry {
	entry := Entry{
		Agent:     SanitizeMeta(agent),
		UpdatedAt: time.Now().UTC(),
	}
	if strings.TrimSpace(projectDir) != "" && gitops.IsGitRepo(projectDir) {
		if b := gitops.CurrentBranch(projectDir); b != "" {
			entry.Branch = b
		}
	}
	switch NormalizeSection(section) {
	case SectionGoal:
		entry.Goal = text
	case SectionDecisions:
		entry.Decisions = []string{text}
	case SectionCompleted:
		entry.Completed = []string{text}
	case SectionBlockers:
		entry.Blockers = []string{text}
	default:
		entry.NextSteps = []string{text}
	}
	return entry
}

// Clear removes .relic/memory.md (and .relic/ only if empty) and cleans its git exclude block.
func Clear(projectDir string) (bool, error) {
	if err := checkNoSymlinks(projectDir); err != nil {
		return false, err
	}
	p := Path(projectDir)
	removed := false
	if _, err := os.Lstat(p); err == nil {
		if rmErr := os.Remove(p); rmErr != nil {
			return false, fmt.Errorf("remove %q: %w", p, rmErr)
		}
		removed = true
	} else if !os.IsNotExist(err) {
		return false, fmt.Errorf("stat %q: %w", p, err)
	}

	dir := filepath.Join(filepath.Clean(projectDir), DirName)
	if entries, err := os.ReadDir(dir); err == nil && len(entries) == 0 {
		_ = os.Remove(dir)
	}

	_, _ = RemoveGitExclude(projectDir)
	return removed, nil
}

// Render formats entry as clean, agent-readable Markdown.
func Render(entry Entry) string {
	var b strings.Builder
	b.WriteString("# Project Memory & Handoff\n\n")

	ts := entry.UpdatedAt
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	meta := []string{"Updated: " + ts.UTC().Format(time.RFC3339)}
	if a := SanitizeMeta(entry.Agent); a != "" {
		meta = append(meta, "Agent: "+a)
	}
	if br := SanitizeMeta(entry.Branch); br != "" {
		meta = append(meta, "Branch: "+br)
	}
	fmt.Fprintf(&b, "> %s\n", strings.Join(meta, " | "))

	if goal := strings.TrimSpace(entry.Goal); goal != "" {
		fmt.Fprintf(&b, "\n## %s\n\n%s\n", SectionGoal, goal)
	}
	writeListSection(&b, SectionDecisions, entry.Decisions)
	writeListSection(&b, SectionCompleted, entry.Completed)
	writeListSection(&b, SectionNext, entry.NextSteps)
	writeListSection(&b, SectionBlockers, entry.Blockers)
	return b.String()
}

// EnsureGitExclude hides .relic/memory.md in .git/info/exclude so local handoff
// state stays out of team commits unless the user opts in with --track.
func EnsureGitExclude(projectDir string) (bool, error) {
	if !gitops.IsGitRepo(projectDir) {
		return false, nil
	}
	excludeFile, err := gitops.ExcludeFile(projectDir)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(excludeFile), 0o755); err != nil {
		return false, fmt.Errorf("create git exclude dir: %w", err)
	}
	if info, statErr := os.Lstat(excludeFile); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("refusing to write through symlink %q", excludeFile)
	}

	existing := ""
	if data, readErr := os.ReadFile(excludeFile); readErr == nil {
		existing = strings.ReplaceAll(string(data), "\r\n", "\n")
	} else if !os.IsNotExist(readErr) {
		return false, fmt.Errorf("read %q: %w", excludeFile, readErr)
	}

	block := excludeStartMarker + "\n" + excludeEntry + "\n" + excludeEndMarker
	updated := upsertBlock(existing, block)
	if updated == existing {
		return false, nil
	}
	if err := os.WriteFile(excludeFile, []byte(updated), 0o644); err != nil {
		return false, fmt.Errorf("write %q: %w", excludeFile, err)
	}
	return true, nil
}

// RemoveGitExclude deletes Relic's memory exclude block from .git/info/exclude if present.
func RemoveGitExclude(projectDir string) (bool, error) {
	if !gitops.IsGitRepo(projectDir) {
		return false, nil
	}
	excludeFile, err := gitops.ExcludeFile(projectDir)
	if err != nil {
		return false, err
	}
	info, statErr := os.Lstat(excludeFile)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return false, nil
		}
		return false, statErr
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("refusing to modify symlink %q", excludeFile)
	}
	data, err := os.ReadFile(excludeFile)
	if err != nil {
		return false, err
	}
	original := strings.ReplaceAll(string(data), "\r\n", "\n")
	updated, changed := removeBlock(original)
	if !changed {
		return false, nil
	}
	if err := os.WriteFile(excludeFile, []byte(updated), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

func checkNoSymlinks(projectDir string) error {
	dir := filepath.Join(filepath.Clean(projectDir), DirName)
	if info, err := os.Lstat(dir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to use symlinked directory %q", dir)
		}
		if !info.IsDir() {
			return fmt.Errorf("%q is not a directory", dir)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat %q: %w", dir, err)
	}

	file := filepath.Join(dir, FileName)
	if info, err := os.Lstat(file); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to use symlinked file %q", file)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat %q: %w", file, err)
	}
	return nil
}

func writeAtomic(projectDir, content string) (string, error) {
	dir := filepath.Join(filepath.Clean(projectDir), DirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create %q: %w", dir, err)
	}
	target := filepath.Join(dir, FileName)

	tmp, err := os.CreateTemp(dir, ".memory-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temp memory file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("chmod temp memory file: %w", err)
	}
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("write temp memory file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close temp memory file: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return "", fmt.Errorf("replace %q: %w", target, err)
	}
	cleanup = false
	return target, nil
}

func validateEntry(e Entry) error {
	if strings.ContainsRune(e.Goal, '\x00') {
		return errors.New("goal must not contain NUL bytes")
	}
	for _, list := range [][]string{e.Decisions, e.Completed, e.NextSteps, e.Blockers} {
		for _, item := range list {
			if _, err := SanitizeLine(item); err != nil {
				return err
			}
		}
	}
	if strings.TrimSpace(e.Goal) == "" &&
		len(e.Decisions) == 0 &&
		len(e.Completed) == 0 &&
		len(e.NextSteps) == 0 &&
		len(e.Blockers) == 0 {
		return errors.New("provide at least one of goal, decisions, completed, next_steps, or blockers")
	}
	return nil
}

// SanitizeLine trims a single-line handoff bullet and strips an optional leading "- " or "* ".
func SanitizeLine(raw string) (string, error) {
	if strings.ContainsAny(raw, "\r\n\x00") {
		return "", errors.New("memory note must be a single line without NUL or newline characters")
	}
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "- ") || strings.HasPrefix(s, "* ") {
		s = strings.TrimSpace(s[2:])
	}
	if s == "" || s == "-" || s == "*" {
		return "", errors.New("memory note must not be empty")
	}
	return s, nil
}

// SanitizeMeta normalizes metadata values for handoff headers by replacing pipes
// and stripping NUL and newline characters.
func SanitizeMeta(raw string) string {
	s := strings.ReplaceAll(raw, "|", "/")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\x00", "")
	return strings.TrimSpace(s)
}

// NormalizeSection maps common section aliases to canonical handoff Markdown headings.
func NormalizeSection(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "next", "next steps", "next_steps", "todo":
		return SectionNext
	case "goal", "current goal", "current_goal":
		return SectionGoal
	case "decision", "decisions", "context", "decisions & context":
		return SectionDecisions
	case "done", "completed", "completed so far":
		return SectionCompleted
	case "blocker", "blockers", "notes", "blockers & notes":
		return SectionBlockers
	default:
		for _, s := range orderedSections {
			if strings.EqualFold(s, strings.TrimSpace(raw)) {
				return s
			}
		}
		return strings.TrimSpace(raw)
	}
}

func writeListSection(b *strings.Builder, heading string, items []string) {
	var clean []string
	for _, item := range items {
		if trimmed, err := SanitizeLine(item); err == nil {
			clean = append(clean, trimmed)
		}
	}
	if len(clean) == 0 {
		return
	}
	fmt.Fprintf(b, "\n## %s\n\n", heading)
	for _, item := range clean {
		fmt.Fprintf(b, "- %s\n", item)
	}
}

// InsertBullet appends a single-line bullet under section in an existing handoff Markdown
// document, refreshing the "> Updated:" metadata line and normalizing CRLF/CR line endings.
func InsertBullet(existing, section, bullet, agent, projectDir string) string {
	norm := strings.ReplaceAll(existing, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	lines := strings.Split(norm, "\n")

	metaParts := []string{"Updated: " + time.Now().UTC().Format(time.RFC3339)}
	if a := SanitizeMeta(agent); a != "" {
		metaParts = append(metaParts, "Agent: "+a)
	}
	if strings.TrimSpace(projectDir) != "" && gitops.IsGitRepo(projectDir) {
		if br := SanitizeMeta(gitops.CurrentBranch(projectDir)); br != "" {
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

func upsertBlock(existing, block string) string {
	startIdx := strings.Index(existing, excludeStartMarker)
	endIdx := strings.Index(existing, excludeEndMarker)
	if startIdx >= 0 && endIdx > startIdx {
		after := endIdx + len(excludeEndMarker)
		return existing[:startIdx] + block + existing[after:]
	}
	trimmed := strings.TrimRight(existing, "\n")
	if trimmed == "" {
		return block + "\n"
	}
	return trimmed + "\n\n" + block + "\n"
}

func removeBlock(existing string) (string, bool) {
	startIdx := strings.Index(existing, excludeStartMarker)
	endIdx := strings.Index(existing, excludeEndMarker)
	if startIdx < 0 || endIdx <= startIdx {
		return existing, false
	}
	after := endIdx + len(excludeEndMarker)
	if after < len(existing) && existing[after] == '\n' {
		after++
	}
	before := strings.TrimRight(existing[:startIdx], "\n")
	rest := strings.TrimLeft(existing[after:], "\n")
	switch {
	case before == "" && rest == "":
		return "", true
	case before == "":
		return rest, true
	case rest == "":
		return before + "\n", true
	default:
		return before + "\n\n" + rest, true
	}
}
