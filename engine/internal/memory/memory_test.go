package memory

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/gitops"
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

func TestGitExclude_WorktreeAndSubdirectory(t *testing.T) {
	mainRepo := t.TempDir()
	initGit(t, mainRepo)
	runMemoryGit(t, mainRepo, "config", "user.email", "test@example.com")
	runMemoryGit(t, mainRepo, "config", "user.name", "Test User")
	if err := os.WriteFile(filepath.Join(mainRepo, "README.md"), []byte("# Main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runMemoryGit(t, mainRepo, "add", "README.md")
	runMemoryGit(t, mainRepo, "commit", "-m", "init")

	worktreeDir := filepath.Join(t.TempDir(), "linked-wt")
	runMemoryGit(t, mainRepo, "worktree", "add", "-b", "wt-memory", worktreeDir)

	nestedSubdir := filepath.Join(worktreeDir, "packages", "web")
	if err := os.MkdirAll(nestedSubdir, 0o755); err != nil {
		t.Fatal(err)
	}

	excludePath, err := gitops.ExcludeFile(worktreeDir)
	if err != nil {
		t.Fatalf("gitops.ExcludeFile(worktreeDir) error: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(excludePath, []byte("# user entries\n*.local\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// EnsureGitExclude from worktree root writes the memory block and preserves user entries.
	changed, err := EnsureGitExclude(worktreeDir)
	if err != nil || !changed {
		t.Fatalf("EnsureGitExclude(worktreeDir) = (%v, %v), want (true, nil)", changed, err)
	}
	data, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "*.local") || !strings.Contains(text, excludeStartMarker+"\n"+excludeEntry+"\n"+excludeEndMarker) {
		t.Fatalf("unexpected exclude content after EnsureGitExclude(worktreeDir):\n%s", text)
	}

	// Idempotent re-run returns changed=false.
	changed, err = EnsureGitExclude(worktreeDir)
	if err != nil || changed {
		t.Fatalf("EnsureGitExclude(worktreeDir) second call = (%v, %v), want (false, nil)", changed, err)
	}

	// RemoveGitExclude from nested subdirectory removes the block and preserves user entries.
	changed, err = RemoveGitExclude(nestedSubdir)
	if err != nil || !changed {
		t.Fatalf("RemoveGitExclude(nestedSubdir) = (%v, %v), want (true, nil)", changed, err)
	}
	data, err = os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	text = string(data)
	if !strings.Contains(text, "*.local") {
		t.Fatalf("RemoveGitExclude(nestedSubdir) lost user entry:\n%s", text)
	}
	if strings.Contains(text, excludeEntry) || strings.Contains(text, excludeStartMarker) {
		t.Fatalf("RemoveGitExclude(nestedSubdir) left memory exclude block:\n%s", text)
	}

	// Idempotent removal returns changed=false.
	changed, err = RemoveGitExclude(nestedSubdir)
	if err != nil || changed {
		t.Fatalf("RemoveGitExclude(nestedSubdir) second call = (%v, %v), want (false, nil)", changed, err)
	}

	// EnsureGitExclude from nested subdirectory writes to the same worktree-resolved exclude file.
	changed, err = EnsureGitExclude(nestedSubdir)
	if err != nil || !changed {
		t.Fatalf("EnsureGitExclude(nestedSubdir) = (%v, %v), want (true, nil)", changed, err)
	}
	data, err = os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	text = string(data)
	if !strings.Contains(text, "*.local") || !strings.Contains(text, excludeEntry) {
		t.Fatalf("unexpected exclude content after EnsureGitExclude(nestedSubdir):\n%s", text)
	}

	// RemoveGitExclude from worktree root cleans it back up.
	changed, err = RemoveGitExclude(worktreeDir)
	if err != nil || !changed {
		t.Fatalf("RemoveGitExclude(worktreeDir) = (%v, %v), want (true, nil)", changed, err)
	}
	data, err = os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), excludeEntry) || !strings.Contains(string(data), "*.local") {
		t.Fatalf("unexpected exclude content after RemoveGitExclude(worktreeDir):\n%s", string(data))
	}

	// Non-Git directory is a clean no-op.
	nonGit := t.TempDir()
	if changed, err := EnsureGitExclude(nonGit); err != nil || changed {
		t.Fatalf("EnsureGitExclude(nonGit) = (%v, %v), want (false, nil)", changed, err)
	}
	if changed, err := RemoveGitExclude(nonGit); err != nil || changed {
		t.Fatalf("RemoveGitExclude(nonGit) = (%v, %v), want (false, nil)", changed, err)
	}
}

func runMemoryGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmdArgs := append([]string{"-C", dir}, args...)
	if out, err := exec.Command("git", cmdArgs...).CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func initGit(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "init")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, string(out))
	}
}
