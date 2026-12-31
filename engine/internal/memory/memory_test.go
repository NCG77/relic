package memory

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSaveReadAppendClearAndGitExclude(t *testing.T) {
	dir := t.TempDir()
	initGit(t, dir)

	if _, exists, err := Read(dir); err != nil || exists {
		t.Fatalf("expected empty memory initially, exists=%v err=%v", exists, err)
	}

	path, err := Save(dir, Entry{
		Goal:      "Finish OAuth refresh token flow",
		Decisions: []string{"Store refresh tokens in HttpOnly cookies"},
		Completed: []string{"Added token rotation endpoint"},
		NextSteps: []string{"Wire frontend retry interceptor"},
		Blockers:  []string{"Waiting on staging client ID"},
		Agent:     "antigravity",
	})
	if err != nil {
		t.Fatalf("Save error: %v", err)
	}
	if filepath.Clean(path) != filepath.Clean(Path(dir)) {
		t.Fatalf("unexpected path %q", path)
	}

	if _, err := EnsureGitExclude(dir); err != nil {
		t.Fatalf("EnsureGitExclude error: %v", err)
	}
	excludeData, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(excludeData), ".relic/memory.md") {
		t.Fatalf("expected .relic/memory.md in .git/info/exclude, got:\n%s", string(excludeData))
	}

	if _, err := AppendNote(dir, "next", "Run integration test suite", "claude"); err != nil {
		t.Fatalf("AppendNote error: %v", err)
	}
	got, exists, err := Read(dir)
	if err != nil || !exists {
		t.Fatalf("Read error: exists=%v err=%v", exists, err)
	}
	for _, want := range []string{
		"Finish OAuth refresh token flow",
		"Store refresh tokens in HttpOnly cookies",
		"Run integration test suite",
		"Agent: claude",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in memory:\n%s", want, got)
		}
	}

	removed, err := Clear(dir)
	if err != nil || !removed {
		t.Fatalf("Clear failed: removed=%v err=%v", removed, err)
	}
	if _, exists, err := Read(dir); err != nil || exists {
		t.Fatalf("expected memory cleared, exists=%v err=%v", exists, err)
	}
	excludeAfter, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(excludeAfter), ".relic/memory.md") {
		t.Fatalf("expected exclude entry removed, got:\n%s", string(excludeAfter))
	}
}

func TestValidationAndSymlinkRejection(t *testing.T) {
	dir := t.TempDir()

	if _, err := Save(dir, Entry{}); err == nil {
		t.Fatal("expected empty entry to fail")
	}
	if _, err := AppendNote(dir, "next", "line1\nline2", "agy"); err == nil {
		t.Fatal("expected multi-line note to fail")
	}
	if _, err := AppendNote(dir, "next", "   -  ", "agy"); err == nil {
		t.Fatal("expected bare dash note to fail")
	}

	outside := t.TempDir()
	linkDir := filepath.Join(dir, DirName)
	if err := os.Symlink(outside, linkDir); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := Save(dir, Entry{Goal: "blocked"}); err == nil {
		t.Fatal("expected symlinked .relic directory to be rejected")
	}
}

func TestSanitizeLine(t *testing.T) {
	valid := []struct {
		raw  string
		want string
	}{
		{"  Add unit tests  ", "Add unit tests"},
		{"- Leading dash bullet", "Leading dash bullet"},
		{"* Leading star bullet", "Leading star bullet"},
		{"  -   Trimmed dash bullet  ", "Trimmed dash bullet"},
		{"--not-a-bullet", "--not-a-bullet"},
	}
	for _, tc := range valid {
		got, err := SanitizeLine(tc.raw)
		if err != nil {
			t.Errorf("SanitizeLine(%q) unexpected error: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("SanitizeLine(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	invalid := []string{"", "   ", "-", "*", "-   ", "*   ", "a\nb", "a\rb", "a\x00b"}
	for _, raw := range invalid {
		if got, err := SanitizeLine(raw); err == nil {
			t.Errorf("SanitizeLine(%q) = %q, want error", raw, got)
		}
	}
}

func TestSanitizeMeta(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"  claude  ", "claude"},
		{"a | b | c", "a / b / c"},
		{"agent\r\nname\x00", "agentname"},
		{"  \r\n\x00  ", ""},
	}
	for _, tc := range cases {
		if got := SanitizeMeta(tc.raw); got != tc.want {
			t.Errorf("SanitizeMeta(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestNormalizeSection(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", SectionNext},
		{"  ", SectionNext},
		{"next", SectionNext},
		{"Next Steps", SectionNext},
		{"next_steps", SectionNext},
		{"TODO", SectionNext},
		{"goal", SectionGoal},
		{"CURRENT GOAL", SectionGoal},
		{"current_goal", SectionGoal},
		{"decision", SectionDecisions},
		{"Decisions", SectionDecisions},
		{"context", SectionDecisions},
		{"Decisions & Context", SectionDecisions},
		{"done", SectionCompleted},
		{"completed", SectionCompleted},
		{"Completed So Far", SectionCompleted},
		{"blocker", SectionBlockers},
		{"blockers", SectionBlockers},
		{"notes", SectionBlockers},
		{"Blockers & Notes", SectionBlockers},
		{"  Custom Section  ", "Custom Section"},
	}
	for _, tc := range cases {
		if got := NormalizeSection(tc.raw); got != tc.want {
			t.Errorf("NormalizeSection(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestInsertBullet(t *testing.T) {
	t.Run("appends to existing section, normalizes CRLF and CR, and skips git when projectDir is blank", func(t *testing.T) {
		existing := "# Project Memory & Handoff\r\n\r\n> Updated: 2026-01-01T00:00:00Z | Agent: old\r\n\r\n## Next Steps\r\r- First item\r\r## Blockers & Notes\r\n\r\n- Existing blocker\r\n"
		got := InsertBullet(existing, SectionNext, "Second item", "claude | v2", "   ")

		if strings.Contains(got, "\r") {
			t.Fatalf("expected LF-only output, got CR in:\n%q", got)
		}
		for _, want := range []string{
			"Agent: claude / v2",
			"- First item\n- Second item",
			"## Blockers & Notes",
			"- Existing blocker",
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("InsertBullet output missing %q:\n%s", want, got)
			}
		}
		if strings.Contains(got, "Branch:") {
			t.Fatalf("expected no Branch metadata when projectDir is blank, got:\n%s", got)
		}
	})

	t.Run("creates missing section and includes git branch when projectDir is a git repo", func(t *testing.T) {
		repoDir := t.TempDir()
		initGitWithBranch(t, repoDir, "feat/shared-helpers")

		existing := "# Project Memory & Handoff\n\n> Updated: 2026-01-01T00:00:00Z\n\n## Current Goal\n\nShip v1\n"
		got := InsertBullet(existing, SectionDecisions, "Reuse shared helpers", "codex", repoDir)

		for _, want := range []string{
			"Agent: codex",
			"Branch: feat/shared-helpers",
			"## Decisions & Context\n\n- Reuse shared helpers\n",
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("InsertBullet output missing %q:\n%s", want, got)
			}
		}
	})
}

func TestNewSingleNoteEntry(t *testing.T) {
	t.Run("populates each section via aliases and skips git lookup when projectDir is empty", func(t *testing.T) {
		before := time.Now().UTC().Add(-time.Second)

		goalEntry := NewSingleNoteEntry("goal", "Finish migration", "claude | 1", "")
		if goalEntry.Goal != "Finish migration" {
			t.Fatalf("Goal = %q, want %q", goalEntry.Goal, "Finish migration")
		}
		if goalEntry.Agent != "claude / 1" {
			t.Fatalf("Agent = %q, want %q", goalEntry.Agent, "claude / 1")
		}
		if goalEntry.Branch != "" {
			t.Fatalf("Branch = %q, want empty when projectDir is empty", goalEntry.Branch)
		}
		if goalEntry.UpdatedAt.Location() != time.UTC || goalEntry.UpdatedAt.Before(before) {
			t.Fatalf("unexpected UpdatedAt: %v", goalEntry.UpdatedAt)
		}

		decEntry := NewSingleNoteEntry("decisions", "Use SQLite", "claude", "  ")
		if !slices.Equal(decEntry.Decisions, []string{"Use SQLite"}) {
			t.Fatalf("Decisions = %v, want [Use SQLite]", decEntry.Decisions)
		}

		doneEntry := NewSingleNoteEntry("done", "Added tests", "claude", "")
		if !slices.Equal(doneEntry.Completed, []string{"Added tests"}) {
			t.Fatalf("Completed = %v, want [Added tests]", doneEntry.Completed)
		}

		blockerEntry := NewSingleNoteEntry("notes", "Waiting on review", "claude", "")
		if !slices.Equal(blockerEntry.Blockers, []string{"Waiting on review"}) {
			t.Fatalf("Blockers = %v, want [Waiting on review]", blockerEntry.Blockers)
		}

		nextEntry := NewSingleNoteEntry("todo", "Cut release", "claude", "")
		if !slices.Equal(nextEntry.NextSteps, []string{"Cut release"}) {
			t.Fatalf("NextSteps = %v, want [Cut release]", nextEntry.NextSteps)
		}

		fallbackEntry := NewSingleNoteEntry("Custom Heading", "Fallback item", "claude", "")
		if !slices.Equal(fallbackEntry.NextSteps, []string{"Fallback item"}) {
			t.Fatalf("fallback NextSteps = %v, want [Fallback item]", fallbackEntry.NextSteps)
		}
	})

	t.Run("populates git branch when projectDir is a git repo", func(t *testing.T) {
		repoDir := t.TempDir()
		initGitWithBranch(t, repoDir, "feat/entry-builder")

		entry := NewSingleNoteEntry(SectionNext, "Verify CI", "codex", repoDir)
		if entry.Branch != "feat/entry-builder" {
			t.Fatalf("Branch = %q, want %q", entry.Branch, "feat/entry-builder")
		}
		if !slices.Equal(entry.NextSteps, []string{"Verify CI"}) {
			t.Fatalf("NextSteps = %v, want [Verify CI]", entry.NextSteps)
		}
	})
}

func initGit(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "init")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, string(out))
	}
}

func initGitWithBranch(t *testing.T, dir, branch string) {
	t.Helper()
	initGit(t, dir)
	for _, args := range [][]string{
		{"checkout", "-b", branch},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@example.com"},
		{"commit", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
}
