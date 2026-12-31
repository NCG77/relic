package gitops

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitOps_PinnedClonePullDiffCommitAndPush(t *testing.T) {
	remoteDir := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", remoteDir).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v\n%s", err, string(out))
	}

	seedDir := filepath.Join(t.TempDir(), "seed")
	runTestGit(t, "", "clone", remoteDir, seedDir)
	runTestGit(t, seedDir, "config", "user.email", "test@example.com")
	runTestGit(t, seedDir, "config", "user.name", "Test User")
	writeFile(t, filepath.Join(seedDir, "STYLE.md"), "# Style\n")
	runTestGit(t, seedDir, "add", ".")
	runTestGit(t, seedDir, "commit", "-m", "initial")
	runTestGit(t, seedDir, "push", "-u", "origin", "HEAD")

	runTestGit(t, seedDir, "checkout", "-b", "work")
	writeFile(t, filepath.Join(seedDir, "STYLE.md"), "# Work Style\n")
	runTestGit(t, seedDir, "add", "STYLE.md")
	runTestGit(t, seedDir, "commit", "-m", "work branch")
	runTestGit(t, seedDir, "push", "-u", "origin", "work")

	cloneDir := filepath.Join(t.TempDir(), "cloned-work")
	cloned, pulled, err := CloneOrPull(remoteDir, cloneDir, "work", false)
	if err != nil {
		t.Fatalf("CloneOrPull() clone error: %v", err)
	}
	if !cloned || pulled {
		t.Fatalf("expected cloned=true pulled=false, got cloned=%v pulled=%v", cloned, pulled)
	}
	if got := CurrentBranch(cloneDir); got != "work" {
		t.Fatalf("CurrentBranch() = %q, want work", got)
	}
	pinnedSHA := HeadCommit(cloneDir)
	if pinnedSHA == "" {
		t.Fatal("expected non-empty HeadCommit")
	}

	writeFile(t, filepath.Join(seedDir, "STYLE.md"), "# Work Style\n\n- Remote rule.\n")
	runTestGit(t, seedDir, "add", "STYLE.md")
	runTestGit(t, seedDir, "commit", "-m", "add remote rule")
	runTestGit(t, seedDir, "push")

	// Without forcePull, CloneOrPull must stay pinned at the original commit.
	cloned2, pulled2, err := CloneOrPull(remoteDir, cloneDir, "work", false)
	if err != nil || cloned2 || pulled2 {
		t.Fatalf("expected pinned clone (no auto-pull), got cloned=%v pulled=%v err=%v", cloned2, pulled2, err)
	}
	if got := HeadCommit(cloneDir); got != pinnedSHA {
		t.Fatalf("clone auto-pulled unexpectedly: got %s, want %s", got, pinnedSHA)
	}

	// Dry-run reports incoming commit and diff stat without advancing HEAD.
	dryRes, err := PullWithSummary(cloneDir, true)
	if err != nil {
		t.Fatalf("PullWithSummary(dryRun) error: %v", err)
	}
	if dryRes.Updated || !strings.Contains(dryRes.Commits, "add remote rule") || !strings.Contains(dryRes.DiffStat, "STYLE.md") {
		t.Fatalf("unexpected dry-run result: %+v", dryRes)
	}
	if got := HeadCommit(cloneDir); got != pinnedSHA {
		t.Fatalf("dry-run modified HEAD: got %s, want %s", got, pinnedSHA)
	}

	// Applying pull advances HEAD and reports the same diff summary.
	pullRes, err := PullWithSummary(cloneDir, false)
	if err != nil {
		t.Fatalf("PullWithSummary(apply) error: %v", err)
	}
	if !pullRes.Updated || !strings.Contains(pullRes.Commits, "add remote rule") {
		t.Fatalf("unexpected apply result: %+v", pullRes)
	}
	if got := HeadCommit(cloneDir); got == pinnedSHA {
		t.Fatal("expected HEAD to advance after PullWithSummary(apply)")
	}

	// Already up-to-date pull reports BeforeSHA == AfterSHA.
	noopRes, err := PullWithSummary(cloneDir, false)
	if err != nil || noopRes.Updated || noopRes.BeforeSHA != noopRes.AfterSHA {
		t.Fatalf("unexpected up-to-date result: %+v err=%v", noopRes, err)
	}

	// Security rejections.
	for _, bad := range []string{"ext::sh -c id", "fd::0", "git::https://example.com"} {
		if _, _, err := CloneOrPull(bad, filepath.Join(t.TempDir(), "bad-url"), "", false); err == nil {
			t.Errorf("expected error for unsafe transport %q", bad)
		}
	}
	if _, _, err := CloneOrPull(remoteDir, filepath.Join(t.TempDir(), "bad-branch"), "--upload-pack=evil", false); err == nil {
		t.Fatal("expected error for branch option injection")
	}
	if err := SwitchBranch(cloneDir, "-evil"); err == nil {
		t.Fatal("expected error for SwitchBranch option injection")
	}
	if _, err := CommitFile(cloneDir, "../outside", "bad"); err == nil {
		t.Fatal("expected error for CommitFile traversal")
	}

	runTestGit(t, cloneDir, "config", "user.email", "test@example.com")
	runTestGit(t, cloneDir, "config", "user.name", "Test User")
	writeFile(t, filepath.Join(cloneDir, "STYLE.md"), "# Work Style\n\n- Remote rule.\n- Early returns.\n")
	committed, err := CommitFile(cloneDir, "STYLE.md", "style: Early returns.")
	if err != nil || !committed {
		t.Fatalf("CommitFile() failed: committed=%v err=%v", committed, err)
	}
	if committedAgain, err := CommitFile(cloneDir, "STYLE.md", "style: Early returns."); err != nil || committedAgain {
		t.Fatalf("expected no-op commit to return false, got committed=%v err=%v", committedAgain, err)
	}
	if err := Push(cloneDir); err != nil {
		t.Fatalf("Push() error: %v", err)
	}

	// Diverged non-fast-forward pull must fail cleanly rather than force-merging.
	runTestGit(t, seedDir, "pull", "--ff-only")
	writeFile(t, filepath.Join(seedDir, "STYLE.md"), "# Diverged Remote\n")
	runTestGit(t, seedDir, "add", "STYLE.md")
	runTestGit(t, seedDir, "commit", "-m", "remote diverge")
	runTestGit(t, seedDir, "push")

	writeFile(t, filepath.Join(cloneDir, "STYLE.md"), "# Diverged Local\n")
	if _, err := CommitFile(cloneDir, "STYLE.md", "local diverge"); err != nil {
		t.Fatal(err)
	}
	if _, err := PullWithSummary(cloneDir, false); err == nil {
		t.Fatal("expected error on diverged non-fast-forward pull")
	}

	excludePath, err := ExcludeFile(cloneDir)
	if err != nil || excludePath == "" {
		t.Fatalf("ExcludeFile() failed: path=%q err=%v", excludePath, err)
	}
	if root, err := RepoRoot(cloneDir); err != nil || root == "" {
		t.Fatalf("RepoRoot() failed: root=%q err=%v", root, err)
	}
}

func TestGitOps_NonGitAndDetachedHead(t *testing.T) {
	nonGit := t.TempDir()
	if IsGitRepo(nonGit) {
		t.Fatal("expected IsGitRepo=false for plain temp dir")
	}
	if got := OriginURL(nonGit); got != "" {
		t.Fatalf("expected empty OriginURL, got %q", got)
	}
	if got := CurrentBranch(nonGit); got != "" {
		t.Fatalf("expected empty CurrentBranch, got %q", got)
	}
	if got := HeadCommit(nonGit); got != "" {
		t.Fatalf("expected empty HeadCommit, got %q", got)
	}
	if committed, err := CommitFile(nonGit, "STYLE.md", "msg"); err != nil || committed {
		t.Fatalf("expected CommitFile on non-git dir to return false,nil; got %v,%v", committed, err)
	}
	if err := Push(nonGit); err == nil {
		t.Fatal("expected Push on non-git dir to fail")
	}

	repo := t.TempDir()
	runTestGit(t, repo, "init")
	runTestGit(t, repo, "config", "user.email", "test@example.com")
	runTestGit(t, repo, "config", "user.name", "Test User")
	writeFile(t, filepath.Join(repo, "a.txt"), "hello\n")
	runTestGit(t, repo, "add", "a.txt")
	runTestGit(t, repo, "commit", "-m", "init")
	runTestGit(t, repo, "checkout", "--detach", "HEAD")
	if got := CurrentBranch(repo); got != "" {
		t.Fatalf("expected empty CurrentBranch on detached HEAD, got %q", got)
	}
}

func TestExcludeFile_ValidationAndWorktrees(t *testing.T) {
	t.Run("rejects symlinked .git entry", func(t *testing.T) {
		repo := t.TempDir()
		outside := t.TempDir()
		runTestGit(t, repo, "init")
		externalGit := filepath.Join(outside, "real-git")
		if err := os.Rename(filepath.Join(repo, ".git"), externalGit); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(externalGit, filepath.Join(repo, ".git")); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if _, err := ExcludeFile(repo); err == nil {
			t.Fatal("expected symlinked .git entry to be rejected")
		}
	})

	t.Run("rejects symlinked .git/info directory", func(t *testing.T) {
		repo := t.TempDir()
		outside := t.TempDir()
		runTestGit(t, repo, "init")
		infoDir := filepath.Join(repo, ".git", "info")
		if err := os.RemoveAll(infoDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, infoDir); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if _, err := ExcludeFile(repo); err == nil {
			t.Fatal("expected symlinked .git/info directory to be rejected")
		}
		if err := WriteExcludeFile(filepath.Join(infoDir, "exclude"), []byte("canary\n")); err == nil {
			t.Fatal("expected WriteExcludeFile to reject symlinked .git/info directory")
		}
		if _, err := os.Stat(filepath.Join(outside, "exclude")); !os.IsNotExist(err) {
			t.Fatalf("outside/exclude must not be created, stat err=%v", err)
		}
	})

	t.Run("rejects symlinked .git/info/exclude file", func(t *testing.T) {
		repo := t.TempDir()
		outside := t.TempDir()
		runTestGit(t, repo, "init")
		target := filepath.Join(outside, "target.txt")
		writeFile(t, target, "untouched\n")

		excludePath := filepath.Join(repo, ".git", "info", "exclude")
		_ = os.Remove(excludePath)
		if err := os.Symlink(target, excludePath); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if _, err := ExcludeFile(repo); err == nil {
			t.Fatal("expected symlinked .git/info/exclude file to be rejected")
		}
		if _, err := ReadExcludeFile(excludePath); err == nil {
			t.Fatal("expected ReadExcludeFile to reject symlinked exclude file")
		}
		if err := WriteExcludeFile(excludePath, []byte("overwritten\n")); err == nil {
			t.Fatal("expected WriteExcludeFile to reject symlinked exclude file")
		}
		got, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "untouched\n" {
			t.Fatalf("outside target was modified: %q", string(got))
		}
	})

	t.Run("rejects unverified external .git gitfile", func(t *testing.T) {
		repo := t.TempDir()
		outside := t.TempDir()
		runTestGit(t, repo, "init")
		externalGitDir := filepath.Join(outside, "external-gitdir")
		if err := os.Rename(filepath.Join(repo, ".git"), externalGitDir); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(repo, ".git"), "gitdir: "+externalGitDir+"\n")

		if _, err := ExcludeFile(repo); err == nil {
			t.Fatal("expected unverified external .git gitfile to be rejected")
		}
	})

	t.Run("allows symlinked repository root", func(t *testing.T) {
		realRepo := t.TempDir()
		runTestGit(t, realRepo, "init")
		linkRepo := filepath.Join(t.TempDir(), "repo-link")
		if err := os.Symlink(realRepo, linkRepo); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}

		got, err := ExcludeFile(linkRepo)
		if err != nil {
			t.Fatalf("ExcludeFile() through symlinked repo root failed: %v", err)
		}
		wantReal, err := filepath.EvalSymlinks(realRepo)
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(wantReal, ".git", "info", "exclude")
		if got != want {
			t.Fatalf("ExcludeFile() = %q, want %q", got, want)
		}
	})

	t.Run("allows legitimate git worktree and rejects symlinked common info", func(t *testing.T) {
		mainRepo := t.TempDir()
		runTestGit(t, mainRepo, "init")
		runTestGit(t, mainRepo, "config", "user.email", "test@example.com")
		runTestGit(t, mainRepo, "config", "user.name", "Test User")
		writeFile(t, filepath.Join(mainRepo, "README.md"), "# Main\n")
		runTestGit(t, mainRepo, "add", "README.md")
		runTestGit(t, mainRepo, "commit", "-m", "initial")

		wtDir := filepath.Join(t.TempDir(), "wt-feature")
		runTestGit(t, mainRepo, "worktree", "add", "-b", "feature", wtDir)

		got, err := ExcludeFile(wtDir)
		if err != nil {
			t.Fatalf("ExcludeFile() on worktree failed: %v", err)
		}
		realMain, err := filepath.EvalSymlinks(mainRepo)
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(realMain, ".git", "info", "exclude")
		if got != want {
			t.Fatalf("worktree ExcludeFile() = %q, want %q", got, want)
		}

		// Replace common info dir with a symlink and verify worktree rejects it.
		outside := t.TempDir()
		infoDir := filepath.Join(realMain, ".git", "info")
		if err := os.RemoveAll(infoDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, infoDir); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if _, err := ExcludeFile(wtDir); err == nil {
			t.Fatal("expected worktree with symlinked common info dir to be rejected")
		}
	})

	t.Run("WriteExcludeFile creates missing info directory safely", func(t *testing.T) {
		repo := t.TempDir()
		runTestGit(t, repo, "init")
		infoDir := filepath.Join(repo, ".git", "info")
		if err := os.RemoveAll(infoDir); err != nil {
			t.Fatal(err)
		}
		excludePath, err := ExcludeFile(repo)
		if err != nil {
			t.Fatalf("ExcludeFile() with missing info dir failed: %v", err)
		}
		if err := WriteExcludeFile(excludePath, []byte("CLAUDE.md\n")); err != nil {
			t.Fatalf("WriteExcludeFile() failed: %v", err)
		}
		data, err := ReadExcludeFile(excludePath)
		if err != nil {
			t.Fatalf("ReadExcludeFile() failed: %v", err)
		}
		if string(data) != "CLAUDE.md\n" {
			t.Fatalf("ReadExcludeFile() = %q, want %q", string(data), "CLAUDE.md\n")
		}
	})
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runTestGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmdArgs := args
	if dir != "" {
		cmdArgs = append([]string{"-C", dir}, args...)
	}
	if out, err := exec.Command("git", cmdArgs...).CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}
