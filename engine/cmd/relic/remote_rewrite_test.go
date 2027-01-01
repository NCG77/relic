package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NCG77/relic/engine/internal/config"
)

type offlineGitHubEnv struct {
	relicHome string
	bareRoot  string
}

type bareBrainRepo struct {
	owner    string
	repo     string
	barePath string
	seedDir  string
}

// newOfflineGitHubEnv isolates RELIC_HOME and configures GIT_CONFIG_GLOBAL so
// Git rewrites https://github.com/ URLs to file://<bareRoot>/ completely offline.
func newOfflineGitHubEnv(t *testing.T) *offlineGitHubEnv {
	t.Helper()

	relicHome := t.TempDir()
	bareRoot := filepath.Join(t.TempDir(), "github")
	if err := os.MkdirAll(bareRoot, 0o755); err != nil {
		t.Fatalf("mkdir bareRoot: %v", err)
	}

	gitConfigPath := filepath.Join(t.TempDir(), "gitconfig")
	slashRoot := filepath.ToSlash(bareRoot)
	if !strings.HasPrefix(slashRoot, "/") {
		slashRoot = "/" + slashRoot
	}
	if !strings.HasSuffix(slashRoot, "/") {
		slashRoot += "/"
	}
	filePrefix := "file://" + slashRoot

	runTestGit(t, "", "config", "--file", gitConfigPath, "url."+filePrefix+".insteadOf", "https://github.com/")

	t.Setenv("RELIC_HOME", relicHome)
	t.Setenv("GIT_CONFIG_GLOBAL", gitConfigPath)

	return &offlineGitHubEnv{
		relicHome: relicHome,
		bareRoot:  bareRoot,
	}
}

// createBareBrainRepo creates a local bare repository at <bareRoot>/<owner>/<repo>.git
// with a default "main" branch and a secondary "dev" branch containing distinct valid brains.
func (e *offlineGitHubEnv) createBareBrainRepo(t *testing.T, owner, repo string) *bareBrainRepo {
	t.Helper()

	barePath := filepath.Join(e.bareRoot, owner, repo+".git")
	if err := os.MkdirAll(filepath.Dir(barePath), 0o755); err != nil {
		t.Fatalf("mkdir bare parent: %v", err)
	}
	runTestGit(t, "", "init", "--bare", barePath)
	runTestGit(t, barePath, "symbolic-ref", "HEAD", "refs/heads/main")

	seedDir := filepath.Join(t.TempDir(), owner+"-"+repo+"-seed")
	runTestGit(t, "", "clone", barePath, seedDir)
	runTestGit(t, seedDir, "config", "user.email", "test@example.com")
	runTestGit(t, seedDir, "config", "user.name", "Test User")
	runTestGit(t, seedDir, "checkout", "-b", "main")

	writeCLIFile(t, filepath.Join(seedDir, "AGENTS.md"), "# Main Brain v1\n")
	writeCLIFile(t, filepath.Join(seedDir, "STYLE.md"), "# Style\n\n- Main rule v1.\n")
	writeCLIFile(t, filepath.Join(seedDir, "skills", "offline", "SKILL.md"), "---\nname: offline\ndescription: Offline skill on main.\n---\n\n# Offline Main v1\n")
	runTestGit(t, seedDir, "add", ".")
	runTestGit(t, seedDir, "commit", "-m", "seed main v1")
	runTestGit(t, seedDir, "push", "-u", "origin", "main")

	runTestGit(t, seedDir, "checkout", "-b", "dev")
	writeCLIFile(t, filepath.Join(seedDir, "AGENTS.md"), "# Dev Brain v1\n")
	writeCLIFile(t, filepath.Join(seedDir, "STYLE.md"), "# Style\n\n- Dev rule v1.\n- Dev extra rule.\n")
	writeCLIFile(t, filepath.Join(seedDir, "skills", "offline", "SKILL.md"), "---\nname: offline\ndescription: Offline skill on dev.\n---\n\n# Offline Dev v1\n")
	runTestGit(t, seedDir, "add", ".")
	runTestGit(t, seedDir, "commit", "-m", "seed dev v1")
	runTestGit(t, seedDir, "push", "-u", "origin", "dev")

	runTestGit(t, seedDir, "checkout", "main")

	return &bareBrainRepo{
		owner:    owner,
		repo:     repo,
		barePath: barePath,
		seedDir:  seedDir,
	}
}

func (r *bareBrainRepo) slug() string {
	return r.owner + "/" + r.repo
}

func (r *bareBrainRepo) pushCommit(t *testing.T, branch string, files map[string]string, message string) {
	t.Helper()
	runTestGit(t, r.seedDir, "checkout", branch)
	for rel, content := range files {
		writeCLIFile(t, filepath.Join(r.seedDir, filepath.FromSlash(rel)), content)
	}
	runTestGit(t, r.seedDir, "add", ".")
	runTestGit(t, r.seedDir, "commit", "-m", message)
	runTestGit(t, r.seedDir, "push", "origin", branch)
}

func loadPersistedConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load() failed: %v", err)
	}
	return cfg
}

func evalTestPath(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", path, err)
	}
	return filepath.Clean(resolved)
}

func assertPersistedEntry(t *testing.T, cfg *config.Config, name string, wantRemote bool, wantBranch, wantLocalPath, wantBrainDir string) config.BrainEntry {
	t.Helper()
	entry, ok := cfg.Brains[name]
	if !ok {
		t.Fatalf("config.json missing brain entry %q; got keys: %v", name, cfg.Brains)
	}
	if entry.IsRemote != wantRemote {
		t.Fatalf("entry %q IsRemote = %v, want %v", name, entry.IsRemote, wantRemote)
	}
	if entry.Branch != wantBranch {
		t.Fatalf("entry %q Branch = %q, want %q", name, entry.Branch, wantBranch)
	}
	if entry.LocalPath != wantLocalPath {
		t.Fatalf("entry %q LocalPath = %q, want %q", name, entry.LocalPath, wantLocalPath)
	}
	wantRealBrainDir := evalTestPath(t, wantBrainDir)
	if entry.BrainDir != wantRealBrainDir {
		t.Fatalf("entry %q BrainDir = %q, want %q", name, entry.BrainDir, wantRealBrainDir)
	}
	return entry
}

func TestRunUse_FlagsErrorsAndRemoteStatusMessages(t *testing.T) {
	env := newOfflineGitHubEnv(t)
	remote := env.createBareBrainRepo(t, "acme", "team-brain")

	t.Run("help_flag", func(t *testing.T) {
		for _, flag := range []string{"--help", "-h"} {
			var stdout, stderr bytes.Buffer
			if code := runUse([]string{flag}, &stdout, &stderr); code != 0 {
				t.Fatalf("runUse(%q) exit code = %d, want 0; stderr=%q", flag, code, stderr.String())
			}
			if !strings.Contains(stdout.String(), "Usage: relic use") {
				t.Fatalf("runUse(%q) stdout = %q, want usage", flag, stdout.String())
			}
			if stderr.Len() != 0 {
				t.Fatalf("runUse(%q) unexpected stderr = %q", flag, stderr.String())
			}
		}
	})

	t.Run("invalid_flags_and_missing_args", func(t *testing.T) {
		cases := []struct {
			name       string
			args       []string
			wantErrSub string
		}{
			{
				name:       "missing_positional",
				args:       nil,
				wantErrSub: "Usage: relic use",
			},
			{
				name:       "too_many_positionals",
				args:       []string{remote.slug(), "extra/repo"},
				wantErrSub: "Usage: relic use",
			},
			{
				name:       "unknown_flag",
				args:       []string{"--bogus", remote.slug()},
				wantErrSub: `unknown flag "--bogus"`,
			},
			{
				name:       "missing_branch_value",
				args:       []string{"--branch"},
				wantErrSub: "--branch",
			},
			{
				name:       "missing_short_branch_value",
				args:       []string{"-b"},
				wantErrSub: "-b",
			},
		}

		for _, tc := range cases {
			var stdout, stderr bytes.Buffer
			if code := runUse(tc.args, &stdout, &stderr); code != 2 {
				t.Fatalf("%s: runUse(%v) exit code = %d, want 2; stdout=%q stderr=%q", tc.name, tc.args, code, stdout.String(), stderr.String())
			}
			if !strings.Contains(stderr.String(), tc.wantErrSub) {
				t.Fatalf("%s: stderr = %q, want substring %q", tc.name, stderr.String(), tc.wantErrSub)
			}
		}
	})

	t.Run("useSource_error_exit_code", func(t *testing.T) {
		// Direct file:// URLs must still be rejected by config.ParseSource.
		var stdout, stderr bytes.Buffer
		if code := runUse([]string{"file://" + remote.barePath}, &stdout, &stderr); code != 1 {
			t.Fatalf("runUse(file://) exit code = %d, want 1; stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
		if !strings.Contains(stderr.String(), "unsupported URL scheme") {
			t.Fatalf("expected unsupported URL scheme error, got stderr=%q", stderr.String())
		}

		// Nonexistent remote repo fails git clone and returns exit code 1.
		stdout.Reset()
		stderr.Reset()
		if code := runUse([]string{"acme/does-not-exist"}, &stdout, &stderr); code != 1 {
			t.Fatalf("runUse(missing repo) exit code = %d, want 1; stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
		if !strings.Contains(stderr.String(), "error:") {
			t.Fatalf("expected error on stderr, got %q", stderr.String())
		}
	})

	t.Run("remote_clone_cached_and_refresh_messages", func(t *testing.T) {
		expectedPath := filepath.Join(env.relicHome, "brains", "acme", "team-brain")

		// 1. Initial clone -> "Cloned and activated"
		var stdout, stderr bytes.Buffer
		if code := run([]string{"use", remote.slug()}, &stdout, &stderr); code != 0 {
			t.Fatalf("first run use exit code = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Cloned and activated") {
			t.Fatalf("first run stdout = %q, want %q", stdout.String(), "Cloned and activated")
		}
		cfg1 := loadPersistedConfig(t)
		if cfg1.ActiveBrain != remote.slug() {
			t.Fatalf("ActiveBrain = %q, want %q", cfg1.ActiveBrain, remote.slug())
		}
		entry1 := assertPersistedEntry(t, cfg1, remote.slug(), true, "", expectedPath, expectedPath)
		if entry1.LastPulledAt.IsZero() {
			t.Fatalf("expected non-zero LastPulledAt after initial clone")
		}

		// 2. Repeat activation -> "Activated cached" and LastPulledAt preserved
		time.Sleep(25 * time.Millisecond)
		stdout.Reset()
		stderr.Reset()
		if code := runUse([]string{remote.slug()}, &stdout, &stderr); code != 0 {
			t.Fatalf("cached runUse exit code = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Activated cached") {
			t.Fatalf("cached runUse stdout = %q, want %q", stdout.String(), "Activated cached")
		}
		cfg2 := loadPersistedConfig(t)
		entry2 := assertPersistedEntry(t, cfg2, remote.slug(), true, "", expectedPath, expectedPath)
		if !entry2.LastPulledAt.Equal(entry1.LastPulledAt) {
			t.Fatalf("cached runUse changed LastPulledAt: got %v, want %v", entry2.LastPulledAt, entry1.LastPulledAt)
		}

		// 3. Push upstream commit and run with --refresh -> "Updated and activated" and LastPulledAt advances
		remote.pushCommit(t, "main", map[string]string{
			"AGENTS.md": "# Main Brain v2\n",
			"STYLE.md":  "# Style\n\n- Main rule v1.\n- Main rule v2.\n",
		}, "update main to v2")
		time.Sleep(25 * time.Millisecond)

		stdout.Reset()
		stderr.Reset()
		if code := runUse([]string{remote.slug(), "--refresh"}, &stdout, &stderr); code != 0 {
			t.Fatalf("refresh runUse exit code = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Updated and activated") {
			t.Fatalf("refresh runUse stdout = %q, want %q", stdout.String(), "Updated and activated")
		}
		if !strings.Contains(stdout.String(), "Style rules: 2") {
			t.Fatalf("expected updated style rule count in stdout, got %q", stdout.String())
		}
		cfg3 := loadPersistedConfig(t)
		entry3 := assertPersistedEntry(t, cfg3, remote.slug(), true, "", expectedPath, expectedPath)
		if !entry3.LastPulledAt.After(entry2.LastPulledAt) {
			t.Fatalf("expected LastPulledAt to advance on --refresh: before=%v after=%v", entry2.LastPulledAt, entry3.LastPulledAt)
		}
	})

	t.Run("branch_flags_remote_and_local", func(t *testing.T) {
		expectedDevPath := filepath.Join(env.relicHome, "brains", "acme", "team-brain@dev")
		devName := remote.slug() + "@dev"

		// --branch dev clones the secondary branch
		var stdout, stderr bytes.Buffer
		if code := runUse([]string{remote.slug(), "--branch", "dev"}, &stdout, &stderr); code != 0 {
			t.Fatalf("runUse --branch dev exit code = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Cloned and activated") {
			t.Fatalf("expected Cloned and activated for dev branch, got %q", stdout.String())
		}
		if !strings.Contains(stdout.String(), "Style rules: 2") {
			t.Fatalf("expected dev branch style rules (2), got %q", stdout.String())
		}
		cfg := loadPersistedConfig(t)
		if cfg.ActiveBrain != devName {
			t.Fatalf("ActiveBrain = %q, want %q", cfg.ActiveBrain, devName)
		}
		devEntry := assertPersistedEntry(t, cfg, devName, true, "dev", expectedDevPath, expectedDevPath)
		if devEntry.LastPulledAt.IsZero() {
			t.Fatalf("expected non-zero LastPulledAt for dev branch")
		}

		// -b=dev activates cached dev branch
		stdout.Reset()
		stderr.Reset()
		if code := runUse([]string{"-b=dev", remote.slug()}, &stdout, &stderr); code != 0 {
			t.Fatalf("runUse -b=dev exit code = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Activated cached") {
			t.Fatalf("expected Activated cached for -b=dev, got %q", stdout.String())
		}
		cfgCached := loadPersistedConfig(t)
		devCached := assertPersistedEntry(t, cfgCached, devName, true, "dev", expectedDevPath, expectedDevPath)
		if !devCached.LastPulledAt.Equal(devEntry.LastPulledAt) {
			t.Fatalf("expected LastPulledAt preserved on -b=dev cached run: got %v want %v", devCached.LastPulledAt, devEntry.LastPulledAt)
		}

		// -b <branch> switches a local Git repo branch
		localRepo := filepath.Join(t.TempDir(), "local-brain")
		writeCLIFile(t, filepath.Join(localRepo, "AGENTS.md"), "# Local Main\n")
		writeCLIFile(t, filepath.Join(localRepo, "STYLE.md"), "# Style\n\n- Local main rule.\n")
		writeCLIFile(t, filepath.Join(localRepo, "skills", "local", "SKILL.md"), "---\nname: local\ndescription: Local skill.\n---\n\n# Local\n")
		runTestGit(t, localRepo, "init", "-b", "main")
		runTestGit(t, localRepo, "config", "user.email", "test@example.com")
		runTestGit(t, localRepo, "config", "user.name", "Test User")
		runTestGit(t, localRepo, "add", ".")
		runTestGit(t, localRepo, "commit", "-m", "main commit")

		runTestGit(t, localRepo, "checkout", "-b", "feature")
		writeCLIFile(t, filepath.Join(localRepo, "AGENTS.md"), "# Local Feature\n")
		runTestGit(t, localRepo, "add", "AGENTS.md")
		runTestGit(t, localRepo, "commit", "-m", "feature commit")
		runTestGit(t, localRepo, "checkout", "main")

		stdout.Reset()
		stderr.Reset()
		if code := runUse([]string{localRepo, "-b", "feature"}, &stdout, &stderr); code != 0 {
			t.Fatalf("runUse local -b feature exit code = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Activated brain") {
			t.Fatalf("expected local Activated brain message, got %q", stdout.String())
		}
		if gotBranch := runTestGitOutput(t, localRepo, "branch", "--show-current"); gotBranch != "feature" {
			t.Fatalf("local repo branch = %q, want %q", gotBranch, "feature")
		}
		localName := filepath.Base(localRepo) + "@feature"
		cfgLocal := loadPersistedConfig(t)
		assertPersistedEntry(t, cfgLocal, localName, false, "feature", localRepo, localRepo)
	})
}

func TestUseSource_RemoteLifecycleAndLocalBranchSwitch(t *testing.T) {
	env := newOfflineGitHubEnv(t)
	remote := env.createBareBrainRepo(t, "org", "knowledge")
	expectedPath := filepath.Join(env.relicHome, "brains", "org", "knowledge")

	// 1. Initial remote clone
	entry1, brain1, cloned1, pulled1, err := useSource(remote.slug(), "", false)
	if err != nil {
		t.Fatalf("useSource initial clone failed: %v", err)
	}
	if !cloned1 || pulled1 {
		t.Fatalf("initial clone flags = (cloned=%v, pulled=%v), want (true, false)", cloned1, pulled1)
	}
	if !strings.Contains(brain1.AgentsMD, "Main Brain v1") {
		t.Fatalf("unexpected initial AGENTS.md: %q", brain1.AgentsMD)
	}
	if entry1.LastPulledAt.IsZero() {
		t.Fatalf("expected non-zero LastPulledAt after clone")
	}
	cfg1 := loadPersistedConfig(t)
	persisted1 := assertPersistedEntry(t, cfg1, remote.slug(), true, "", expectedPath, expectedPath)
	if !persisted1.LastPulledAt.Equal(entry1.LastPulledAt) {
		t.Fatalf("persisted LastPulledAt = %v, want %v", persisted1.LastPulledAt, entry1.LastPulledAt)
	}

	// 2. Cached activation preserves existing LastPulledAt (resolve.go:L31-L33)
	time.Sleep(25 * time.Millisecond)
	entry2, _, cloned2, pulled2, err := useSource(remote.slug(), "", false)
	if err != nil {
		t.Fatalf("useSource cached failed: %v", err)
	}
	if cloned2 || pulled2 {
		t.Fatalf("cached flags = (cloned=%v, pulled=%v), want (false, false)", cloned2, pulled2)
	}
	if !entry2.LastPulledAt.Equal(entry1.LastPulledAt) {
		t.Fatalf("cached LastPulledAt = %v, want preserved %v", entry2.LastPulledAt, entry1.LastPulledAt)
	}
	cfg2 := loadPersistedConfig(t)
	persisted2 := assertPersistedEntry(t, cfg2, remote.slug(), true, "", expectedPath, expectedPath)
	if !persisted2.LastPulledAt.Equal(persisted1.LastPulledAt) {
		t.Fatalf("persisted cached LastPulledAt = %v, want %v", persisted2.LastPulledAt, persisted1.LastPulledAt)
	}

	// 3. Push upstream update and refresh (resolve.go:L36-L43)
	remote.pushCommit(t, "main", map[string]string{
		"AGENTS.md": "# Main Brain v2 Refreshed\n",
	}, "upstream refresh commit")
	time.Sleep(25 * time.Millisecond)

	entry3, brain3, cloned3, pulled3, err := useSource(remote.slug(), "", true)
	if err != nil {
		t.Fatalf("useSource refresh failed: %v", err)
	}
	if cloned3 || !pulled3 {
		t.Fatalf("refresh flags = (cloned=%v, pulled=%v), want (false, true)", cloned3, pulled3)
	}
	if !strings.Contains(brain3.AgentsMD, "Main Brain v2 Refreshed") {
		t.Fatalf("expected refreshed AGENTS.md, got %q", brain3.AgentsMD)
	}
	if !entry3.LastPulledAt.After(entry2.LastPulledAt) {
		t.Fatalf("expected LastPulledAt to advance: before=%v after=%v", entry2.LastPulledAt, entry3.LastPulledAt)
	}
	cfg3 := loadPersistedConfig(t)
	persisted3 := assertPersistedEntry(t, cfg3, remote.slug(), true, "", expectedPath, expectedPath)
	if !persisted3.LastPulledAt.After(persisted2.LastPulledAt) {
		t.Fatalf("persisted LastPulledAt did not advance: before=%v after=%v", persisted2.LastPulledAt, persisted3.LastPulledAt)
	}

	// 4. Remote clone error path
	if _, _, _, _, err := useSource("org/nonexistent-repo", "", false); err == nil {
		t.Fatalf("expected error cloning nonexistent remote repo")
	}

	// 5. Local Git repository branch switch (resolve.go:L44-L48)
	localDir := filepath.Join(t.TempDir(), "local-git-brain")
	writeCLIFile(t, filepath.Join(localDir, "AGENTS.md"), "# Local Main\n")
	writeCLIFile(t, filepath.Join(localDir, "skills", "s1", "SKILL.md"), "---\nname: s1\ndescription: S1.\n---\n\n# S1\n")
	runTestGit(t, localDir, "init", "-b", "main")
	runTestGit(t, localDir, "config", "user.email", "test@example.com")
	runTestGit(t, localDir, "config", "user.name", "Test User")
	runTestGit(t, localDir, "add", ".")
	runTestGit(t, localDir, "commit", "-m", "init main")

	runTestGit(t, localDir, "checkout", "-b", "alt")
	writeCLIFile(t, filepath.Join(localDir, "AGENTS.md"), "# Local Alt Branch\n")
	runTestGit(t, localDir, "add", "AGENTS.md")
	runTestGit(t, localDir, "commit", "-m", "init alt")
	runTestGit(t, localDir, "checkout", "main")

	localEntry, localBrain, localCloned, localPulled, err := useSource(localDir, "alt", false)
	if err != nil {
		t.Fatalf("useSource local branch switch failed: %v", err)
	}
	if localCloned || localPulled {
		t.Fatalf("local switch flags = (cloned=%v, pulled=%v), want (false, false)", localCloned, localPulled)
	}
	if !strings.Contains(localBrain.AgentsMD, "Local Alt Branch") {
		t.Fatalf("expected alt branch AGENTS.md, got %q", localBrain.AgentsMD)
	}
	if gotBranch := runTestGitOutput(t, localDir, "branch", "--show-current"); gotBranch != "alt" {
		t.Fatalf("local repo branch = %q, want %q", gotBranch, "alt")
	}
	cfgLocal := loadPersistedConfig(t)
	assertPersistedEntry(t, cfgLocal, localEntry.Name, false, "alt", localDir, localDir)

	// Switching to a nonexistent local branch returns an error.
	if _, _, _, _, err := useSource(localDir, "no-such-branch", false); err == nil {
		t.Fatalf("expected error switching to nonexistent local branch")
	}
}

func TestResolveBrainWithOptions_RemoteCloneAndActiveForceRefresh(t *testing.T) {
	env := newOfflineGitHubEnv(t)
	remote := env.createBareBrainRepo(t, "studio", "shared-brain")

	t.Run("non_readonly_source_override_clones_and_saves_config", func(t *testing.T) {
		expectedDevPath := filepath.Join(env.relicHome, "brains", "studio", "shared-brain@dev")
		devName := remote.slug() + "@dev"

		// Resolve uncached remote source with ReadOnly=false (resolve.go:L116-L141)
		entry, brain, err := resolveBrainWithOptions(remote.slug(), "dev", false, resolveOptions{ReadOnly: false})
		if err != nil {
			t.Fatalf("resolveBrainWithOptions remote clone failed: %v", err)
		}
		if !strings.Contains(brain.AgentsMD, "Dev Brain v1") {
			t.Fatalf("unexpected dev AGENTS.md: %q", brain.AgentsMD)
		}
		expectedDevBrainDir := evalTestPath(t, expectedDevPath)
		if !entry.IsRemote || entry.Branch != "dev" || entry.LocalPath != expectedDevPath || entry.BrainDir != expectedDevBrainDir {
			t.Fatalf("unexpected resolved entry: %+v", entry)
		}
		if entry.LastPulledAt.IsZero() {
			t.Fatalf("expected non-zero LastPulledAt after resolve clone")
		}

		cfg := loadPersistedConfig(t)
		persisted := assertPersistedEntry(t, cfg, devName, true, "dev", expectedDevPath, expectedDevPath)
		if !persisted.LastPulledAt.Equal(entry.LastPulledAt) {
			t.Fatalf("persisted LastPulledAt = %v, want %v", persisted.LastPulledAt, entry.LastPulledAt)
		}

		// Clone error path in resolveBrainWithOptions (resolve.go:L118-L120)
		if _, _, err := resolveBrainWithOptions("studio/missing-repo", "", false, resolveOptions{ReadOnly: false}); err == nil {
			t.Fatalf("expected error resolving nonexistent remote repo")
		}
	})

	t.Run("active_remote_forceRefresh_pulls_and_saves_config", func(t *testing.T) {
		expectedMainPath := filepath.Join(env.relicHome, "brains", "studio", "shared-brain")

		// Activate main branch first
		initialEntry, initialBrain, cloned, _, err := useSource(remote.slug(), "", false)
		if err != nil {
			t.Fatalf("useSource failed: %v", err)
		}
		if !cloned {
			t.Fatalf("expected initial clone")
		}
		if !strings.Contains(initialBrain.AgentsMD, "Main Brain v1") {
			t.Fatalf("unexpected initial AGENTS.md: %q", initialBrain.AgentsMD)
		}

		// Push new commit upstream
		remote.pushCommit(t, "main", map[string]string{
			"AGENTS.md": "# Main Brain v2 via Active Refresh\n",
		}, "active forceRefresh update")
		time.Sleep(25 * time.Millisecond)

		// Without forceRefresh, active brain stays at v1 and preserves LastPulledAt
		pinnedEntry, pinnedBrain, err := resolveBrainWithOptions("", "", false, resolveOptions{ReadOnly: false})
		if err != nil {
			t.Fatalf("resolveBrainWithOptions active pinned failed: %v", err)
		}
		if !strings.Contains(pinnedBrain.AgentsMD, "Main Brain v1") {
			t.Fatalf("expected pinned v1 AGENTS.md, got %q", pinnedBrain.AgentsMD)
		}
		if !pinnedEntry.LastPulledAt.Equal(initialEntry.LastPulledAt) {
			t.Fatalf("pinned resolve changed LastPulledAt: got %v, want %v", pinnedEntry.LastPulledAt, initialEntry.LastPulledAt)
		}

		// With forceRefresh=true, active remote pulls and saves updated LastPulledAt (resolve.go:L176-L188)
		refreshedEntry, refreshedBrain, err := resolveBrainWithOptions("", "", true, resolveOptions{ReadOnly: false})
		if err != nil {
			t.Fatalf("resolveBrainWithOptions active forceRefresh failed: %v", err)
		}
		if !strings.Contains(refreshedBrain.AgentsMD, "Main Brain v2 via Active Refresh") {
			t.Fatalf("expected refreshed v2 AGENTS.md, got %q", refreshedBrain.AgentsMD)
		}
		if !refreshedEntry.LastPulledAt.After(initialEntry.LastPulledAt) {
			t.Fatalf("expected LastPulledAt to advance on active forceRefresh: before=%v after=%v", initialEntry.LastPulledAt, refreshedEntry.LastPulledAt)
		}

		cfg := loadPersistedConfig(t)
		persisted := assertPersistedEntry(t, cfg, remote.slug(), true, "", expectedMainPath, expectedMainPath)
		if !persisted.LastPulledAt.After(initialEntry.LastPulledAt) {
			t.Fatalf("persisted LastPulledAt did not advance: before=%v after=%v", initialEntry.LastPulledAt, persisted.LastPulledAt)
		}

		// Verify active forceRefresh error path when upstream bare repo is unavailable (resolve.go:L178-L180)
		if err := os.RemoveAll(remote.barePath); err != nil {
			t.Fatalf("remove bare repo: %v", err)
		}
		if _, _, err := resolveBrainWithOptions("", "", true, resolveOptions{ReadOnly: false}); err == nil {
			t.Fatalf("expected error on active forceRefresh when upstream remote is missing")
		}
	})
}
