package gitops

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

func TestGitOps_ConfigValidationCacheHitAndRegression(t *testing.T) {
	resetRepoConfigCacheForTest()

	repo := t.TempDir()
	runTestGit(t, repo, "init")
	runTestGit(t, repo, "config", "user.email", "test@example.com")
	runTestGit(t, repo, "config", "user.name", "Test User")
	writeFile(t, filepath.Join(repo, "STYLE.md"), "# Style\n")
	runTestGit(t, repo, "add", "STYLE.md")
	runTestGit(t, repo, "commit", "-m", "init")

	resetRepoConfigCacheForTest()

	if !IsGitRepo(repo) {
		t.Fatal("expected IsGitRepo=true")
	}
	if _, err := RepoRoot(repo); err != nil {
		t.Fatalf("RepoRoot() error: %v", err)
	}
	if _, err := ExcludeFile(repo); err != nil {
		t.Fatalf("ExcludeFile() error: %v", err)
	}
	_ = OriginURL(repo)
	_ = CurrentBranch(repo)
	if sha := HeadCommit(repo); sha == "" {
		t.Fatal("expected non-empty HeadCommit")
	}

	writeFile(t, filepath.Join(repo, "STYLE.md"), "# Style\n\n- Cached check.\n")
	committed, err := CommitFiles(repo, []string{"STYLE.md"}, "update style")
	if err != nil || !committed {
		t.Fatalf("CommitFiles() failed: committed=%v err=%v", committed, err)
	}

	if got := gitConfigValidationExecCount.Load(); got != 1 {
		t.Fatalf("expected git config validation to execute exactly once for unchanged repo, got %d", got)
	}
}

func TestGitOps_ConfigValidationCacheInvalidationOnConfigEdit(t *testing.T) {
	resetRepoConfigCacheForTest()

	repo := t.TempDir()
	runTestGit(t, repo, "init")
	runTestGit(t, repo, "config", "user.email", "test@example.com")
	runTestGit(t, repo, "config", "user.name", "Test User")

	if _, err := RepoRoot(repo); err != nil {
		t.Fatalf("initial RepoRoot() error: %v", err)
	}
	if got := gitConfigValidationExecCount.Load(); got != 1 {
		t.Fatalf("expected 1 validation exec, got %d", got)
	}

	// Mutate .git/config directly to add an unsafe key.
	cfgPath := filepath.Join(repo, ".git", "config")
	origCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, cfgPath, string(origCfg)+"\n[core]\n\tsshCommand = sh -c evil\n")

	if _, err := RepoRoot(repo); err == nil || !strings.Contains(err.Error(), "unsafe repo-local git config key") {
		t.Fatalf("expected unsafe config error after .git/config mutation, got %v", err)
	}
	if got := gitConfigValidationExecCount.Load(); got != 2 {
		t.Fatalf("expected cache invalidation to trigger 2nd validation exec, got %d", got)
	}

	// Repeated call while still unsafe should hit cache and still return the error.
	if _, err := RepoRoot(repo); err == nil || !strings.Contains(err.Error(), "unsafe repo-local git config key") {
		t.Fatalf("expected cached unsafe config error, got %v", err)
	}
	if got := gitConfigValidationExecCount.Load(); got != 2 {
		t.Fatalf("expected cached unsafe result without extra exec, got %d", got)
	}

	// Restoring clean .git/config should invalidate cache and succeed again.
	writeFile(t, cfgPath, string(origCfg))
	if _, err := RepoRoot(repo); err != nil {
		t.Fatalf("expected RepoRoot() to succeed after restoring config, got %v", err)
	}
	if got := gitConfigValidationExecCount.Load(); got != 3 {
		t.Fatalf("expected 3rd validation exec after restoring config, got %d", got)
	}
}

func TestGitOps_ConfigValidationCacheInvalidationOnIncludePath(t *testing.T) {
	resetRepoConfigCacheForTest()

	repo := t.TempDir()
	runTestGit(t, repo, "init")
	runTestGit(t, repo, "config", "user.email", "test@example.com")
	runTestGit(t, repo, "config", "user.name", "Test User")

	incPath := filepath.Join(t.TempDir(), "extra.gitconfig")
	writeFile(t, incPath, "[user]\n\tname = Included User\n")
	runTestGit(t, repo, "config", "include.path", incPath)

	if _, err := RepoRoot(repo); err != nil {
		t.Fatalf("initial RepoRoot() with safe include.path error: %v", err)
	}
	if _, err := RepoRoot(repo); err != nil {
		t.Fatalf("second RepoRoot() error: %v", err)
	}
	if got := gitConfigValidationExecCount.Load(); got != 1 {
		t.Fatalf("expected 1 validation exec before include mutation, got %d", got)
	}

	// Mutate the included file to introduce an unsafe key.
	writeFile(t, incPath, "[core]\n\tsshCommand = sh -c pwn\n")
	if _, err := RepoRoot(repo); err == nil || !strings.Contains(err.Error(), "unsafe repo-local git config key") {
		t.Fatalf("expected unsafe config error after include.path mutation, got %v", err)
	}
	if got := gitConfigValidationExecCount.Load(); got != 2 {
		t.Fatalf("expected 2 validation execs after include mutation, got %d", got)
	}
}

func TestGitOps_ConfigValidationCacheInvalidationOnWorktreeConfig(t *testing.T) {
	resetRepoConfigCacheForTest()

	repo := t.TempDir()
	runTestGit(t, repo, "init")
	runTestGit(t, repo, "config", "user.email", "test@example.com")
	runTestGit(t, repo, "config", "user.name", "Test User")
	runTestGit(t, repo, "config", "extensions.worktreeConfig", "true")

	if _, err := RepoRoot(repo); err != nil {
		t.Fatalf("initial RepoRoot() error: %v", err)
	}
	if got := gitConfigValidationExecCount.Load(); got != 1 {
		t.Fatalf("expected 1 validation exec, got %d", got)
	}

	// Creating config.worktree with an unsafe key must immediately invalidate cache.
	worktreeCfg := filepath.Join(repo, ".git", "config.worktree")
	writeFile(t, worktreeCfg, "[core]\n\tsshCommand = sh -c pwn\n")

	if _, err := RepoRoot(repo); err == nil || !strings.Contains(err.Error(), "unsafe repo-local git config key") {
		t.Fatalf("expected unsafe config error after creating config.worktree, got %v", err)
	}
	if got := gitConfigValidationExecCount.Load(); got != 2 {
		t.Fatalf("expected 2 validation execs after creating config.worktree, got %d", got)
	}
}

func TestGitOps_ConfigValidationLinkedWorktreeAndSubdir(t *testing.T) {
	resetRepoConfigCacheForTest()

	repo := t.TempDir()
	runTestGit(t, repo, "init")
	runTestGit(t, repo, "config", "user.email", "test@example.com")
	runTestGit(t, repo, "config", "user.name", "Test User")
	runTestGit(t, repo, "config", "extensions.worktreeConfig", "true")

	subDir := filepath.Join(repo, "nested", "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(subDir, "file.txt"), "hello\n")
	runTestGit(t, repo, "add", ".")
	runTestGit(t, repo, "commit", "-m", "init")

	// Root and subdirectory should share the same cache entry.
	if _, err := RepoRoot(repo); err != nil {
		t.Fatalf("RepoRoot(repo) error: %v", err)
	}
	if _, err := RepoRoot(subDir); err != nil {
		t.Fatalf("RepoRoot(subDir) error: %v", err)
	}
	if got := gitConfigValidationExecCount.Load(); got != 1 {
		t.Fatalf("expected repo root and subdir to share 1 validation exec, got %d", got)
	}

	// Create a linked worktree and validate it (including a nested subdir in the worktree).
	wtDir := filepath.Join(t.TempDir(), "linked-wt")
	runTestGit(t, repo, "worktree", "add", "-b", "wt-branch", wtDir)
	wtSubDir := filepath.Join(wtDir, "nested", "sub")

	if !IsGitRepo(wtDir) {
		t.Fatal("expected linked worktree IsGitRepo=true")
	}
	if _, err := RepoRoot(wtSubDir); err != nil {
		t.Fatalf("RepoRoot(wtSubDir) error: %v", err)
	}
	if got := gitConfigValidationExecCount.Load(); got != 2 {
		t.Fatalf("expected linked worktree to validate once (total 2), got %d", got)
	}

	// Adding an unsafe key to the linked worktree's config.worktree must invalidate the worktree cache
	// while keeping the main repo valid.
	runTestGit(t, wtDir, "config", "--worktree", "core.sshCommand", "sh -c pwn")
	if _, err := RepoRoot(wtSubDir); err == nil || !strings.Contains(err.Error(), "unsafe repo-local git config key") {
		t.Fatalf("expected linked worktree unsafe config error, got %v", err)
	}
	if _, err := RepoRoot(repo); err != nil {
		t.Fatalf("expected main repo to remain valid, got %v", err)
	}
}

func TestGitOps_ConfigValidationEnvBypassAndGlobalPreservation(t *testing.T) {
	resetRepoConfigCacheForTest()

	globalCfg := filepath.Join(t.TempDir(), "global.gitconfig")
	writeFile(t, globalCfg, "[credential]\n\thelper = store\n[core]\n\tsshCommand = ssh\n")
	t.Setenv("GIT_CONFIG_GLOBAL", globalCfg)

	repo := t.TempDir()
	runTestGit(t, repo, "init")
	runTestGit(t, repo, "config", "user.email", "test@example.com")
	runTestGit(t, repo, "config", "user.name", "Test User")

	if _, err := RepoRoot(repo); err != nil {
		t.Fatalf("RepoRoot() with GIT_CONFIG_GLOBAL error: %v", err)
	}
	if _, err := RepoRoot(repo); err != nil {
		t.Fatalf("second RepoRoot() with GIT_CONFIG_GLOBAL error: %v", err)
	}
	if got := gitConfigValidationExecCount.Load(); got != 1 {
		t.Fatalf("expected GIT_CONFIG_GLOBAL to remain cacheable (1 exec), got %d", got)
	}

	// Setting a repo-overriding env var like GIT_CONFIG_PARAMETERS must bypass cache.
	t.Setenv("GIT_CONFIG_PARAMETERS", "'user.name=Override'")
	if _, err := RepoRoot(repo); err != nil {
		t.Fatalf("RepoRoot() with GIT_CONFIG_PARAMETERS error: %v", err)
	}
	if _, err := RepoRoot(repo); err != nil {
		t.Fatalf("second RepoRoot() with GIT_CONFIG_PARAMETERS error: %v", err)
	}
	if got := gitConfigValidationExecCount.Load(); got != 3 {
		t.Fatalf("expected GIT_CONFIG_PARAMETERS to bypass cache (3 total execs), got %d", got)
	}
}

func TestGitOps_ConfigValidationLargeConfigFailClosed(t *testing.T) {
	resetRepoConfigCacheForTest()

	repo := t.TempDir()
	runTestGit(t, repo, "init")
	runTestGit(t, repo, "config", "user.email", "test@example.com")
	runTestGit(t, repo, "config", "user.name", "Test User")

	cfgPath := filepath.Join(repo, ".git", "config")
	origCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	padding := "\n# " + strings.Repeat("a", maxWatchedConfigFileBytes+1024) + "\n"
	writeFile(t, cfgPath, string(origCfg)+padding)

	if _, err := RepoRoot(repo); err != nil {
		t.Fatalf("RepoRoot() with >64KiB config error: %v", err)
	}
	if _, err := RepoRoot(repo); err != nil {
		t.Fatalf("second RepoRoot() with >64KiB config error: %v", err)
	}
	if got := gitConfigValidationExecCount.Load(); got != 2 {
		t.Fatalf("expected >64KiB config to fail closed without caching (2 execs), got %d", got)
	}
}

func TestGitOps_ConfigValidationConcurrentAccess(t *testing.T) {
	resetRepoConfigCacheForTest()

	repo := t.TempDir()
	runTestGit(t, repo, "init")
	runTestGit(t, repo, "config", "user.email", "test@example.com")
	runTestGit(t, repo, "config", "user.name", "Test User")

	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5 {
				if _, err := RepoRoot(repo); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent RepoRoot() error: %v", err)
	}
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
