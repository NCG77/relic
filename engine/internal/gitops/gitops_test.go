package gitops

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

func TestInspectRepo_AllCases(t *testing.T) {
	t.Run("normal committed repo and subdir", func(t *testing.T) {
		repo := t.TempDir()
		runTestGit(t, repo, "init", "-b", "main")
		runTestGit(t, repo, "config", "user.email", "test@example.com")
		runTestGit(t, repo, "config", "user.name", "Test User")
		writeFile(t, filepath.Join(repo, "a.txt"), "hello\n")
		runTestGit(t, repo, "add", "a.txt")
		runTestGit(t, repo, "commit", "-m", "init")

		wantRoot, err := RepoRoot(repo)
		if err != nil {
			t.Fatalf("RepoRoot() error: %v", err)
		}
		wantExclude, err := ExcludeFile(repo)
		if err != nil {
			t.Fatalf("ExcludeFile() error: %v", err)
		}

		info := InspectRepo(repo)
		if !info.InWorkTree {
			t.Fatal("expected InWorkTree=true")
		}
		if info.Root != wantRoot {
			t.Fatalf("Root = %q, want %q", info.Root, wantRoot)
		}
		if info.ExcludeFile != wantExclude {
			t.Fatalf("ExcludeFile = %q, want %q", info.ExcludeFile, wantExclude)
		}
		if info.Branch != "main" {
			t.Fatalf("Branch = %q, want main", info.Branch)
		}

		sub := filepath.Join(repo, "nested", "dir")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		wantSubExclude, err := ExcludeFile(sub)
		if err != nil {
			t.Fatalf("ExcludeFile(sub) error: %v", err)
		}
		subInfo := InspectRepo(sub)
		if !subInfo.InWorkTree || subInfo.Root != wantRoot || subInfo.ExcludeFile != wantSubExclude || subInfo.Branch != "main" {
			t.Fatalf("InspectRepo(sub) = %+v, want root=%q exclude=%q branch=main", subInfo, wantRoot, wantSubExclude)
		}
	})

	t.Run("detached HEAD", func(t *testing.T) {
		repo := t.TempDir()
		runTestGit(t, repo, "init", "-b", "main")
		runTestGit(t, repo, "config", "user.email", "test@example.com")
		runTestGit(t, repo, "config", "user.name", "Test User")
		writeFile(t, filepath.Join(repo, "a.txt"), "hello\n")
		runTestGit(t, repo, "add", "a.txt")
		runTestGit(t, repo, "commit", "-m", "init")
		runTestGit(t, repo, "checkout", "--detach", "HEAD")

		info := InspectRepo(repo)
		if !info.InWorkTree || info.Root == "" || info.ExcludeFile == "" {
			t.Fatalf("expected worktree metadata on detached HEAD, got %+v", info)
		}
		if info.Branch != "" {
			t.Fatalf("expected empty Branch on detached HEAD, got %q", info.Branch)
		}
	})

	t.Run("unborn repo after git init", func(t *testing.T) {
		repo := t.TempDir()
		runTestGit(t, repo, "init")

		wantRoot, err := RepoRoot(repo)
		if err != nil {
			t.Fatalf("RepoRoot() error: %v", err)
		}
		wantExclude, err := ExcludeFile(repo)
		if err != nil {
			t.Fatalf("ExcludeFile() error: %v", err)
		}

		info := InspectRepo(repo)
		if !info.InWorkTree {
			t.Fatalf("expected InWorkTree=true for unborn repo, got %+v", info)
		}
		if info.Root != wantRoot {
			t.Fatalf("Root = %q, want %q", info.Root, wantRoot)
		}
		if info.ExcludeFile != wantExclude {
			t.Fatalf("ExcludeFile = %q, want %q", info.ExcludeFile, wantExclude)
		}
		if info.Branch != "" {
			t.Fatalf("expected empty Branch for unborn repo, got %q", info.Branch)
		}
	})

	t.Run("git worktree", func(t *testing.T) {
		base := t.TempDir()
		mainRepo := filepath.Join(base, "main")
		wtRepo := filepath.Join(base, "wt")
		if err := os.MkdirAll(mainRepo, 0o755); err != nil {
			t.Fatal(err)
		}
		runTestGit(t, mainRepo, "init", "-b", "main")
		runTestGit(t, mainRepo, "config", "user.email", "test@example.com")
		runTestGit(t, mainRepo, "config", "user.name", "Test User")
		writeFile(t, filepath.Join(mainRepo, "a.txt"), "hello\n")
		runTestGit(t, mainRepo, "add", "a.txt")
		runTestGit(t, mainRepo, "commit", "-m", "init")
		runTestGit(t, mainRepo, "worktree", "add", "-b", "feature-wt", wtRepo)

		wantRoot, err := RepoRoot(wtRepo)
		if err != nil {
			t.Fatalf("RepoRoot(wt) error: %v", err)
		}
		wantExclude, err := ExcludeFile(wtRepo)
		if err != nil {
			t.Fatalf("ExcludeFile(wt) error: %v", err)
		}

		info := InspectRepo(wtRepo)
		if !info.InWorkTree {
			t.Fatalf("expected InWorkTree=true for worktree, got %+v", info)
		}
		if info.Root != wantRoot {
			t.Fatalf("Root = %q, want %q", info.Root, wantRoot)
		}
		if info.ExcludeFile != wantExclude {
			t.Fatalf("ExcludeFile = %q, want %q", info.ExcludeFile, wantExclude)
		}
		if info.Branch != "feature-wt" {
			t.Fatalf("Branch = %q, want feature-wt", info.Branch)
		}
	})

	t.Run("bare repo", func(t *testing.T) {
		bare := filepath.Join(t.TempDir(), "bare.git")
		runTestGit(t, "", "init", "--bare", bare)
		info := InspectRepo(bare)
		if info.InWorkTree || info.Root != "" || info.ExcludeFile != "" || info.Branch != "" {
			t.Fatalf("expected zero RepoInfo for bare repo, got %+v", info)
		}
	})

	t.Run("non-git directory", func(t *testing.T) {
		nonGit := t.TempDir()
		info := InspectRepo(nonGit)
		if info.InWorkTree || info.Root != "" || info.ExcludeFile != "" || info.Branch != "" {
			t.Fatalf("expected zero RepoInfo for non-git dir, got %+v", info)
		}
	})
}

func TestCloneOrPull_ForcePullSkipsSummaryWhilePullWithSummaryKeepsIt(t *testing.T) {
	remoteDir := filepath.Join(t.TempDir(), "remote.git")
	runTestGit(t, "", "init", "--bare", remoteDir)

	seedDir := filepath.Join(t.TempDir(), "seed")
	runTestGit(t, "", "clone", remoteDir, seedDir)
	runTestGit(t, seedDir, "config", "user.email", "test@example.com")
	runTestGit(t, seedDir, "config", "user.name", "Test User")
	writeFile(t, filepath.Join(seedDir, "STYLE.md"), "# Style\n")
	runTestGit(t, seedDir, "add", "STYLE.md")
	runTestGit(t, seedDir, "commit", "-m", "initial")
	runTestGit(t, seedDir, "push", "-u", "origin", "HEAD")

	cloneDir := filepath.Join(t.TempDir(), "clone")
	cloned, pulled, err := CloneOrPull(remoteDir, cloneDir, "", false)
	if err != nil || !cloned || pulled {
		t.Fatalf("initial CloneOrPull() = (%v, %v, %v)", cloned, pulled, err)
	}
	beforeSHA := HeadCommit(cloneDir)

	// Push an incoming commit to origin.
	writeFile(t, filepath.Join(seedDir, "STYLE.md"), "# Style\n\n- Incoming rule 1.\n")
	runTestGit(t, seedDir, "add", "STYLE.md")
	runTestGit(t, seedDir, "commit", "-m", "incoming 1")
	runTestGit(t, seedDir, "push")

	var logPath string
	if runtime.GOOS != "windows" {
		logPath = installGitWrapper(t)
	}

	cloned2, pulled2, err := CloneOrPull(remoteDir, cloneDir, "", true)
	if err != nil || cloned2 || !pulled2 {
		t.Fatalf("CloneOrPull(forcePull=true) = (%v, %v, %v), want (false, true, nil)", cloned2, pulled2, err)
	}

	if logPath != "" {
		lines := readGitWrapperLog(t, logPath)
		if len(lines) > 4 {
			t.Fatalf("CloneOrPull(forcePull=true) spawned %d git processes (want <= 4):\n%s", len(lines), strings.Join(lines, "\n"))
		}
		for _, line := range lines {
			if strings.Contains(line, " log ") || strings.Contains(line, " diff ") {
				t.Fatalf("CloneOrPull(forcePull=true) unexpectedly invoked log/diff: %q", line)
			}
		}
	}

	if afterSHA := HeadCommit(cloneDir); afterSHA == beforeSHA {
		t.Fatal("expected HEAD to advance on CloneOrPull(forcePull=true)")
	}

	// Push a second commit and verify PullWithSummary still populates Commits and DiffStat.
	writeFile(t, filepath.Join(seedDir, "STYLE.md"), "# Style\n\n- Incoming rule 1.\n- Incoming rule 2.\n")
	runTestGit(t, seedDir, "add", "STYLE.md")
	runTestGit(t, seedDir, "commit", "-m", "incoming 2")
	runTestGit(t, seedDir, "push")

	res, err := PullWithSummary(cloneDir, false)
	if err != nil {
		t.Fatalf("PullWithSummary() error: %v", err)
	}
	if !res.Updated || !strings.Contains(res.Commits, "incoming 2") || !strings.Contains(res.DiffStat, "STYLE.md") {
		t.Fatalf("PullWithSummary() missing expected summary: %+v", res)
	}
}

func TestCommitFilesResult_InRepoReporting(t *testing.T) {
	nonGit := t.TempDir()
	res, err := CommitFilesResult(nonGit, []string{"STYLE.md"}, "msg")
	if err != nil || res.Committed || res.InRepo {
		t.Fatalf("non-git CommitFilesResult() = (%+v, %v), want ({false false}, nil)", res, err)
	}

	repo := t.TempDir()
	runTestGit(t, repo, "init")
	runTestGit(t, repo, "config", "user.email", "test@example.com")
	runTestGit(t, repo, "config", "user.name", "Test User")
	writeFile(t, filepath.Join(repo, "STYLE.md"), "# Style\n")

	res, err = CommitFilesResult(repo, []string{"STYLE.md"}, "init style")
	if err != nil || !res.Committed || !res.InRepo {
		t.Fatalf("first CommitFilesResult() = (%+v, %v), want ({true true}, nil)", res, err)
	}

	res, err = CommitFilesResult(repo, []string{"STYLE.md"}, "noop")
	if err != nil || res.Committed || !res.InRepo {
		t.Fatalf("noop CommitFilesResult() = (%+v, %v), want ({false true}, nil)", res, err)
	}
}

func installGitWrapper(t *testing.T) string {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("LookPath(git): %v", err)
	}
	wrapperDir := t.TempDir()
	logPath := filepath.Join(wrapperDir, "git.log")
	wrapperPath := filepath.Join(wrapperDir, "git")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + logPath + "'\nexec '" + realGit + "' \"$@\"\n"
	if err := os.WriteFile(wrapperPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", wrapperDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logPath
}

func readGitWrapperLog(t *testing.T, logPath string) []string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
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
