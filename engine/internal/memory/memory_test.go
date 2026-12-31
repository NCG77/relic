package memory

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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

func TestGitExclude_SymlinkAndWorktreeValidation(t *testing.T) {
	t.Run("rejects symlinked .git/info directory", func(t *testing.T) {
		proj := t.TempDir()
		outside := t.TempDir()
		initGit(t, proj)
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
			t.Fatalf("outside/exclude must not be created, stat err=%v", err)
		}
		if _, err := RemoveGitExclude(proj); err == nil {
			t.Fatal("expected RemoveGitExclude to reject symlinked .git/info")
		}
	})

	t.Run("rejects symlinked .git/info/exclude file", func(t *testing.T) {
		proj := t.TempDir()
		outside := t.TempDir()
		initGit(t, proj)
		target := filepath.Join(outside, "target.txt")
		original := excludeStartMarker + "\n" + excludeEntry + "\n" + excludeEndMarker + "\nkeep\n"
		if err := os.WriteFile(target, []byte(original), 0o644); err != nil {
			t.Fatal(err)
		}
		excludePath := filepath.Join(proj, ".git", "info", "exclude")
		_ = os.Remove(excludePath)
		if err := os.Symlink(target, excludePath); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if _, err := EnsureGitExclude(proj); err == nil {
			t.Fatal("expected EnsureGitExclude to reject symlinked exclude file")
		}
		if _, err := RemoveGitExclude(proj); err == nil {
			t.Fatal("expected RemoveGitExclude to reject symlinked exclude file")
		}
		after, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != original {
			t.Fatalf("outside target was modified: %q", string(after))
		}
	})

	t.Run("rejects unverified external .git gitfile", func(t *testing.T) {
		proj := t.TempDir()
		outside := t.TempDir()
		initGit(t, proj)
		externalGitDir := filepath.Join(outside, "external-gitdir")
		if err := os.Rename(filepath.Join(proj, ".git"), externalGitDir); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(externalGitDir, "info", "exclude"))
		if err := os.WriteFile(filepath.Join(proj, ".git"), []byte("gitdir: "+externalGitDir+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := EnsureGitExclude(proj); err == nil {
			t.Fatal("expected EnsureGitExclude to reject unverified external .git gitfile")
		}
		if _, err := os.Stat(filepath.Join(externalGitDir, "info", "exclude")); !os.IsNotExist(err) {
			t.Fatalf("external-gitdir/info/exclude must not be created, stat err=%v", err)
		}
	})

	t.Run("allows symlinked repo root and legitimate git worktree", func(t *testing.T) {
		mainRepo := t.TempDir()
		initGit(t, mainRepo)
		runMemGit(t, mainRepo, "config", "user.email", "test@example.com")
		runMemGit(t, mainRepo, "config", "user.name", "Test User")
		if err := os.WriteFile(filepath.Join(mainRepo, "README.md"), []byte("# Main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runMemGit(t, mainRepo, "add", "README.md")
		runMemGit(t, mainRepo, "commit", "-m", "initial")

		linkRepo := filepath.Join(t.TempDir(), "repo-link")
		if err := os.Symlink(mainRepo, linkRepo); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if changed, err := EnsureGitExclude(linkRepo); err != nil || !changed {
			t.Fatalf("EnsureGitExclude through symlinked repo failed: changed=%v err=%v", changed, err)
		}
		if removed, err := RemoveGitExclude(linkRepo); err != nil || !removed {
			t.Fatalf("RemoveGitExclude through symlinked repo failed: removed=%v err=%v", removed, err)
		}

		wtDir := filepath.Join(t.TempDir(), "wt-mem")
		runMemGit(t, mainRepo, "worktree", "add", "-b", "wt-mem", wtDir)
		if changed, err := EnsureGitExclude(wtDir); err != nil || !changed {
			t.Fatalf("EnsureGitExclude in worktree failed: changed=%v err=%v", changed, err)
		}
		excludeData, err := os.ReadFile(filepath.Join(mainRepo, ".git", "info", "exclude"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(excludeData), excludeEntry) {
			t.Fatalf("expected %q in common .git/info/exclude, got:\n%s", excludeEntry, string(excludeData))
		}
		if removed, err := RemoveGitExclude(wtDir); err != nil || !removed {
			t.Fatalf("RemoveGitExclude in worktree failed: removed=%v err=%v", removed, err)
		}
	})
}

func runMemGit(t *testing.T, dir string, args ...string) {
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
