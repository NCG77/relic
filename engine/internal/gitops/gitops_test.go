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
	if _, err := ExcludeFile(nonGit); err == nil {
		t.Fatal("expected ExcludeFile on non-git dir to fail")
	}

	remoteDir := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", remoteDir).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v\n%s", err, string(out))
	}

	seedDir := filepath.Join(t.TempDir(), "seed")
	runTestGit(t, "", "clone", remoteDir, seedDir)
	runTestGit(t, seedDir, "config", "user.email", "test@example.com")
	runTestGit(t, seedDir, "config", "user.name", "Test User")
	writeFile(t, filepath.Join(seedDir, "a.txt"), "hello\n")
	runTestGit(t, seedDir, "add", "a.txt")
	runTestGit(t, seedDir, "commit", "-m", "init")
	runTestGit(t, seedDir, "push", "-u", "origin", "HEAD")

	repo := filepath.Join(t.TempDir(), "detached-clone")
	if _, _, err := CloneOrPull(remoteDir, repo, "", false); err != nil {
		t.Fatalf("CloneOrPull() error: %v", err)
	}
	runTestGit(t, repo, "config", "user.email", "test@example.com")
	runTestGit(t, repo, "config", "user.name", "Test User")
	runTestGit(t, repo, "checkout", "--detach", "HEAD")
	if got := CurrentBranch(repo); got != "" {
		t.Fatalf("expected empty CurrentBranch on detached HEAD, got %q", got)
	}

	pinnedSHA := HeadCommit(repo)
	writeFile(t, filepath.Join(seedDir, "a.txt"), "hello\nworld\n")
	runTestGit(t, seedDir, "add", "a.txt")
	runTestGit(t, seedDir, "commit", "-m", "remote update")
	runTestGit(t, seedDir, "push")

	dryRes, err := PullWithSummary(repo, true)
	if err != nil {
		t.Fatalf("PullWithSummary(dryRun) on detached HEAD error: %v", err)
	}
	if dryRes.Updated || !strings.Contains(dryRes.Commits, "remote update") || !strings.Contains(dryRes.DiffStat, "a.txt") {
		t.Fatalf("unexpected dry-run result on detached HEAD: %+v", dryRes)
	}
	if got := HeadCommit(repo); got != pinnedSHA {
		t.Fatalf("dry-run modified detached HEAD: got %s, want %s", got, pinnedSHA)
	}

	pullRes, err := PullWithSummary(repo, false)
	if err != nil {
		t.Fatalf("PullWithSummary(apply) on detached HEAD error: %v", err)
	}
	if !pullRes.Updated || !strings.Contains(pullRes.Commits, "remote update") {
		t.Fatalf("unexpected apply result on detached HEAD: %+v", pullRes)
	}
	afterPullSHA := HeadCommit(repo)
	if afterPullSHA == pinnedSHA {
		t.Fatal("expected detached HEAD to advance after PullWithSummary(apply)")
	}
	if got := CurrentBranch(repo); got != "" {
		t.Fatalf("expected HEAD to remain detached after PullWithSummary, got branch %q", got)
	}

	// CommitFiles works on detached HEAD and is a no-op when clean.
	writeFile(t, filepath.Join(repo, "a.txt"), "hello\nworld\ndetached local\n")
	committed, err := CommitFiles(repo, []string{"a.txt"}, "detached local commit")
	if err != nil || !committed {
		t.Fatalf("CommitFiles() on detached HEAD failed: committed=%v err=%v", committed, err)
	}
	if got := HeadCommit(repo); got == afterPullSHA {
		t.Fatal("expected detached HEAD to advance after CommitFiles")
	}
	if committedAgain, err := CommitFiles(repo, []string{"a.txt"}, "detached no-op"); err != nil || committedAgain {
		t.Fatalf("expected clean CommitFiles on detached HEAD to return false,nil; got %v,%v", committedAgain, err)
	}

	// Diverged detached HEAD pull must fail cleanly.
	writeFile(t, filepath.Join(seedDir, "a.txt"), "hello\nworld\nremote diverge\n")
	runTestGit(t, seedDir, "add", "a.txt")
	runTestGit(t, seedDir, "commit", "-m", "remote diverge")
	runTestGit(t, seedDir, "push")
	if _, err := PullWithSummary(repo, false); err == nil {
		t.Fatal("expected diverged PullWithSummary on detached HEAD to fail")
	}
}

func TestGitOps_SwitchBranch(t *testing.T) {
	repo := t.TempDir()
	runTestGit(t, repo, "init")
	runTestGit(t, repo, "config", "user.email", "test@example.com")
	runTestGit(t, repo, "config", "user.name", "Test User")

	writeFile(t, filepath.Join(repo, "file.txt"), "base content\n")
	runTestGit(t, repo, "add", "file.txt")
	runTestGit(t, repo, "commit", "-m", "initial")

	defaultBranch := CurrentBranch(repo)
	if defaultBranch == "" {
		t.Fatal("expected non-empty default branch")
	}

	runTestGit(t, repo, "checkout", "-b", "feature")
	writeFile(t, filepath.Join(repo, "file.txt"), "feature content\n")
	runTestGit(t, repo, "add", "file.txt")
	runTestGit(t, repo, "commit", "-m", "feature commit")
	runTestGit(t, repo, "checkout", defaultBranch)

	// Empty and whitespace-only branch names are no-ops.
	if err := SwitchBranch(repo, ""); err != nil {
		t.Fatalf("SwitchBranch empty string error: %v", err)
	}
	if err := SwitchBranch(repo, "   "); err != nil {
		t.Fatalf("SwitchBranch whitespace error: %v", err)
	}
	if got := CurrentBranch(repo); got != defaultBranch {
		t.Fatalf("expected branch to remain %q after empty switch, got %q", defaultBranch, got)
	}

	// Option injection is rejected.
	for _, bad := range []string{"-evil", "--detach"} {
		if err := SwitchBranch(repo, bad); err == nil || !strings.Contains(err.Error(), "invalid branch name") {
			t.Fatalf("SwitchBranch(%q): expected invalid branch name error, got %v", bad, err)
		}
	}

	// Normal branch switch succeeds.
	if err := SwitchBranch(repo, "feature"); err != nil {
		t.Fatalf("SwitchBranch(feature) error: %v", err)
	}
	if got := CurrentBranch(repo); got != "feature" {
		t.Fatalf("CurrentBranch() = %q, want feature", got)
	}

	// Missing branch returns an error without changing branch.
	if err := SwitchBranch(repo, "does-not-exist"); err == nil {
		t.Fatal("expected error when switching to missing branch")
	}
	if got := CurrentBranch(repo); got != "feature" {
		t.Fatalf("expected branch to remain feature after missing-branch error, got %q", got)
	}

	// Dirty working tree conflict prevents switching branches.
	writeFile(t, filepath.Join(repo, "file.txt"), "dirty local edit\n")
	if err := SwitchBranch(repo, defaultBranch); err == nil {
		t.Fatal("expected error when switching branches with dirty conflicting file")
	}
	if got := CurrentBranch(repo); got != "feature" {
		t.Fatalf("expected branch to remain feature after dirty conflict, got %q", got)
	}
}

func TestGitOps_WorktreeAndSubmodule(t *testing.T) {
	t.Run("linked_worktree", func(t *testing.T) {
		remoteDir := filepath.Join(t.TempDir(), "remote.git")
		if out, err := exec.Command("git", "init", "--bare", remoteDir).CombinedOutput(); err != nil {
			t.Fatalf("git init --bare failed: %v\n%s", err, string(out))
		}

		seedDir := filepath.Join(t.TempDir(), "seed")
		runTestGit(t, "", "clone", remoteDir, seedDir)
		runTestGit(t, seedDir, "config", "user.email", "test@example.com")
		runTestGit(t, seedDir, "config", "user.name", "Test User")
		writeFile(t, filepath.Join(seedDir, "README.md"), "# Main\n")
		runTestGit(t, seedDir, "add", "README.md")
		runTestGit(t, seedDir, "commit", "-m", "initial")
		runTestGit(t, seedDir, "push", "-u", "origin", "HEAD")

		runTestGit(t, seedDir, "checkout", "-b", "wt-branch")
		writeFile(t, filepath.Join(seedDir, "README.md"), "# Worktree Branch\n")
		runTestGit(t, seedDir, "add", "README.md")
		runTestGit(t, seedDir, "commit", "-m", "worktree branch init")
		runTestGit(t, seedDir, "push", "-u", "origin", "wt-branch")

		mainClone := filepath.Join(t.TempDir(), "main-clone")
		runTestGit(t, "", "clone", remoteDir, mainClone)
		worktreeDir := filepath.Join(t.TempDir(), "linked-wt")
		runTestGit(t, mainClone, "worktree", "add", worktreeDir, "wt-branch")

		// Linked worktrees store .git as a regular gitdir pointer file.
		dotGitInfo, err := os.Stat(filepath.Join(worktreeDir, ".git"))
		if err != nil {
			t.Fatalf("stat worktree .git: %v", err)
		}
		if dotGitInfo.IsDir() || !dotGitInfo.Mode().IsRegular() {
			t.Fatalf("expected worktree .git to be a regular file, got mode %v", dotGitInfo.Mode())
		}

		nestedSubdir := filepath.Join(worktreeDir, "pkg", "sub")
		if err := os.MkdirAll(nestedSubdir, 0o755); err != nil {
			t.Fatal(err)
		}

		if !IsGitRepo(worktreeDir) {
			t.Fatal("expected IsGitRepo=true for linked worktree")
		}
		if !IsGitRepo(nestedSubdir) {
			t.Fatal("expected IsGitRepo=true for nested subdir inside linked worktree")
		}

		root, err := RepoRoot(worktreeDir)
		if err != nil {
			t.Fatalf("RepoRoot(worktreeDir) error: %v", err)
		}
		if evalPath(t, root) != evalPath(t, worktreeDir) {
			t.Fatalf("RepoRoot(worktreeDir) = %q, want %q", root, worktreeDir)
		}
		subRoot, err := RepoRoot(nestedSubdir)
		if err != nil {
			t.Fatalf("RepoRoot(nestedSubdir) error: %v", err)
		}
		if evalPath(t, subRoot) != evalPath(t, worktreeDir) {
			t.Fatalf("RepoRoot(nestedSubdir) = %q, want %q", subRoot, worktreeDir)
		}

		excludePath, err := ExcludeFile(worktreeDir)
		if err != nil {
			t.Fatalf("ExcludeFile(worktreeDir) error: %v", err)
		}
		if !filepath.IsAbs(excludePath) {
			t.Fatalf("expected absolute ExcludeFile path for linked worktree, got %q", excludePath)
		}
		wantExclude := filepath.Join(mainClone, ".git", "info", "exclude")
		if evalPath(t, excludePath) != evalPath(t, wantExclude) {
			t.Fatalf("ExcludeFile(worktreeDir) = %q, want %q", excludePath, wantExclude)
		}
		subExclude, err := ExcludeFile(nestedSubdir)
		if err != nil {
			t.Fatalf("ExcludeFile(nestedSubdir) error: %v", err)
		}
		if evalPath(t, subExclude) != evalPath(t, wantExclude) {
			t.Fatalf("ExcludeFile(nestedSubdir) = %q, want %q", subExclude, wantExclude)
		}

		// Push an upstream commit to wt-branch.
		pinnedSHA := HeadCommit(worktreeDir)
		writeFile(t, filepath.Join(seedDir, "README.md"), "# Worktree Branch\n\n- Remote update.\n")
		runTestGit(t, seedDir, "add", "README.md")
		runTestGit(t, seedDir, "commit", "-m", "remote wt update")
		runTestGit(t, seedDir, "push")

		// forcePull=false recognizes the linked worktree and stays pinned.
		cloned, pulled, err := CloneOrPull(remoteDir, worktreeDir, "", false)
		if err != nil || cloned || pulled {
			t.Fatalf("CloneOrPull(forcePull=false) on linked worktree: got cloned=%v pulled=%v err=%v", cloned, pulled, err)
		}
		if got := HeadCommit(worktreeDir); got != pinnedSHA {
			t.Fatalf("linked worktree auto-pulled unexpectedly: got %s, want %s", got, pinnedSHA)
		}

		// forcePull=true pulls updates into the linked worktree.
		cloned, pulled, err = CloneOrPull(remoteDir, worktreeDir, "", true)
		if err != nil || cloned || !pulled {
			t.Fatalf("CloneOrPull(forcePull=true) on linked worktree: got cloned=%v pulled=%v err=%v", cloned, pulled, err)
		}
		if got := HeadCommit(worktreeDir); got == pinnedSHA {
			t.Fatal("expected linked worktree HEAD to advance after forcePull=true")
		}

		// Already up-to-date pull returns cloned=false, pulled=false, err=nil.
		cloned, pulled, err = CloneOrPull(remoteDir, worktreeDir, "", true)
		if err != nil || cloned || pulled {
			t.Fatalf("CloneOrPull(forcePull=true, up-to-date) on linked worktree: got cloned=%v pulled=%v err=%v", cloned, pulled, err)
		}

		// Non-Git regular .git file must not trigger a false positive in CloneOrPull.
		fakeRepo := filepath.Join(t.TempDir(), "fake-repo")
		if err := os.MkdirAll(fakeRepo, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(fakeRepo, ".git"), "not a valid gitdir pointer\n")
		if _, _, err := CloneOrPull(remoteDir, fakeRepo, "", false); err == nil {
			t.Fatal("expected CloneOrPull to fail on directory with invalid .git file")
		}

		// Worktree-scoped unsafe git config must be rejected by validateRepoLocalConfig.
		runTestGit(t, mainClone, "config", "extensions.worktreeConfig", "true")
		marker := filepath.Join(t.TempDir(), "wt-pwn.marker")
		payload := "sh -c 'printf EXECUTED > \"" + filepath.ToSlash(marker) + "\"'"
		runTestGit(t, worktreeDir, "config", "--worktree", "core.sshCommand", payload)

		if err := validateRepoLocalConfig(worktreeDir); err == nil || !strings.Contains(err.Error(), "unsafe repo-local git config key") {
			t.Fatalf("validateRepoLocalConfig(worktreeDir): expected unsafe config error, got %v", err)
		}
		if _, err := RepoRoot(worktreeDir); err == nil || !strings.Contains(err.Error(), "unsafe repo-local git config key") {
			t.Fatalf("RepoRoot(worktreeDir): expected unsafe config error, got %v", err)
		}
		if _, statErr := os.Stat(marker); statErr == nil {
			t.Fatalf("worktree-scoped unsafe config executed: marker %s exists", marker)
		}
		// Main clone without the worktree-scoped override remains unaffected.
		if _, err := RepoRoot(mainClone); err != nil {
			t.Fatalf("RepoRoot(mainClone) unexpectedly failed: %v", err)
		}
	})

	t.Run("submodule", func(t *testing.T) {
		subRemote := filepath.Join(t.TempDir(), "sub-remote.git")
		if out, err := exec.Command("git", "init", "--bare", subRemote).CombinedOutput(); err != nil {
			t.Fatalf("git init --bare failed: %v\n%s", err, string(out))
		}

		subSeed := filepath.Join(t.TempDir(), "sub-seed")
		runTestGit(t, "", "clone", subRemote, subSeed)
		runTestGit(t, subSeed, "config", "user.email", "test@example.com")
		runTestGit(t, subSeed, "config", "user.name", "Test User")
		writeFile(t, filepath.Join(subSeed, "SUB.md"), "# Submodule v1\n")
		runTestGit(t, subSeed, "add", "SUB.md")
		runTestGit(t, subSeed, "commit", "-m", "sub initial")
		runTestGit(t, subSeed, "push", "-u", "origin", "HEAD")

		parentDir := filepath.Join(t.TempDir(), "parent")
		if err := os.MkdirAll(parentDir, 0o755); err != nil {
			t.Fatal(err)
		}
		runTestGit(t, parentDir, "init")
		runTestGit(t, parentDir, "config", "user.email", "test@example.com")
		runTestGit(t, parentDir, "config", "user.name", "Test User")
		writeFile(t, filepath.Join(parentDir, "PARENT.md"), "# Parent\n")
		runTestGit(t, parentDir, "add", "PARENT.md")
		runTestGit(t, parentDir, "commit", "-m", "parent initial")
		runTestGit(t, parentDir, "-c", "protocol.file.allow=always", "submodule", "add", subRemote, "libs/sub")

		subDir := filepath.Join(parentDir, "libs", "sub")
		dotGitInfo, err := os.Stat(filepath.Join(subDir, ".git"))
		if err != nil {
			t.Fatalf("stat submodule .git: %v", err)
		}
		if dotGitInfo.IsDir() || !dotGitInfo.Mode().IsRegular() {
			t.Fatalf("expected submodule .git to be a regular file, got mode %v", dotGitInfo.Mode())
		}

		if !IsGitRepo(subDir) {
			t.Fatal("expected IsGitRepo=true for submodule")
		}
		root, err := RepoRoot(subDir)
		if err != nil {
			t.Fatalf("RepoRoot(subDir) error: %v", err)
		}
		if evalPath(t, root) != evalPath(t, subDir) {
			t.Fatalf("RepoRoot(subDir) = %q, want %q", root, subDir)
		}
		excludePath, err := ExcludeFile(subDir)
		if err != nil {
			t.Fatalf("ExcludeFile(subDir) error: %v", err)
		}
		wantSubExclude := filepath.Join(parentDir, ".git", "modules", "libs", "sub", "info", "exclude")
		if evalPath(t, excludePath) != evalPath(t, wantSubExclude) {
			t.Fatalf("ExcludeFile(subDir) = %q, want %q", excludePath, wantSubExclude)
		}

		// Push an upstream commit to the submodule remote.
		pinnedSHA := HeadCommit(subDir)
		writeFile(t, filepath.Join(subSeed, "SUB.md"), "# Submodule v2\n")
		runTestGit(t, subSeed, "add", "SUB.md")
		runTestGit(t, subSeed, "commit", "-m", "sub update")
		runTestGit(t, subSeed, "push")

		// forcePull=false recognizes the submodule and stays pinned.
		cloned, pulled, err := CloneOrPull(subRemote, subDir, "", false)
		if err != nil || cloned || pulled {
			t.Fatalf("CloneOrPull(forcePull=false) on submodule: got cloned=%v pulled=%v err=%v", cloned, pulled, err)
		}
		if got := HeadCommit(subDir); got != pinnedSHA {
			t.Fatalf("submodule auto-pulled unexpectedly: got %s, want %s", got, pinnedSHA)
		}

		// forcePull=true pulls updates into the submodule.
		cloned, pulled, err = CloneOrPull(subRemote, subDir, "", true)
		if err != nil || cloned || !pulled {
			t.Fatalf("CloneOrPull(forcePull=true) on submodule: got cloned=%v pulled=%v err=%v", cloned, pulled, err)
		}
		if got := HeadCommit(subDir); got == pinnedSHA {
			t.Fatal("expected submodule HEAD to advance after forcePull=true")
		}
	})
}

func TestGitOps_BlocksFSMonitorAndExternalDiff(t *testing.T) {
	remoteDir := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", remoteDir).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v\n%s", err, string(out))
	}

	seedDir := filepath.Join(t.TempDir(), "seed")
	runTestGit(t, "", "clone", remoteDir, seedDir)
	runTestGit(t, seedDir, "config", "user.email", "test@example.com")
	runTestGit(t, seedDir, "config", "user.name", "Test User")
	writeFile(t, filepath.Join(seedDir, "STYLE.md"), "# Style\n")
	runTestGit(t, seedDir, "add", "STYLE.md")
	runTestGit(t, seedDir, "commit", "-m", "initial")
	runTestGit(t, seedDir, "push", "-u", "origin", "HEAD")

	cloneDir := filepath.Join(t.TempDir(), "clone")
	if _, _, err := CloneOrPull(remoteDir, cloneDir, "", false); err != nil {
		t.Fatalf("CloneOrPull() error: %v", err)
	}
	runTestGit(t, cloneDir, "config", "user.email", "test@example.com")
	runTestGit(t, cloneDir, "config", "user.name", "Test User")

	markerDir := t.TempDir()
	fsmonMarker := filepath.Join(markerDir, "fsmonitor.marker")
	diffMarker := filepath.Join(markerDir, "diff_external.marker")
	askPassMarker := filepath.Join(markerDir, "askpass.marker")
	editorMarker := filepath.Join(markerDir, "editor.marker")
	pagerMarker := filepath.Join(markerDir, "pager.marker")

	markerCmd := func(marker string) string {
		return "sh -c 'printf EXECUTED > \"" + filepath.ToSlash(marker) + "\"'"
	}

	runTestGit(t, cloneDir, "config", "core.fsmonitor", markerCmd(fsmonMarker))
	runTestGit(t, cloneDir, "config", "diff.external", markerCmd(diffMarker))
	runTestGit(t, cloneDir, "config", "core.askPass", markerCmd(askPassMarker))
	runTestGit(t, cloneDir, "config", "core.editor", markerCmd(editorMarker))
	runTestGit(t, cloneDir, "config", "core.pager", markerCmd(pagerMarker))

	// CommitFiles stages, runs diff --cached --quiet --no-ext-diff, and commits.
	writeFile(t, filepath.Join(cloneDir, "STYLE.md"), "# Style\n\n- Explicit error returns.\n")
	committed, err := CommitFiles(cloneDir, []string{"STYLE.md"}, "style: explicit errors")
	if err != nil || !committed {
		t.Fatalf("CommitFiles() failed: committed=%v err=%v", committed, err)
	}
	// Reset back without triggering fsmonitor from the test helper so PullWithSummary can fast-forward cleanly.
	runTestGit(t, cloneDir, "-c", "core.fsmonitor=false", "reset", "--hard", "HEAD~1")

	// Push an upstream change and pull with summary (both dry-run and apply).
	writeFile(t, filepath.Join(seedDir, "STYLE.md"), "# Style\n\n- Remote rule.\n")
	runTestGit(t, seedDir, "add", "STYLE.md")
	runTestGit(t, seedDir, "commit", "-m", "remote update")
	runTestGit(t, seedDir, "push")

	dryRes, err := PullWithSummary(cloneDir, true)
	if err != nil {
		t.Fatalf("PullWithSummary(dryRun) error: %v", err)
	}
	if dryRes.Updated || !strings.Contains(dryRes.DiffStat, "STYLE.md") {
		t.Fatalf("unexpected dry-run result: %+v", dryRes)
	}

	pullRes, err := PullWithSummary(cloneDir, false)
	if err != nil {
		t.Fatalf("PullWithSummary(apply) error: %v", err)
	}
	if !pullRes.Updated || !strings.Contains(pullRes.DiffStat, "STYLE.md") {
		t.Fatalf("unexpected apply result: %+v", pullRes)
	}

	for _, marker := range []string{fsmonMarker, diffMarker, askPassMarker, editorMarker, pagerMarker} {
		if _, statErr := os.Stat(marker); statErr == nil {
			t.Errorf("repo-local config command unexpectedly executed: marker %s exists", marker)
		}
	}
}

func TestGitOps_RejectsUnsafeRepoLocalConfig(t *testing.T) {
	unsafeKeys := []string{
		"core.sshCommand",
		"credential.helper",
		"credential.https://github.com.helper",
		"filter.evil.clean",
		"filter.evil.smudge",
		"filter.evil.process",
		"diff.evil.textconv",
		"remote.origin.uploadpack",
		"gpg.program",
		"merge.evil.driver",
	}

	for _, key := range unsafeKeys {
		t.Run(key, func(t *testing.T) {
			repo := t.TempDir()
			runTestGit(t, repo, "init")
			runTestGit(t, repo, "config", "user.email", "test@example.com")
			runTestGit(t, repo, "config", "user.name", "Test User")
			writeFile(t, filepath.Join(repo, "STYLE.md"), "# Style\n")
			runTestGit(t, repo, "add", "STYLE.md")
			runTestGit(t, repo, "commit", "-m", "init")

			marker := filepath.Join(t.TempDir(), "pwn.marker")
			payload := "sh -c 'printf EXECUTED > \"" + filepath.ToSlash(marker) + "\"'"
			runTestGit(t, repo, "config", key, payload)

			if _, err := RepoRoot(repo); err == nil || !strings.Contains(err.Error(), "unsafe repo-local git config key") {
				t.Fatalf("RepoRoot() with %s: expected unsafe config error, got %v", key, err)
			}
			writeFile(t, filepath.Join(repo, "STYLE.md"), "# Style\n\n- Updated.\n")
			if committed, err := CommitFiles(repo, []string{"STYLE.md"}, "update"); err == nil || committed || !strings.Contains(err.Error(), "unsafe repo-local git config key") {
				t.Fatalf("CommitFiles() with %s: expected unsafe config error, got committed=%v err=%v", key, committed, err)
			}
			if _, statErr := os.Stat(marker); statErr == nil {
				t.Fatalf("unsafe config %s executed: marker %s exists", key, marker)
			}
		})
	}

	// Global config entries (e.g., user's ~/.gitconfig credential.helper or core.sshCommand)
	// must NOT be rejected by repo-local config validation.
	t.Run("preserves_global_config", func(t *testing.T) {
		globalCfg := filepath.Join(t.TempDir(), "global.gitconfig")
		writeFile(t, globalCfg, "[credential]\n\thelper = store\n[core]\n\tsshCommand = ssh\n")
		t.Setenv("GIT_CONFIG_GLOBAL", globalCfg)

		repo := t.TempDir()
		runTestGit(t, repo, "init")
		runTestGit(t, repo, "config", "user.email", "test@example.com")
		runTestGit(t, repo, "config", "user.name", "Test User")
		// Empty repo-local reset value should also be allowed.
		runTestGit(t, repo, "config", "credential.helper", "")

		if _, err := RepoRoot(repo); err != nil {
			t.Fatalf("RepoRoot() unexpectedly rejected global config: %v", err)
		}
	})
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func evalPath(t *testing.T, p string) string {
	t.Helper()
	clean := filepath.Clean(filepath.FromSlash(p))
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved)
	}
	return clean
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
