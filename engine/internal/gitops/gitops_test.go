package gitops

import (
	"errors"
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
		"gpg.ssh.defaultKeyCommand",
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
			if key == "gpg.ssh.defaultKeyCommand" {
				runTestGit(t, repo, "config", "commit.gpgsign", "true")
				runTestGit(t, repo, "config", "gpg.format", "ssh")
			}
			runTestGit(t, repo, "config", key, payload)

			// Read-only pure-Go inspection must succeed without executing local config commands.
			if !IsGitRepo(repo) {
				t.Fatalf("IsGitRepo() with %s: expected true", key)
			}
			if _, err := RepoRoot(repo); err != nil {
				t.Fatalf("RepoRoot() with %s: expected pure-Go success, got %v", key, err)
			}
			if br := CurrentBranch(repo); br == "" {
				t.Fatalf("CurrentBranch() with %s: expected non-empty branch", key)
			}
			if sha := HeadCommit(repo); sha == "" {
				t.Fatalf("HeadCommit() with %s: expected non-empty head commit", key)
			}
			if _, err := ExcludeFile(repo); err != nil {
				t.Fatalf("ExcludeFile() with %s: expected pure-Go success, got %v", key, err)
			}

			// Policy check and executing Git subprocesses must still reject unsafe repo-local config
			// with the typed UnsafeRepoConfigError and remediation guidance.
			assertBlocked := func(op string, err error) {
				t.Helper()
				if err == nil {
					t.Fatalf("%s with %s: expected unsafe config error, got nil", op, key)
				}
				var cfgErr *UnsafeRepoConfigError
				if !errors.As(err, &cfgErr) {
					t.Fatalf("%s with %s: expected *UnsafeRepoConfigError, got %T (%v)", op, key, err, err)
				}
				if !strings.EqualFold(cfgErr.Key, key) {
					t.Fatalf("%s with %s: cfgErr.Key = %q, want %q", op, key, cfgErr.Key, key)
				}
				if !strings.Contains(err.Error(), "unsafe repo-local git config key") ||
					!strings.Contains(err.Error(), "--global") ||
					!strings.Contains(err.Error(), "--unset") {
					t.Fatalf("%s with %s: expected remediation guidance in error, got %q", op, key, err.Error())
				}
			}

			assertBlocked("CheckRepoLocalConfig()", CheckRepoLocalConfig(repo))
			writeFile(t, filepath.Join(repo, "STYLE.md"), "# Style\n\n- Updated.\n")
			committed, err := CommitFiles(repo, []string{"STYLE.md"}, "update")
			if committed {
				t.Fatalf("CommitFiles() with %s: expected committed=false", key)
			}
			assertBlocked("CommitFiles()", err)
			assertBlocked("Push()", Push(repo))
			assertBlocked("SwitchBranch()", SwitchBranch(repo, "main"))
			_, pullErr := PullWithSummary(repo, true)
			assertBlocked("PullWithSummary()", pullErr)

			if _, statErr := os.Stat(marker); statErr == nil {
				t.Fatalf("unsafe config %s executed: marker %s exists", key, marker)
			}
		})
	}

	// Global config entries (e.g., user's ~/.gitconfig credential.helper, core.sshCommand,
	// or gpg.ssh.defaultKeyCommand) must NOT be rejected by repo-local config validation.
	t.Run("preserves_global_config", func(t *testing.T) {
		globalCfg := filepath.Join(t.TempDir(), "global.gitconfig")
		writeFile(t, globalCfg, "[credential]\n\thelper = store\n[core]\n\tsshCommand = ssh\n[gpg \"ssh\"]\n\tdefaultKeyCommand = echo ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA\n")
		t.Setenv("GIT_CONFIG_GLOBAL", globalCfg)

		repo := t.TempDir()
		runTestGit(t, repo, "init")
		runTestGit(t, repo, "config", "user.email", "test@example.com")
		runTestGit(t, repo, "config", "user.name", "Test User")
		// Empty repo-local reset value should also be allowed.
		runTestGit(t, repo, "config", "credential.helper", "")
		runTestGit(t, repo, "config", "gpg.ssh.defaultKeyCommand", "")

		if _, err := RepoRoot(repo); err != nil {
			t.Fatalf("RepoRoot() unexpectedly rejected global config: %v", err)
		}
		if err := CheckRepoLocalConfig(repo); err != nil {
			t.Fatalf("CheckRepoLocalConfig() unexpectedly rejected global config: %v", err)
		}
	})
}

func TestExcludeFile_ValidationAndWorktrees(t *testing.T) {
	t.Run("rejects symlinked .git", func(t *testing.T) {
		repo := t.TempDir()
		runTestGit(t, repo, "init")
		outsideGit := filepath.Join(t.TempDir(), "real.git")
		if err := os.Rename(filepath.Join(repo, ".git"), outsideGit); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideGit, filepath.Join(repo, ".git")); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}

		if _, err := ExcludeFile(repo); err == nil {
			t.Fatal("expected ExcludeFile() to reject symlinked .git")
		}
		if _, _, err := ReadExcludeFile(repo); err == nil {
			t.Fatal("expected ReadExcludeFile() to reject symlinked .git")
		}
		if err := WriteExcludeFile(repo, []byte("blocked\n")); err == nil {
			t.Fatal("expected WriteExcludeFile() to reject symlinked .git")
		}
	})

	t.Run("rejects symlinked .git/info", func(t *testing.T) {
		repo := t.TempDir()
		runTestGit(t, repo, "init")
		outside := t.TempDir()
		infoDir := filepath.Join(repo, ".git", "info")
		if err := os.RemoveAll(infoDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, infoDir); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}

		if _, err := ExcludeFile(repo); err == nil {
			t.Fatal("expected ExcludeFile() to reject symlinked .git/info")
		}
		if _, _, err := ReadExcludeFile(repo); err == nil {
			t.Fatal("expected ReadExcludeFile() to reject symlinked .git/info")
		}
		if err := WriteExcludeFile(repo, []byte("blocked\n")); err == nil {
			t.Fatal("expected WriteExcludeFile() to reject symlinked .git/info")
		}
		if _, err := os.Stat(filepath.Join(outside, "exclude")); !os.IsNotExist(err) {
			t.Fatalf("outside exclude file must not be created: err=%v", err)
		}
	})

	t.Run("rejects symlinked .git/info/exclude", func(t *testing.T) {
		repo := t.TempDir()
		runTestGit(t, repo, "init")
		outsideTarget := filepath.Join(t.TempDir(), "target.txt")
		writeFile(t, outsideTarget, "original\n")
		excludePath := filepath.Join(repo, ".git", "info", "exclude")
		_ = os.Remove(excludePath)
		if err := os.Symlink(outsideTarget, excludePath); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}

		if _, err := ExcludeFile(repo); err == nil {
			t.Fatal("expected ExcludeFile() to reject symlinked .git/info/exclude")
		}
		if _, _, err := ReadExcludeFile(repo); err == nil {
			t.Fatal("expected ReadExcludeFile() to reject symlinked .git/info/exclude")
		}
		if err := WriteExcludeFile(repo, []byte("overwritten\n")); err == nil {
			t.Fatal("expected WriteExcludeFile() to reject symlinked .git/info/exclude")
		}
		got, err := os.ReadFile(outsideTarget)
		if err != nil || string(got) != "original\n" {
			t.Fatalf("outside target was modified: data=%q err=%v", string(got), err)
		}
	})

	t.Run("rejects unverified external gitfile", func(t *testing.T) {
		repo := t.TempDir()
		runTestGit(t, repo, "init")
		outsideGitDir := filepath.Join(t.TempDir(), "external-gitdir")
		if err := os.Rename(filepath.Join(repo, ".git"), outsideGitDir); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(outsideGitDir, "info", "exclude"))
		writeFile(t, filepath.Join(repo, ".git"), "gitdir: "+outsideGitDir+"\n")

		if _, err := ExcludeFile(repo); err == nil {
			t.Fatal("expected ExcludeFile() to reject unverified external gitfile")
		}
		if _, _, err := ReadExcludeFile(repo); err == nil {
			t.Fatal("expected ReadExcludeFile() to reject unverified external gitfile")
		}
		if err := WriteExcludeFile(repo, []byte("blocked\n")); err == nil {
			t.Fatal("expected WriteExcludeFile() to reject unverified external gitfile")
		}
		if _, err := os.Stat(filepath.Join(outsideGitDir, "info", "exclude")); !os.IsNotExist(err) {
			t.Fatalf("external gitdir info/exclude must not be created: err=%v", err)
		}
	})

	t.Run("allows symlinked repo root", func(t *testing.T) {
		realRepo := t.TempDir()
		runTestGit(t, realRepo, "init")
		linkRepo := filepath.Join(t.TempDir(), "repo-link")
		if err := os.Symlink(realRepo, linkRepo); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}

		excludePath, err := ExcludeFile(linkRepo)
		if err != nil {
			t.Fatalf("ExcludeFile() through symlinked repo root failed: %v", err)
		}
		wantRealRepo, err := filepath.EvalSymlinks(realRepo)
		if err != nil {
			t.Fatal(err)
		}
		wantExclude := filepath.Join(wantRealRepo, ".git", "info", "exclude")
		if filepath.Clean(excludePath) != filepath.Clean(wantExclude) {
			t.Fatalf("ExcludeFile() = %q, want %q", excludePath, wantExclude)
		}
		if err := WriteExcludeFile(linkRepo, []byte("*.tmp\n")); err != nil {
			t.Fatalf("WriteExcludeFile() through symlinked repo root failed: %v", err)
		}
		data, exists, err := ReadExcludeFile(linkRepo)
		if err != nil || !exists || string(data) != "*.tmp\n" {
			t.Fatalf("ReadExcludeFile() = (%q, %v, %v), want (*.tmp\\n, true, nil)", string(data), exists, err)
		}
	})

	t.Run("allows legitimate git worktree", func(t *testing.T) {
		mainRepo := t.TempDir()
		runTestGit(t, mainRepo, "init")
		runTestGit(t, mainRepo, "config", "user.email", "test@example.com")
		runTestGit(t, mainRepo, "config", "user.name", "Test User")
		writeFile(t, filepath.Join(mainRepo, "README.md"), "# Main\n")
		runTestGit(t, mainRepo, "add", "README.md")
		runTestGit(t, mainRepo, "commit", "-m", "initial")

		wtDir := filepath.Join(t.TempDir(), "wt")
		runTestGit(t, mainRepo, "worktree", "add", wtDir, "-b", "wt-branch")

		// Remove info directory to ensure WriteExcludeFile recreates it safely after validation.
		if err := os.RemoveAll(filepath.Join(mainRepo, ".git", "info")); err != nil {
			t.Fatal(err)
		}

		excludePath, err := ExcludeFile(wtDir)
		if err != nil {
			t.Fatalf("ExcludeFile() on legitimate worktree failed: %v", err)
		}
		wantMainRepo, err := filepath.EvalSymlinks(mainRepo)
		if err != nil {
			t.Fatal(err)
		}
		wantExclude := filepath.Join(wantMainRepo, ".git", "info", "exclude")
		if filepath.Clean(excludePath) != filepath.Clean(wantExclude) {
			t.Fatalf("ExcludeFile() = %q, want %q", excludePath, wantExclude)
		}
		if err := WriteExcludeFile(wtDir, []byte(".relic/memory.md\n")); err != nil {
			t.Fatalf("WriteExcludeFile() on legitimate worktree failed: %v", err)
		}
		data, exists, err := ReadExcludeFile(wtDir)
		if err != nil || !exists || string(data) != ".relic/memory.md\n" {
			t.Fatalf("ReadExcludeFile() = (%q, %v, %v), want (.relic/memory.md\\n, true, nil)", string(data), exists, err)
		}
	})
}

func TestPureGoInspection_MetadataPackedRefsAndEdgeCases(t *testing.T) {
	repo := t.TempDir()
	runTestGit(t, repo, "init", "-b", "feature/pure-go")
	runTestGit(t, repo, "config", "user.email", "test@example.com")
	runTestGit(t, repo, "config", "user.name", "Test User")
	runTestGit(t, repo, "remote", "add", "origin", "https://github.com/example/relic-test.git")

	// Unborn branch: CurrentBranch works, HeadCommit is empty.
	if got := CurrentBranch(repo); got != "feature/pure-go" {
		t.Fatalf("unborn CurrentBranch() = %q, want feature/pure-go", got)
	}
	if got := HeadCommit(repo); got != "" {
		t.Fatalf("unborn HeadCommit() = %q, want empty", got)
	}
	if got := OriginURL(repo); got != "https://github.com/example/relic-test.git" {
		t.Fatalf("OriginURL() = %q, want https://github.com/example/relic-test.git", got)
	}

	// Inside .git directory itself is not inside a working tree.
	if IsGitRepo(filepath.Join(repo, ".git")) {
		t.Fatal("expected IsGitRepo(.git) = false")
	}

	// Commit and verify loose ref + subdirectory discovery.
	subDir := filepath.Join(repo, "pkg", "nested")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(subDir, "file.txt"), "hello\n")
	runTestGit(t, repo, "add", ".")
	runTestGit(t, repo, "commit", "-m", "init")

	realRepo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	gotRoot, err := RepoRoot(subDir)
	if err != nil || filepath.Clean(gotRoot) != filepath.Clean(realRepo) {
		t.Fatalf("RepoRoot(subDir) = (%q, %v), want %q", gotRoot, err, realRepo)
	}
	looseSHA := HeadCommit(subDir)
	if len(looseSHA) != 7 {
		t.Fatalf("HeadCommit(subDir) = %q, want 7-char short SHA", looseSHA)
	}

	// Pack refs so loose ref file is removed, and verify packed-refs resolution.
	runTestGit(t, repo, "pack-refs", "--all")
	if _, err := os.Stat(filepath.Join(repo, ".git", "refs", "heads", "feature", "pure-go")); !os.IsNotExist(err) {
		t.Fatalf("expected loose ref to be removed by pack-refs, stat err=%v", err)
	}
	if packedSHA := HeadCommit(subDir); packedSHA != looseSHA {
		t.Fatalf("HeadCommit() from packed-refs = %q, want %q", packedSHA, looseSHA)
	}

	// Reftable-style invalid HEAD must fall back gracefully without breaking exclude updates.
	writeFile(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/.invalid\n")
	if !IsGitRepo(repo) {
		t.Fatal("expected IsGitRepo=true on reftable-style HEAD")
	}
	if got := CurrentBranch(repo); got != "" {
		t.Fatalf("expected empty CurrentBranch on .invalid HEAD, got %q", got)
	}
	if got := HeadCommit(repo); got != "" {
		t.Fatalf("expected empty HeadCommit on .invalid HEAD, got %q", got)
	}
	if err := WriteExcludeFile(repo, []byte("AGENTS.md\n")); err != nil {
		t.Fatalf("WriteExcludeFile() failed on .invalid HEAD: %v", err)
	}
}

func TestExcludeFile_Submodules(t *testing.T) {
	// Create a bare remote for the submodule.
	subRemote := filepath.Join(t.TempDir(), "sub-remote.git")
	runTestGit(t, "", "init", "--bare", subRemote)

	subSeed := filepath.Join(t.TempDir(), "sub-seed")
	runTestGit(t, "", "clone", subRemote, subSeed)
	runTestGit(t, subSeed, "config", "user.email", "test@example.com")
	runTestGit(t, subSeed, "config", "user.name", "Test User")
	writeFile(t, filepath.Join(subSeed, "lib.txt"), "submodule\n")
	runTestGit(t, subSeed, "add", "lib.txt")
	runTestGit(t, subSeed, "commit", "-m", "sub init")
	runTestGit(t, subSeed, "push", "-u", "origin", "HEAD")

	// Create superproject and add the submodule.
	superRepo := filepath.Join(t.TempDir(), "super")
	runTestGit(t, "", "init", superRepo)
	runTestGit(t, superRepo, "config", "user.email", "test@example.com")
	runTestGit(t, superRepo, "config", "user.name", "Test User")
	writeFile(t, filepath.Join(superRepo, "README.md"), "# Super\n")
	runTestGit(t, superRepo, "add", "README.md")
	runTestGit(t, superRepo, "commit", "-m", "super init")
	runTestGit(t, superRepo, "-c", "protocol.file.allow=always", "submodule", "add", subRemote, "libs/sub")
	runTestGit(t, superRepo, "commit", "-m", "add submodule")

	subDir := filepath.Join(superRepo, "libs", "sub")
	subNested := filepath.Join(subDir, "src")
	if err := os.MkdirAll(subNested, 0o755); err != nil {
		t.Fatal(err)
	}

	realSuper, err := filepath.EvalSymlinks(superRepo)
	if err != nil {
		t.Fatal(err)
	}
	realSub, err := filepath.EvalSymlinks(subDir)
	if err != nil {
		t.Fatal(err)
	}

	if !IsGitRepo(subDir) || !IsGitRepo(subNested) {
		t.Fatal("expected IsGitRepo=true inside submodule")
	}
	gotRoot, err := RepoRoot(subNested)
	if err != nil || filepath.Clean(gotRoot) != filepath.Clean(realSub) {
		t.Fatalf("RepoRoot(subNested) = (%q, %v), want %q", gotRoot, err, realSub)
	}
	if got := CurrentBranch(subDir); got == "" {
		t.Fatal("expected non-empty CurrentBranch in submodule")
	}
	if got := HeadCommit(subDir); got == "" {
		t.Fatal("expected non-empty HeadCommit in submodule")
	}
	if got := OriginURL(subDir); got == "" {
		t.Fatal("expected non-empty OriginURL in submodule")
	}

	wantExclude := filepath.Join(realSuper, ".git", "modules", "libs", "sub", "info", "exclude")
	excludePath, err := ExcludeFile(subDir)
	if err != nil {
		t.Fatalf("ExcludeFile(subDir) error: %v", err)
	}
	if filepath.Clean(excludePath) != filepath.Clean(wantExclude) {
		t.Fatalf("ExcludeFile(subDir) = %q, want %q", excludePath, wantExclude)
	}

	if err := WriteExcludeFile(subDir, []byte("AGENTS.md\n.relic/memory.md\n")); err != nil {
		t.Fatalf("WriteExcludeFile(subDir) error: %v", err)
	}
	data, exists, err := ReadExcludeFile(subDir)
	if err != nil || !exists || string(data) != "AGENTS.md\n.relic/memory.md\n" {
		t.Fatalf("ReadExcludeFile(subDir) = (%q, %v, %v)", string(data), exists, err)
	}

	// Superproject's own exclude file must remain untouched.
	superData, _, err := ReadExcludeFile(superRepo)
	if err != nil {
		t.Fatalf("ReadExcludeFile(superRepo) error: %v", err)
	}
	if strings.Contains(string(superData), ".relic/memory.md") {
		t.Fatalf("superproject exclude was unexpectedly modified: %q", string(superData))
	}

	t.Run("rejects submodule with mismatched core.worktree", func(t *testing.T) {
		fakeSuper := t.TempDir()
		runTestGit(t, fakeSuper, "init")
		modGitDir := filepath.Join(fakeSuper, ".git", "modules", "fake")
		if err := os.MkdirAll(modGitDir, 0o755); err != nil {
			t.Fatal(err)
		}
		otherDir := filepath.Join(fakeSuper, "other")
		if err := os.MkdirAll(otherDir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(modGitDir, "config"), "[core]\n\tworktree = ../../../other\n")
		fakeSub := filepath.Join(fakeSuper, "fake")
		if err := os.MkdirAll(fakeSub, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(fakeSub, ".git"), "gitdir: ../.git/modules/fake\n")

		if _, err := ExcludeFile(fakeSub); err == nil {
			t.Fatal("expected ExcludeFile() to reject submodule with mismatched core.worktree")
		}
	})

	t.Run("rejects submodule with symlinked modules component", func(t *testing.T) {
		fakeSuper := t.TempDir()
		runTestGit(t, fakeSuper, "init")
		outsideMod := filepath.Join(t.TempDir(), "outside-mod")
		if err := os.MkdirAll(outsideMod, 0o755); err != nil {
			t.Fatal(err)
		}
		fakeSub := filepath.Join(fakeSuper, "sub")
		if err := os.MkdirAll(fakeSub, 0o755); err != nil {
			t.Fatal(err)
		}
		realFakeSub, err := filepath.EvalSymlinks(fakeSub)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(outsideMod, "config"), "[core]\n\tworktree = "+realFakeSub+"\n")
		modulesDir := filepath.Join(fakeSuper, ".git", "modules")
		if err := os.MkdirAll(modulesDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideMod, filepath.Join(modulesDir, "sub")); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		writeFile(t, filepath.Join(fakeSub, ".git"), "gitdir: ../.git/modules/sub\n")

		if _, err := ExcludeFile(fakeSub); err == nil {
			t.Fatal("expected ExcludeFile() to reject symlinked submodule gitdir")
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
