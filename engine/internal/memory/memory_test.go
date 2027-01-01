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

func TestGitExclude_CRLFMarkerWhitespaceNestedEndAndCoexistingSyncBlock(t *testing.T) {
	dir := t.TempDir()
	initGit(t, dir)

	excludePath := filepath.Join(dir, ".git", "info", "exclude")
	seed := "# user rules\r\n*.log\r\n\r\n \t # relic:memory:start \t \r\nold/path.md\r\n# relic:memory:end\r\ncanary\r\n# relic:memory:end \t \r\n\r\n# relic:start\r\nCLAUDE.md\r\n# relic:end\r\n"
	if err := os.WriteFile(excludePath, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	changed, err := EnsureGitExclude(dir)
	if err != nil || !changed {
		t.Fatalf("EnsureGitExclude() = (%v, %v), want (true, nil)", changed, err)
	}

	got, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	wantAfterEnsure := "# user rules\n*.log\n\n# relic:memory:start\n.relic/memory.md\n# relic:memory:end\n\n# relic:start\nCLAUDE.md\n# relic:end\n"
	if string(got) != wantAfterEnsure {
		t.Fatalf("unexpected exclude content after EnsureGitExclude:\ngot:  %q\nwant: %q", string(got), wantAfterEnsure)
	}

	// Second call is a no-op and reports changed=false.
	changedAgain, err := EnsureGitExclude(dir)
	if err != nil || changedAgain {
		t.Fatalf("second EnsureGitExclude() = (%v, %v), want (false, nil)", changedAgain, err)
	}

	// Removing memory exclude block preserves user entries and coexisting sync block.
	removed, err := RemoveGitExclude(dir)
	if err != nil || !removed {
		t.Fatalf("RemoveGitExclude() = (%v, %v), want (true, nil)", removed, err)
	}
	gotAfterRemove, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	wantAfterRemove := "# user rules\n*.log\n\n# relic:start\nCLAUDE.md\n# relic:end\n"
	if string(gotAfterRemove) != wantAfterRemove {
		t.Fatalf("unexpected exclude content after RemoveGitExclude:\ngot:  %q\nwant: %q", string(gotAfterRemove), wantAfterRemove)
	}

	// Second remove is a no-op and reports changed=false.
	removedAgain, err := RemoveGitExclude(dir)
	if err != nil || removedAgain {
		t.Fatalf("second RemoveGitExclude() = (%v, %v), want (false, nil)", removedAgain, err)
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
