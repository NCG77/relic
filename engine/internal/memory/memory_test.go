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

func TestGitExclude_SymlinkGitfileAndWorktreeValidation(t *testing.T) {
	runGit := func(t *testing.T, dir string, args ...string) {
		t.Helper()
		cmdArgs := append([]string{"-C", dir}, args...)
		if out, err := exec.Command("git", cmdArgs...).CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	t.Run("rejects symlinked .git", func(t *testing.T) {
		proj := t.TempDir()
		initGit(t, proj)
		outsideGit := filepath.Join(t.TempDir(), "real.git")
		if err := os.Rename(filepath.Join(proj, ".git"), outsideGit); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideGit, filepath.Join(proj, ".git")); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if _, err := EnsureGitExclude(proj); err == nil {
			t.Fatal("expected EnsureGitExclude to reject symlinked .git")
		}
		if _, err := RemoveGitExclude(proj); err == nil {
			t.Fatal("expected RemoveGitExclude to reject symlinked .git")
		}
	})

	t.Run("rejects symlinked .git/info", func(t *testing.T) {
		proj := t.TempDir()
		initGit(t, proj)
		outside := t.TempDir()
		infoDir := filepath.Join(proj, ".git", "info")
		if err := os.RemoveAll(infoDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, infoDir); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if _, err := EnsureGitExclude(proj); err == nil {
			t.Fatal("expected EnsureGitExclude to reject symlinked .git/info")
		}
		if _, err := os.Stat(filepath.Join(outside, "exclude")); !os.IsNotExist(err) {
			t.Fatalf("outside exclude must not be created: err=%v", err)
		}
		if _, err := RemoveGitExclude(proj); err == nil {
			t.Fatal("expected RemoveGitExclude to reject symlinked .git/info")
		}
	})

	t.Run("rejects symlinked .git/info/exclude", func(t *testing.T) {
		proj := t.TempDir()
		initGit(t, proj)
		outsideTarget := filepath.Join(t.TempDir(), "target.txt")
		orig := "# relic:memory:start\n.relic/memory.md\n# relic:memory:end\n"
		if err := os.WriteFile(outsideTarget, []byte(orig), 0o644); err != nil {
			t.Fatal(err)
		}
		excludePath := filepath.Join(proj, ".git", "info", "exclude")
		_ = os.Remove(excludePath)
		if err := os.Symlink(outsideTarget, excludePath); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if _, err := EnsureGitExclude(proj); err == nil {
			t.Fatal("expected EnsureGitExclude to reject symlinked .git/info/exclude")
		}
		if _, err := RemoveGitExclude(proj); err == nil {
			t.Fatal("expected RemoveGitExclude to reject symlinked .git/info/exclude")
		}
		got, err := os.ReadFile(outsideTarget)
		if err != nil || string(got) != orig {
			t.Fatalf("outside target was modified: data=%q err=%v", string(got), err)
		}
	})

	t.Run("rejects unverified external gitfile", func(t *testing.T) {
		proj := t.TempDir()
		initGit(t, proj)
		outsideGit := filepath.Join(t.TempDir(), "external-gitdir")
		if err := os.Rename(filepath.Join(proj, ".git"), outsideGit); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(outsideGit, "info", "exclude"))
		if err := os.WriteFile(filepath.Join(proj, ".git"), []byte("gitdir: "+outsideGit+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := EnsureGitExclude(proj); err == nil {
			t.Fatal("expected EnsureGitExclude to reject unverified external gitfile")
		}
		if _, err := os.Stat(filepath.Join(outsideGit, "info", "exclude")); !os.IsNotExist(err) {
			t.Fatalf("external gitdir info/exclude must not be created: err=%v", err)
		}
		if _, err := RemoveGitExclude(proj); err == nil {
			t.Fatal("expected RemoveGitExclude to reject unverified external gitfile")
		}
	})

	t.Run("allows symlinked repo root", func(t *testing.T) {
		realRepo := t.TempDir()
		initGit(t, realRepo)
		linkRepo := filepath.Join(t.TempDir(), "repo-link")
		if err := os.Symlink(realRepo, linkRepo); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		added, err := EnsureGitExclude(linkRepo)
		if err != nil || !added {
			t.Fatalf("EnsureGitExclude through symlinked repo failed: added=%v err=%v", added, err)
		}
		removed, err := RemoveGitExclude(linkRepo)
		if err != nil || !removed {
			t.Fatalf("RemoveGitExclude through symlinked repo failed: removed=%v err=%v", removed, err)
		}
	})

	t.Run("allows legitimate git worktree", func(t *testing.T) {
		mainRepo := t.TempDir()
		initGit(t, mainRepo)
		runGit(t, mainRepo, "config", "user.email", "test@example.com")
		runGit(t, mainRepo, "config", "user.name", "Test User")
		if err := os.WriteFile(filepath.Join(mainRepo, "README.md"), []byte("# Main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit(t, mainRepo, "add", "README.md")
		runGit(t, mainRepo, "commit", "-m", "initial")

		wtDir := filepath.Join(t.TempDir(), "wt")
		runGit(t, mainRepo, "worktree", "add", wtDir, "-b", "wt-mem")

		added, err := EnsureGitExclude(wtDir)
		if err != nil || !added {
			t.Fatalf("EnsureGitExclude on worktree failed: added=%v err=%v", added, err)
		}
		data, err := os.ReadFile(filepath.Join(mainRepo, ".git", "info", "exclude"))
		if err != nil || !strings.Contains(string(data), ".relic/memory.md") {
			t.Fatalf("expected .relic/memory.md in common info/exclude, got %q err=%v", string(data), err)
		}
		removed, err := RemoveGitExclude(wtDir)
		if err != nil || !removed {
			t.Fatalf("RemoveGitExclude on worktree failed: removed=%v err=%v", removed, err)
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
