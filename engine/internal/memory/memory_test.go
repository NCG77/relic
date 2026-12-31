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

func initGit(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "init")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, string(out))
	}
}

func TestParseRoundTripAndEdgeCases(t *testing.T) {
	ts := time.Date(2026, 4, 15, 10, 30, 0, 0, time.UTC)
	orig := Entry{
		Goal:      "Finish parser implementation",
		Decisions: []string{"Use stdlib only", "Preserve canonical section order"},
		Completed: []string{"Added lexer"},
		NextSteps: []string{"Add unit tests", "Update docs"},
		Blockers:  []string{"Need sample fixtures"},
		Agent:     "claude",
		Branch:    "feat/parser",
		UpdatedAt: ts,
	}

	rendered := Render(orig)
	parsed := Parse(rendered)

	if parsed.Goal != orig.Goal {
		t.Fatalf("Goal = %q, want %q", parsed.Goal, orig.Goal)
	}
	if !slices.Equal(parsed.Decisions, orig.Decisions) {
		t.Fatalf("Decisions = %v, want %v", parsed.Decisions, orig.Decisions)
	}
	if !slices.Equal(parsed.Completed, orig.Completed) {
		t.Fatalf("Completed = %v, want %v", parsed.Completed, orig.Completed)
	}
	if !slices.Equal(parsed.NextSteps, orig.NextSteps) {
		t.Fatalf("NextSteps = %v, want %v", parsed.NextSteps, orig.NextSteps)
	}
	if !slices.Equal(parsed.Blockers, orig.Blockers) {
		t.Fatalf("Blockers = %v, want %v", parsed.Blockers, orig.Blockers)
	}
	if parsed.Agent != orig.Agent || parsed.Branch != orig.Branch || !parsed.UpdatedAt.Equal(orig.UpdatedAt) {
		t.Fatalf("metadata mismatch: got agent=%q branch=%q updated=%v", parsed.Agent, parsed.Branch, parsed.UpdatedAt)
	}
	if Render(parsed) != rendered {
		t.Fatalf("round-trip Render mismatch:\n--- got ---\n%s\n--- want ---\n%s", Render(parsed), rendered)
	}

	// Edge cases: BOM, CRLF, STATUS.md title, '*' bullets, and unknown section ignored.
	raw := "\uFEFF# Project Status: demo\r\n\r\n> Updated: 2026-04-15T10:30:00Z | Agent: codex\r\n\r\n## Current Goal\r\n\r\nLine 1\r\nLine 2\r\n\r\n## Unknown Section\r\n\r\n- Should be ignored\r\n\r\n## Next Steps\r\n\r\n* Star bullet\r\n- Dash bullet\r\n"
	edge := Parse(raw)
	if edge.Goal != "Line 1\nLine 2" {
		t.Fatalf("edge Goal = %q, want %q", edge.Goal, "Line 1\nLine 2")
	}
	if !slices.Equal(edge.NextSteps, []string{"Star bullet", "Dash bullet"}) {
		t.Fatalf("edge NextSteps = %v", edge.NextSteps)
	}
	if len(edge.Decisions) != 0 || len(edge.Completed) != 0 || len(edge.Blockers) != 0 {
		t.Fatalf("expected unknown section to be ignored, got: %+v", edge)
	}
}

func TestSave_MergeByDefaultAndReplace(t *testing.T) {
	dir := t.TempDir()
	initGit(t, dir)

	t1 := time.Date(2026, 4, 15, 10, 0, 0, 0, time.UTC)
	if _, err := Save(dir, Entry{
		Goal:      "Initial goal",
		Decisions: []string{"Keep zero dependencies"},
		Completed: []string{"Scaffolded module"},
		NextSteps: []string{"Implement merge"},
		Blockers:  []string{"Waiting on review"},
		Agent:     "antigravity",
		UpdatedAt: t1,
	}); err != nil {
		t.Fatalf("initial Save error: %v", err)
	}

	// Partial save updating only Goal preserves all other sections and refreshes UpdatedAt.
	t2 := t1.Add(5 * time.Minute)
	if _, err := Save(dir, Entry{
		Goal:      "Updated goal",
		UpdatedAt: t2,
	}); err != nil {
		t.Fatalf("partial Save error: %v", err)
	}

	got, exists, err := Read(dir)
	if err != nil || !exists {
		t.Fatalf("Read error: exists=%v err=%v", exists, err)
	}
	for _, want := range []string{
		"Updated: 2026-04-15T10:05:00Z",
		"Agent: antigravity",
		"Updated goal",
		"Keep zero dependencies",
		"Scaffolded module",
		"Implement merge",
		"Waiting on review",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("merged memory.md missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Initial goal") {
		t.Fatalf("expected old goal to be replaced:\n%s", got)
	}

	// Explicit Replace overwrites the full snapshot with only supplied fields.
	if _, err := Save(dir, Entry{
		Goal:  "Fresh milestone",
		Agent: "claude",
	}, SaveOptions{Replace: true}); err != nil {
		t.Fatalf("replace Save error: %v", err)
	}
	replaced, exists, err := Read(dir)
	if err != nil || !exists {
		t.Fatalf("Read after replace error: exists=%v err=%v", exists, err)
	}
	if !strings.Contains(replaced, "Fresh milestone") || !strings.Contains(replaced, "Agent: claude") {
		t.Fatalf("replaced memory.md missing new fields:\n%s", replaced)
	}
	for _, unwanted := range []string{"Keep zero dependencies", "Scaffolded module", "Implement merge", "Waiting on review"} {
		if strings.Contains(replaced, unwanted) {
			t.Fatalf("replaced memory.md should not contain %q:\n%s", unwanted, replaced)
		}
	}
}

func TestSave_MaxBytesEnforcedAfterMerge(t *testing.T) {
	dir := t.TempDir()
	// Save an entry close to MaxBytes.
	largeGoal := strings.Repeat("a", MaxBytes-2048)
	if _, err := Save(dir, Entry{Goal: largeGoal}); err != nil {
		t.Fatalf("initial large Save failed: %v", err)
	}

	// A small partial update that pushes the merged result over MaxBytes must fail.
	extra := strings.Repeat("b", 4096)
	if _, err := Save(dir, Entry{NextSteps: []string{extra}}); err == nil {
		t.Fatal("expected merged memory exceeding MaxBytes to fail")
	}

	// Existing file must remain intact.
	got, exists, err := Read(dir)
	if err != nil || !exists || !strings.Contains(got, largeGoal[:64]) {
		t.Fatalf("expected existing memory.md to remain intact after MaxBytes failure")
	}
}
