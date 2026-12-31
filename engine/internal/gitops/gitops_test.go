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

func TestGitOps_PullWithSummaryDryRunDiverged(t *testing.T) {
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

	// Fast-forwardable dry-run sets CanFastForward=true and leaves HEAD unchanged.
	writeFile(t, filepath.Join(seedDir, "STYLE.md"), "# Style\n\n- Remote rule.\n")
	runTestGit(t, seedDir, "add", "STYLE.md")
	runTestGit(t, seedDir, "commit", "-m", "remote ff commit")
	runTestGit(t, seedDir, "push")

	beforeSHA := HeadCommit(cloneDir)
	ffRes, err := PullWithSummary(cloneDir, true)
	if err != nil {
		t.Fatalf("PullWithSummary(dryRun, ff) error: %v", err)
	}
	if !ffRes.CanFastForward || ffRes.Updated || !strings.Contains(ffRes.Commits, "remote ff commit") {
		t.Fatalf("unexpected fast-forward dry-run result: %+v", ffRes)
	}
	if got := HeadCommit(cloneDir); got != beforeSHA {
		t.Fatalf("dry-run mutated HEAD: got %s, want %s", got, beforeSHA)
	}

	// Create a local commit so HEAD diverges from FETCH_HEAD.
	writeFile(t, filepath.Join(cloneDir, "STYLE.md"), "# Style\n\n- Local rule.\n")
	if _, err := CommitFile(cloneDir, "STYLE.md", "local diverge commit"); err != nil {
		t.Fatalf("CommitFile() error: %v", err)
	}
	divergedLocalSHA := HeadCommit(cloneDir)

	divRes, err := PullWithSummary(cloneDir, true)
	if err != nil {
		t.Fatalf("PullWithSummary(dryRun, diverged) error: %v", err)
	}
	if divRes.CanFastForward {
		t.Fatalf("expected CanFastForward=false on diverged branch, got %+v", divRes)
	}
	if divRes.Updated || !strings.Contains(divRes.Commits, "remote ff commit") {
		t.Fatalf("unexpected diverged dry-run result: %+v", divRes)
	}
	if got := HeadCommit(cloneDir); got != divergedLocalSHA {
		t.Fatalf("diverged dry-run mutated HEAD: got %s, want %s", got, divergedLocalSHA)
	}

	// Applying pull on diverged branch must fail with a non-fast-forward recovery hint.
	_, err = PullWithSummary(cloneDir, false)
	if err == nil {
		t.Fatal("expected PullWithSummary(apply) to fail on diverged branch")
	}
	if !strings.Contains(err.Error(), "git pull --rebase") {
		t.Fatalf("expected recovery hint in diverged pull error, got: %v", err)
	}
}

func TestGitOps_ClassifyGitError(t *testing.T) {
	cases := []struct {
		name     string
		errOut   string
		wantHint string
	}{
		{
			name:     "non_interactive_auth_prompt_disabled",
			errOut:   "fatal: could not read Username for 'https://github.com': terminal prompts disabled",
			wantHint: "authentication failed in non-interactive mode",
		},
		{
			name:     "auth_failed_https",
			errOut:   "remote: Invalid username or token.\nfatal: Authentication failed for 'https://github.com/org/repo.git/'",
			wantHint: "authentication failed in non-interactive mode",
		},
		{
			name:     "ssh_publickey_denied",
			errOut:   "git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.",
			wantHint: "authentication failed in non-interactive mode",
		},
		{
			name:     "missing_remote_with_read_error",
			errOut:   "fatal: 'origin' does not appear to be a git repository\nfatal: Could not read from remote repository.",
			wantHint: "no remote or upstream branch is configured",
		},
		{
			name:     "missing_push_destination",
			errOut:   "fatal: No configured push destination.",
			wantHint: "no remote or upstream branch is configured",
		},
		{
			name:     "missing_upstream_branch",
			errOut:   "fatal: The current branch main has no upstream branch.",
			wantHint: "no remote or upstream branch is configured",
		},
		{
			name:     "non_fast_forward_pull",
			errOut:   "fatal: Not possible to fast-forward, aborting.",
			wantHint: "local branch has diverged from remote",
		},
		{
			name:     "non_fast_forward_push",
			errOut:   " ! [rejected] main -> main (non-fast-forward)\nerror: failed to push some refs",
			wantHint: "remote has newer commits (non-fast-forward)",
		},
		{
			name:     "missing_identity",
			errOut:   "Author identity unknown\n*** Please tell me who you are.\nfatal: unable to auto-detect email address",
			wantHint: "git author identity is not configured",
		},
		{
			name:     "unclassified",
			errOut:   "fatal: ambiguous argument 'nope': unknown revision",
			wantHint: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyGitError(tc.errOut)
			if tc.wantHint == "" {
				if got != "" {
					t.Fatalf("classifyGitError(%q) = %q, want empty", tc.errOut, got)
				}
				return
			}
			if !strings.Contains(got, tc.wantHint) {
				t.Fatalf("classifyGitError(%q) = %q, want substring %q", tc.errOut, got, tc.wantHint)
			}
		})
	}
}

func TestGitOps_EndToEndClassifiedErrors(t *testing.T) {
	// 1. Missing Git identity on CommitFile.
	t.Run("missing_identity", func(t *testing.T) {
		emptyCfg := filepath.Join(t.TempDir(), "empty.gitconfig")
		writeFile(t, emptyCfg, "")
		t.Setenv("GIT_CONFIG_GLOBAL", emptyCfg)
		t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
		t.Setenv("GIT_AUTHOR_NAME", "")
		t.Setenv("GIT_AUTHOR_EMAIL", "")
		t.Setenv("GIT_COMMITTER_NAME", "")
		t.Setenv("GIT_COMMITTER_EMAIL", "")

		repo := t.TempDir()
		runTestGit(t, repo, "init")
		writeFile(t, filepath.Join(repo, "STYLE.md"), "# Style\n")

		_, err := CommitFile(repo, "STYLE.md", "style: test")
		if err == nil {
			t.Fatal("expected CommitFile to fail without git identity")
		}
		if !strings.Contains(err.Error(), "git author identity is not configured") {
			t.Fatalf("expected missing-identity hint, got: %v", err)
		}
	})

	// 2. Missing remote on Push.
	t.Run("missing_remote", func(t *testing.T) {
		repo := t.TempDir()
		runTestGit(t, repo, "init")
		runTestGit(t, repo, "config", "user.email", "test@example.com")
		runTestGit(t, repo, "config", "user.name", "Test User")
		writeFile(t, filepath.Join(repo, "STYLE.md"), "# Style\n")
		runTestGit(t, repo, "add", "STYLE.md")
		runTestGit(t, repo, "commit", "-m", "init")

		err := Push(repo)
		if err == nil {
			t.Fatal("expected Push to fail with no remote")
		}
		if !strings.Contains(err.Error(), "no remote or upstream branch is configured") {
			t.Fatalf("expected missing-remote hint, got: %v", err)
		}
	})

	// 3. Non-fast-forward rejection on Push.
	t.Run("non_fast_forward_push", func(t *testing.T) {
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
		runTestGit(t, seedDir, "commit", "-m", "init")
		runTestGit(t, seedDir, "push", "-u", "origin", "HEAD")

		cloneDir := filepath.Join(t.TempDir(), "clone")
		runTestGit(t, "", "clone", remoteDir, cloneDir)
		runTestGit(t, cloneDir, "config", "user.email", "test@example.com")
		runTestGit(t, cloneDir, "config", "user.name", "Test User")

		// Advance remote via seedDir.
		writeFile(t, filepath.Join(seedDir, "STYLE.md"), "# Style\n\n- Remote.\n")
		runTestGit(t, seedDir, "add", "STYLE.md")
		runTestGit(t, seedDir, "commit", "-m", "remote ahead")
		runTestGit(t, seedDir, "push")

		// Make conflicting local commit and try to push.
		writeFile(t, filepath.Join(cloneDir, "STYLE.md"), "# Style\n\n- Local.\n")
		if _, err := CommitFile(cloneDir, "STYLE.md", "local ahead"); err != nil {
			t.Fatal(err)
		}
		err := Push(cloneDir)
		if err == nil {
			t.Fatal("expected Push to fail with non-fast-forward rejection")
		}
		if !strings.Contains(err.Error(), "remote has newer commits (non-fast-forward)") {
			t.Fatalf("expected non-fast-forward push hint, got: %v", err)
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
