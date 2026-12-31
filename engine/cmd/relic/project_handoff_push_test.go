package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/memory"
	"github.com/NCG77/relic/engine/internal/project"
)

// setupLocalBrain initializes and activates a local brain directory under an
// isolated RELIC_HOME. When asGitRepo is true, the brain directory is
// initialized as a Git repository with an initial commit.
func setupLocalBrain(t *testing.T, name string, asGitRepo bool) string {
	t.Helper()
	brainDir := filepath.Join(t.TempDir(), name)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init %q failed (code=%d): %s", brainDir, code, stderr.String())
	}
	if asGitRepo {
		initGitRepo(t, brainDir)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use %q failed (code=%d): %s", brainDir, code, stderr.String())
	}
	return brainDir
}

// setupBareRemoteBrain creates a local bare Git remote, seeds it with an
// initialized brain, and clones it into a local working copy with git user
// config set so commits and pushes succeed offline.
func setupBareRemoteBrain(t *testing.T) (remoteDir, seedDir, localClone string) {
	t.Helper()

	remoteDir = filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", remoteDir).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v\n%s", err, string(out))
	}

	seedDir = filepath.Join(t.TempDir(), "seed")
	runTestGit(t, "", "clone", remoteDir, seedDir)
	runTestGit(t, seedDir, "config", "user.email", "test@example.com")
	runTestGit(t, seedDir, "config", "user.name", "Test User")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", seedDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init seed brain failed: %s", stderr.String())
	}
	runTestGit(t, seedDir, "add", ".")
	runTestGit(t, seedDir, "commit", "-m", "seed brain")
	runTestGit(t, seedDir, "push", "-u", "origin", "HEAD")

	localClone = filepath.Join(t.TempDir(), "local-brain")
	runTestGit(t, "", "clone", remoteDir, localClone)
	runTestGit(t, localClone, "config", "user.email", "test@example.com")
	runTestGit(t, localClone, "config", "user.name", "Test User")
	return remoteDir, seedDir, localClone
}

func chdirForTest(t *testing.T, dir string) {
	t.Helper()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("os.Chdir(%q): %v", dir, err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(orig); err != nil {
			t.Errorf("restore cwd %q: %v", orig, err)
		}
	})
}

func TestCLI_ProjectUsageShowPathAndNote(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := setupLocalBrain(t, "brain", true)
	projDir := filepath.Join(t.TempDir(), "alpha-app")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	expectedProjDir, err := project.Dir(brainDir, "alpha-app")
	if err != nil {
		t.Fatal(err)
	}

	// Table-driven checks before project initialization (usage, errors, missing project, path).
	preInitCases := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout []string
		wantStderr []string
	}{
		{
			name:       "project --help",
			args:       []string{"project", "--help"},
			wantCode:   0,
			wantStdout: []string{"Usage:", "relic project list", "relic project show", "relic project note"},
		},
		{
			name:       "proj alias help",
			args:       []string{"proj", "help"},
			wantCode:   0,
			wantStdout: []string{"Usage:", "relic project path"},
		},
		{
			name:       "unknown project subcommand",
			args:       []string{"project", "bogus"},
			wantCode:   2,
			wantStderr: []string{`unknown project subcommand "bogus"`, "Usage:"},
		},
		{
			name:       "project list when empty",
			args:       []string{"project", "list"},
			wantCode:   0,
			wantStdout: []string{"No projects found in"},
		},
		{
			name:       "project show --help",
			args:       []string{"project", "show", "--help"},
			wantCode:   0,
			wantStdout: []string{"Usage:", "relic project show"},
		},
		{
			name:       "project show unexpected argument",
			args:       []string{"project", "show", "extra"},
			wantCode:   2,
			wantStderr: []string{`unexpected argument "extra"`},
		},
		{
			name:       "project show missing project",
			args:       []string{"project", "show", "--project", "alpha-app"},
			wantCode:   0,
			wantStdout: []string{`No project memory found for "alpha-app"`, "relic project init --project alpha-app"},
		},
		{
			name:       "project path --help",
			args:       []string{"project", "path", "--help"},
			wantCode:   0,
			wantStdout: []string{"Usage:", "relic project path"},
		},
		{
			name:       "project path unexpected argument",
			args:       []string{"project", "path", "extra"},
			wantCode:   2,
			wantStderr: []string{`unexpected argument "extra"`},
		},
		{
			name:       "project path with --dir",
			args:       []string{"project", "path", "--dir", projDir},
			wantCode:   0,
			wantStdout: []string{expectedProjDir},
		},
		{
			name:       "project path with --project=",
			args:       []string{"project", "path", "--project=alpha-app"},
			wantCode:   0,
			wantStdout: []string{expectedProjDir},
		},
		{
			name:       "project note --help",
			args:       []string{"project", "note", "--help"},
			wantCode:   0,
			wantStdout: []string{"Usage:", "relic project note"},
		},
		{
			name:       "project note missing text",
			args:       []string{"project", "note", "--project", "alpha-app"},
			wantCode:   2,
			wantStderr: []string{"Usage: relic project note"},
		},
		{
			name:       "project note unknown flag",
			args:       []string{"project", "note", "--bogus", "hello"},
			wantCode:   2,
			wantStderr: []string{`unknown flag "--bogus"`},
		},
		{
			name:       "project export missing project",
			args:       []string{"project", "export", "--project", "alpha-app"},
			wantCode:   1,
			wantStderr: []string{`no project memory found for "alpha-app"`},
		},
	}

	for _, tc := range preInitCases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			got := run(tc.args, &stdout, &stderr)
			if got != tc.wantCode {
				t.Fatalf("run(%v) = %d, want %d\nstdout:\n%s\nstderr:\n%s", tc.args, got, tc.wantCode, stdout.String(), stderr.String())
			}
			for _, want := range tc.wantStdout {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("stdout missing %q:\n%s", want, stdout.String())
				}
			}
			for _, want := range tc.wantStderr {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr missing %q:\n%s", want, stderr.String())
				}
			}
		})
	}

	// Initialize project, then test default no-arg show, empty --file, invalid --file, note with --section/-s, populated --file, and --copy error.
	var stdout, stderr bytes.Buffer
	if code := run([]string{"project", "init", "--dir", projDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("project init failed: %s", stderr.String())
	}

	// Re-running init reports already initialized.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "init", "--dir", projDir}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "already initialized") {
		t.Fatalf("second project init: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	// Clear template files so we can verify empty file and all-files-empty paths in runProjectShow.
	for _, fname := range []string{"STATUS.md", "PLAN.md", "DECISIONS.md", "STYLE.md"} {
		writeCLIFile(t, filepath.Join(expectedProjDir, fname), "")
	}

	// Default no-arg `relic project` dispatches to runProjectShow using cwd.
	chdirForTest(t, projDir)
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "all files are empty") {
		t.Fatalf("default project show (empty): code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	postInitCases := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout []string
		wantStderr []string
	}{
		{
			name:       "show empty --file status",
			args:       []string{"project", "show", "--project", "alpha-app", "--file", "status"},
			wantCode:   0,
			wantStdout: []string{`STATUS.md is empty for project "alpha-app".`},
		},
		{
			name:       "show invalid --file",
			args:       []string{"project", "show", "--project", "alpha-app", "--file=unknown"},
			wantCode:   2,
			wantStderr: []string{"error:"},
		},
		{
			name:       "note with --section and --agent",
			args:       []string{"project", "note", "--project", "alpha-app", "--section", "blockers", "--agent", "codex", "Waiting on staging key"},
			wantCode:   0,
			wantStdout: []string{"Added note to", "committed locally"},
		},
		{
			name:       "note with -s shorthand",
			args:       []string{"project", "note", "--dir", projDir, "-s", "next", "Run migration script"},
			wantCode:   0,
			wantStdout: []string{"Added note to", "committed locally"},
		},
		{
			name:       "show populated --file status",
			args:       []string{"project", "show", "--dir", projDir, "--file", "status"},
			wantCode:   0,
			wantStdout: []string{"Waiting on staging key", "Run migration script"},
		},
		{
			name:       "show full populated project",
			args:       []string{"project", "show", "--project", "alpha-app"},
			wantCode:   0,
			wantStdout: []string{"Waiting on staging key", "Run migration script"},
		},
	}

	for _, tc := range postInitCases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			got := run(tc.args, &out, &errBuf)
			if got != tc.wantCode {
				t.Fatalf("run(%v) = %d, want %d\nstdout:\n%s\nstderr:\n%s", tc.args, got, tc.wantCode, out.String(), errBuf.String())
			}
			for _, want := range tc.wantStdout {
				if !strings.Contains(out.String(), want) {
					t.Errorf("stdout missing %q:\n%s", want, out.String())
				}
			}
			for _, want := range tc.wantStderr {
				if !strings.Contains(errBuf.String(), want) {
					t.Errorf("stderr missing %q:\n%s", want, errBuf.String())
				}
			}
		})
	}

	// Safely test runProjectExport --copy / copyToClipboard error path with an empty PATH so no host clipboard tool is invoked.
	t.Run("project export --copy fails cleanly when no clipboard binary exists", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		var out, errBuf bytes.Buffer
		got := run([]string{"project", "export", "--project", "alpha-app", "--copy"}, &out, &errBuf)
		if got != 1 {
			t.Fatalf("export --copy with empty PATH = %d, want 1\nstdout:\n%s\nstderr:\n%s", got, out.String(), errBuf.String())
		}
		if !strings.Contains(errBuf.String(), "copy to clipboard") {
			t.Fatalf("expected clipboard error on stderr, got:\n%s", errBuf.String())
		}
	})
}

func TestHasSectionFlag(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want bool
	}{
		{name: "empty", args: nil, want: false},
		{name: "no section flag", args: []string{"--project", "demo", "old", "new"}, want: false},
		{name: "long --section", args: []string{"--section", "Go", "old", "new"}, want: true},
		{name: "long --section=", args: []string{"--section=Go", "old", "new"}, want: true},
		{name: "short -s", args: []string{"-s", "Testing", "old", "new"}, want: true},
		{name: "short -s=", args: []string{"-s=Testing", "old", "new"}, want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasSectionFlag(tc.args); got != tc.want {
				t.Fatalf("hasSectionFlag(%v) = %v, want %v", tc.args, got, tc.want)
			}
		})
	}
}

func TestCLI_ProjectStatusPlanAndStyleBranches(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := setupLocalBrain(t, "brain", true)
	projDir := filepath.Join(t.TempDir(), "beta-svc")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}

	planFile := filepath.Join(t.TempDir(), "plan-input.md")
	writeCLIFile(t, planFile, "## Phase 1\n\n- Build ingestion pipeline\n")
	missingPlanFile := filepath.Join(t.TempDir(), "does-not-exist.md")

	steps := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout []string
		wantStderr []string
	}{
		// runProjectStatus branches
		{
			name:       "status --help",
			args:       []string{"project", "status", "--help"},
			wantCode:   0,
			wantStdout: []string{"Usage:", "relic project status"},
		},
		{
			name:       "status bad flag",
			args:       []string{"project", "status", "--bogus"},
			wantCode:   2,
			wantStderr: []string{`unexpected argument "--bogus"`},
		},
		{
			name:       "status read-only when empty",
			args:       []string{"project", "status", "--project", "beta-svc"},
			wantCode:   0,
			wantStdout: []string{`No STATUS.md saved for project "beta-svc".`},
		},
		{
			name:       "status write with --decision and --blocker",
			args:       []string{"project", "status", "--dir", projDir, "--goal", "Ship v2", "--decision", "Use SQLite", "--blocker", "Need TLS cert", "--agent", "codex"},
			wantCode:   0,
			wantStdout: []string{"Saved status to", "committed locally"},
		},
		{
			name:       "status read-only when populated",
			args:       []string{"project", "status", "--project", "beta-svc"},
			wantCode:   0,
			wantStdout: []string{"Ship v2", "Use SQLite", "Need TLS cert"},
		},

		// runProjectPlan branches
		{
			name:       "plan --help",
			args:       []string{"project", "plan", "--help"},
			wantCode:   0,
			wantStdout: []string{"Usage:", "relic project plan"},
		},
		{
			name:       "plan unknown flag",
			args:       []string{"project", "plan", "--bogus"},
			wantCode:   2,
			wantStderr: []string{`unknown flag "--bogus"`},
		},
		{
			name:       "plan read-only when empty",
			args:       []string{"project", "plan", "--project", "beta-svc"},
			wantCode:   0,
			wantStdout: []string{`No PLAN.md saved for project "beta-svc".`},
		},
		{
			name:       "plan missing --file error",
			args:       []string{"project", "plan", "--project", "beta-svc", "--file", missingPlanFile},
			wantCode:   1,
			wantStderr: []string{"error: read"},
		},
		{
			name:       "plan write from --file",
			args:       []string{"project", "plan", "--project", "beta-svc", "--file", planFile},
			wantCode:   0,
			wantStdout: []string{"Updated", "committed locally"},
		},
		{
			name:       "plan --append update",
			args:       []string{"project", "plan", "--project", "beta-svc", "--append", "## Phase 2\n\n- Add metrics"},
			wantCode:   0,
			wantStdout: []string{"Appended to", "committed locally"},
		},
		{
			name:       "plan read-only when populated",
			args:       []string{"project", "plan", "--project", "beta-svc"},
			wantCode:   0,
			wantStdout: []string{"Build ingestion pipeline", "Add metrics"},
		},

		// runProjectStyle branches
		{
			name:       "style --help",
			args:       []string{"project", "style", "--help"},
			wantCode:   0,
			wantStdout: []string{"Usage:", "relic project style"},
		},
		{
			name:       "style unknown flag",
			args:       []string{"project", "style", "list", "--bogus"},
			wantCode:   2,
			wantStderr: []string{`unknown flag "--bogus"`},
		},
		{
			name:       "style unknown subcommand",
			args:       []string{"project", "style", "bogus", "--project", "beta-svc"},
			wantCode:   2,
			wantStderr: []string{`unknown style subcommand "bogus"`},
		},
		{
			name:       "style list when empty",
			args:       []string{"project", "style", "list", "--project", "beta-svc"},
			wantCode:   0,
			wantStdout: []string{`No project style rules saved for "beta-svc".`},
		},
		{
			name:       "style add missing rule error",
			args:       []string{"project", "style", "add", "--project", "beta-svc"},
			wantCode:   2,
			wantStderr: []string{"Usage: relic project style add"},
		},
		{
			name:       "style add rule",
			args:       []string{"project", "style", "add", "--project", "beta-svc", "--section", "Go", "Use table-driven tests."},
			wantCode:   0,
			wantStdout: []string{"Saved rule to", `under "Go"`, "committed locally"},
		},
		{
			name:       "style duplicate add",
			args:       []string{"project", "style", "add", "--project", "beta-svc", "--section", "Go", "Use table-driven tests."},
			wantCode:   0,
			wantStdout: []string{"Rule already present in"},
		},
		{
			name:       "style show when populated",
			args:       []string{"project", "style", "show", "--project", "beta-svc"},
			wantCode:   0,
			wantStdout: []string{"## Go", "Use table-driven tests."},
		},
		{
			name:       "style replace wrong arg count",
			args:       []string{"project", "style", "replace", "--project", "beta-svc", "only-one"},
			wantCode:   2,
			wantStderr: []string{"Usage: relic project style replace"},
		},
		{
			name:       "style replace without --section preserves section",
			args:       []string{"project", "style", "replace", "--project", "beta-svc", "table-driven", "Prefer table-driven Go tests."},
			wantCode:   0,
			wantStdout: []string{"Replaced", "Prefer table-driven Go tests.", "committed locally"},
		},
		{
			name:       "style replace with --section moves section",
			args:       []string{"project", "style", "replace", "--project", "beta-svc", "--section", "Testing", "Prefer table-driven", "Always write table-driven tests."},
			wantCode:   0,
			wantStdout: []string{"Replaced", "Always write table-driven tests.", "committed locally"},
		},
		{
			name:       "style forget missing query error",
			args:       []string{"project", "style", "forget", "--project", "beta-svc"},
			wantCode:   2,
			wantStderr: []string{"Usage: relic project style forget"},
		},
		{
			name:       "style forget removes rule",
			args:       []string{"project", "style", "forget", "--project", "beta-svc", "Always write table-driven"},
			wantCode:   0,
			wantStdout: []string{"Removed rule", "committed locally"},
		},
	}

	for _, tc := range steps {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			got := run(tc.args, &stdout, &stderr)
			if got != tc.wantCode {
				t.Fatalf("run(%v) = %d, want %d\nstdout:\n%s\nstderr:\n%s", tc.args, got, tc.wantCode, stdout.String(), stderr.String())
			}
			for _, want := range tc.wantStdout {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("stdout missing %q:\n%s", want, stdout.String())
				}
			}
			for _, want := range tc.wantStderr {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr missing %q:\n%s", want, stderr.String())
				}
			}
		})
	}

	// Verify STYLE.md no longer contains the forgotten rule and has the Testing section.
	stylePath, err := project.StylePath(brainDir, "beta-svc")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(stylePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "Always write table-driven tests.") {
		t.Fatalf("expected forgotten rule to be removed from %s:\n%s", stylePath, string(data))
	}
}

func TestCLI_HandoffBranchesAndMemoryAlias(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	gitProj := filepath.Join(t.TempDir(), "git-proj")
	if err := os.MkdirAll(gitProj, 0o755); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, gitProj, "init")

	plainProj := filepath.Join(t.TempDir(), "plain-proj")
	if err := os.MkdirAll(plainProj, 0o755); err != nil {
		t.Fatal(err)
	}

	chdirForTest(t, gitProj)

	cases := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout []string
		wantStderr []string
	}{
		{
			name:       "handoff --help",
			args:       []string{"handoff", "--help"},
			wantCode:   0,
			wantStdout: []string{"Usage:", "relic handoff [show]", "relic handoff path"},
		},
		{
			name:       "memory alias help",
			args:       []string{"memory", "help"},
			wantCode:   0,
			wantStdout: []string{"Usage:", "relic handoff save"},
		},
		{
			name:       "handoff unknown subcommand",
			args:       []string{"handoff", "bogus"},
			wantCode:   2,
			wantStderr: []string{`unknown handoff subcommand "bogus"`, "Usage:"},
		},
		{
			name:       "handoff no-arg default show when empty",
			args:       []string{"handoff"},
			wantCode:   0,
			wantStdout: []string{"No project memory saved in"},
		},
		{
			name:       "memory alias show when empty",
			args:       []string{"memory", "show", "--dir", gitProj},
			wantCode:   0,
			wantStdout: []string{"No project memory saved in"},
		},
		{
			name:       "handoff clear when empty",
			args:       []string{"handoff", "clear", "--dir", gitProj},
			wantCode:   0,
			wantStdout: []string{"No project memory file found to clear."},
		},
		{
			name:       "handoff path --help",
			args:       []string{"handoff", "path", "--help"},
			wantCode:   0,
			wantStdout: []string{"Usage:", "relic handoff path"},
		},
		{
			name:       "handoff path unexpected argument",
			args:       []string{"handoff", "path", "extra"},
			wantCode:   2,
			wantStderr: []string{`unexpected argument "extra"`},
		},
		{
			name:       "handoff path with --dir",
			args:       []string{"handoff", "path", "--dir", gitProj},
			wantCode:   0,
			wantStdout: []string{memory.Path(gitProj)},
		},
		{
			name:       "handoff note missing text",
			args:       []string{"handoff", "note", "--dir", gitProj},
			wantCode:   2,
			wantStderr: []string{"Usage: relic handoff note"},
		},
		{
			name:       "handoff save in git repo adds git exclude",
			args:       []string{"handoff", "save", "--dir", gitProj, "--decision", "Keep SQL simple", "--blocker", "Waiting for QA", "Finish release"},
			wantCode:   0,
			wantStdout: []string{"hidden via .git/info/exclude"},
		},
		{
			name:       "handoff save with --track removes git exclude",
			args:       []string{"handoff", "save", "--dir", gitProj, "--track", "--goal", "Tracked goal"},
			wantCode:   0,
			wantStdout: []string{"tracked in git"},
		},
		{
			name:       "handoff no-arg default show when populated",
			args:       []string{"handoff"},
			wantCode:   0,
			wantStdout: []string{"Tracked goal"},
		},
		{
			name:       "handoff save in non-git dir with --sync warns when no active brain",
			args:       []string{"handoff", "save", "--dir", plainProj, "--goal", "Plain dir goal", "--sync"},
			wantCode:   0,
			wantStdout: []string{"Saved project memory:"},
			wantStderr: []string{"warning: memory saved, but sync skipped"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			got := run(tc.args, &stdout, &stderr)
			if got != tc.wantCode {
				t.Fatalf("run(%v) = %d, want %d\nstdout:\n%s\nstderr:\n%s", tc.args, got, tc.wantCode, stdout.String(), stderr.String())
			}
			for _, want := range tc.wantStdout {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("stdout missing %q:\n%s", want, stdout.String())
				}
			}
			for _, want := range tc.wantStderr {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr missing %q:\n%s", want, stderr.String())
				}
			}
		})
	}

	// Verify --track actually removed the memory entry from .git/info/exclude.
	excludeBytes, err := os.ReadFile(filepath.Join(gitProj, ".git", "info", "exclude"))
	if err == nil && strings.Contains(string(excludeBytes), memory.FileName) {
		t.Fatalf("expected --track to remove %s from .git/info/exclude, got:\n%s", memory.FileName, string(excludeBytes))
	}
}

func TestCLI_PushAndCommitProjectChanges(t *testing.T) {
	t.Run("runPush branches with bare remote, help, extra args, and non-git brain", func(t *testing.T) {
		t.Setenv("RELIC_HOME", t.TempDir())

		// --help and extra args work before config lookup.
		cases := []struct {
			name       string
			args       []string
			wantCode   int
			wantStdout string
			wantStderr string
		}{
			{name: "push --help", args: []string{"push", "--help"}, wantCode: 0, wantStdout: "Usage: relic push"},
			{name: "push extra arg", args: []string{"push", "origin"}, wantCode: 2, wantStderr: "Usage: relic push"},
			{name: "push without active brain", args: []string{"push"}, wantCode: 1, wantStderr: "no active brain configured"},
		}
		for _, tc := range cases {
			var stdout, stderr bytes.Buffer
			if code := run(tc.args, &stdout, &stderr); code != tc.wantCode {
				t.Fatalf("%s: run(%v) = %d, want %d (stderr=%q)", tc.name, tc.args, code, tc.wantCode, stderr.String())
			}
			if tc.wantStdout != "" && !strings.Contains(stdout.String(), tc.wantStdout) {
				t.Fatalf("%s: stdout missing %q: %q", tc.name, tc.wantStdout, stdout.String())
			}
			if tc.wantStderr != "" && !strings.Contains(stderr.String(), tc.wantStderr) {
				t.Fatalf("%s: stderr missing %q: %q", tc.name, tc.wantStderr, stderr.String())
			}
		}

		// Non-git brain returns exit code 1.
		setupLocalBrain(t, "non-git-brain", false)
		var stdout, stderr bytes.Buffer
		if code := run([]string{"push"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "not a git repository") {
			t.Fatalf("push non-git brain: code=%d stderr=%q", code, stderr.String())
		}

		// Bare-remote happy-path push.
		remoteDir, _, localClone := setupBareRemoteBrain(t)
		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"use", localClone}, &stdout, &stderr); code != 0 {
			t.Fatalf("use localClone failed: %s", stderr.String())
		}
		writeCLIFile(t, filepath.Join(localClone, "STYLE.md"), "# Style\n\n- Push verified.\n")
		runTestGit(t, localClone, "add", "STYLE.md")
		runTestGit(t, localClone, "commit", "-m", "push style update")

		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"push"}, &stdout, &stderr); code != 0 {
			t.Fatalf("push to bare remote failed: code=%d stderr=%s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Pushed") {
			t.Fatalf("expected push confirmation, got: %q", stdout.String())
		}
		remoteLog := runTestGitOutput(t, remoteDir, "log", "-1", "--pretty=%s")
		if remoteLog != "push style update" {
			t.Fatalf("remote HEAD commit = %q, want %q", remoteLog, "push style update")
		}
	})

	t.Run("commitProjectChanges --push paths", func(t *testing.T) {
		t.Run("successful push to bare remote", func(t *testing.T) {
			t.Setenv("RELIC_HOME", t.TempDir())
			remoteDir, _, localClone := setupBareRemoteBrain(t)

			target := filepath.Join(localClone, "projects", "demo", "STATUS.md")
			writeCLIFile(t, target, "# Status\n")
			entry := &config.BrainEntry{Name: "local-brain", LocalPath: localClone, IsRemote: false}

			var stdout, stderr bytes.Buffer
			commitProjectChanges(entry, []string{target}, "project(demo): update status", "Saved status", true, &stdout, &stderr)
			if !strings.Contains(stdout.String(), "committed locally") || !strings.Contains(stdout.String(), `Pushed "local-brain" to remote.`) {
				t.Fatalf("unexpected stdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
			}
			if stderr.Len() != 0 {
				t.Fatalf("unexpected stderr:\n%s", stderr.String())
			}
			if got := runTestGitOutput(t, remoteDir, "log", "-1", "--pretty=%s"); got != "project(demo): update status" {
				t.Fatalf("remote commit = %q, want %q", got, "project(demo): update status")
			}
		})

		t.Run("push failure when no remote exists", func(t *testing.T) {
			t.Setenv("RELIC_HOME", t.TempDir())
			brainDir := setupLocalBrain(t, "no-remote-brain", true)

			target := filepath.Join(brainDir, "projects", "demo", "STATUS.md")
			writeCLIFile(t, target, "# Status\n")
			entry := &config.BrainEntry{Name: "no-remote-brain", LocalPath: brainDir, IsRemote: false}

			var stdout, stderr bytes.Buffer
			commitProjectChanges(entry, []string{target}, "project(demo): update status", "Saved status", true, &stdout, &stderr)
			if !strings.Contains(stdout.String(), "committed locally") {
				t.Fatalf("expected local commit message, got stdout:\n%s", stdout.String())
			}
			if !strings.Contains(stderr.String(), "git push failed") {
				t.Fatalf("expected push failure warning on stderr, got:\n%s", stderr.String())
			}
		})

		t.Run("skipped push on cached remote brain", func(t *testing.T) {
			t.Setenv("RELIC_HOME", t.TempDir())
			brainDir := setupLocalBrain(t, "cached-remote", true)

			target := filepath.Join(brainDir, "projects", "demo", "STATUS.md")
			writeCLIFile(t, target, "# Status\n")
			entry := &config.BrainEntry{
				Name:      "owner/repo",
				Source:    "https://github.com/owner/repo",
				LocalPath: brainDir,
				IsRemote:  true,
			}

			var stdout, stderr bytes.Buffer
			commitProjectChanges(entry, []string{target}, "project(demo): update status", "Saved status", true, &stdout, &stderr)
			if !strings.Contains(stderr.String(), "is a cached clone") || !strings.Contains(stderr.String(), "skipping push") {
				t.Fatalf("expected cached clone skip warning on stderr, got:\n%s", stderr.String())
			}

			// Also cover non-push note for cached remote brain.
			stdout.Reset()
			stderr.Reset()
			commitProjectChanges(entry, []string{target}, "project(demo): no-op", "Saved status", false, &stdout, &stderr)
			if !strings.Contains(stdout.String(), "is a cached clone") {
				t.Fatalf("expected cached clone note on stdout, got:\n%s", stdout.String())
			}
		})

		t.Run("skipped push on non-git directory", func(t *testing.T) {
			t.Setenv("RELIC_HOME", t.TempDir())
			brainDir := setupLocalBrain(t, "plain-brain", false)

			target := filepath.Join(brainDir, "projects", "demo", "STATUS.md")
			writeCLIFile(t, target, "# Status\n")
			entry := &config.BrainEntry{Name: "plain-brain", LocalPath: brainDir, IsRemote: false}

			var stdout, stderr bytes.Buffer
			commitProjectChanges(entry, []string{target}, "project(demo): update status", "Saved status", true, &stdout, &stderr)
			if !strings.Contains(stderr.String(), "is not a git repository; skipping push") {
				t.Fatalf("expected non-git skip warning on stderr, got:\n%s", stderr.String())
			}
		})
	})
}

func TestResolveBrainWithOptions(t *testing.T) {
	t.Run("table-driven read-only, remote cache, and local branch override paths", func(t *testing.T) {
		t.Setenv("RELIC_HOME", t.TempDir())

		// Local git brain with a second branch containing a distinct STYLE.md rule.
		localGitBrain := setupLocalBrain(t, "branch-brain", true)
		origBranch := runTestGitOutput(t, localGitBrain, "rev-parse", "--abbrev-ref", "HEAD")
		runTestGit(t, localGitBrain, "checkout", "-b", "feature-rules")
		writeCLIFile(t, filepath.Join(localGitBrain, "STYLE.md"), "# Style\n\n- Feature branch rule.\n")
		runTestGit(t, localGitBrain, "add", "STYLE.md")
		runTestGit(t, localGitBrain, "commit", "-m", "feature style")
		runTestGit(t, localGitBrain, "checkout", origBranch)

		// Pre-populate a cached remote brain at the exact path ParseSource computes so ReadOnly succeeds offline.
		cachedParsed, err := config.ParseSource("acme/cached-brain", "")
		if err != nil {
			t.Fatalf("ParseSource: %v", err)
		}
		var stdout, stderr bytes.Buffer
		if code := run([]string{"init", cachedParsed.LocalPath}, &stdout, &stderr); code != 0 {
			t.Fatalf("init cached remote dir failed: %s", stderr.String())
		}

		cases := []struct {
			name           string
			sourceOverride string
			branchOverride string
			forceRefresh   bool
			opts           resolveOptions
			wantErrSubstr  string
			wantStyleMatch string
		}{
			{
				name:          "read-only rejects forceRefresh",
				forceRefresh:  true,
				opts:          resolveOptions{ReadOnly: true},
				wantErrSubstr: "refresh=true is not permitted in read-only mode",
			},
			{
				name:           "read-only rejects uncached remote source",
				sourceOverride: "acme/not-cached-brain",
				opts:           resolveOptions{ReadOnly: true},
				wantErrSubstr:  "not cached locally and cannot be cloned in read-only mode",
			},
			{
				name:           "read-only loads cached remote source",
				sourceOverride: "acme/cached-brain",
				opts:           resolveOptions{ReadOnly: true},
			},
			{
				name:           "read-only rejects branchOverride on local git repo",
				sourceOverride: localGitBrain,
				branchOverride: "feature-rules",
				opts:           resolveOptions{ReadOnly: true},
				wantErrSubstr:  "is not permitted in read-only mode",
			},
			{
				name:           "read-write switches local git repo to branchOverride",
				sourceOverride: localGitBrain,
				branchOverride: "feature-rules",
				opts:           resolveOptions{ReadOnly: false},
				wantStyleMatch: "Feature branch rule.",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				entry, brain, err := resolveBrainWithOptions(tc.sourceOverride, tc.branchOverride, tc.forceRefresh, tc.opts)
				if tc.wantErrSubstr != "" {
					if err == nil {
						t.Fatalf("expected error containing %q, got nil", tc.wantErrSubstr)
					}
					if !strings.Contains(err.Error(), tc.wantErrSubstr) {
						t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErrSubstr)
					}
					return
				}
				if err != nil {
					t.Fatalf("resolveBrainWithOptions unexpected error: %v", err)
				}
				if entry == nil || brain == nil {
					t.Fatalf("expected non-nil entry and brain")
				}
				if tc.wantStyleMatch != "" && !strings.Contains(brain.StyleMD, tc.wantStyleMatch) {
					t.Fatalf("expected StyleMD to contain %q, got:\n%s", tc.wantStyleMatch, brain.StyleMD)
				}
			})
		}

		// Confirm the local git repo actually switched to feature-rules.
		if cur := runTestGitOutput(t, localGitBrain, "rev-parse", "--abbrev-ref", "HEAD"); cur != "feature-rules" {
			t.Fatalf("current branch = %q, want %q", cur, "feature-rules")
		}
	})

	t.Run("active remote refresh pulls new commits from local bare repository", func(t *testing.T) {
		t.Setenv("RELIC_HOME", t.TempDir())

		remoteDir, seedDir, localClone := setupBareRemoteBrain(t)

		// Register localClone as an active remote brain pointing at the local bare remote.
		cfg := &config.Config{
			ActiveBrain: "acme/bare-brain",
			Brains: map[string]config.BrainEntry{
				"acme/bare-brain": {
					Name:      "acme/bare-brain",
					Source:    "https://github.com/acme/bare-brain",
					CloneURL:  remoteDir,
					LocalPath: localClone,
					BrainDir:  localClone,
					IsRemote:  true,
				},
			},
		}
		if err := config.Save(cfg); err != nil {
			t.Fatalf("config.Save: %v", err)
		}

		// Push a new commit to the bare remote via seedDir.
		writeCLIFile(t, filepath.Join(seedDir, "STYLE.md"), "# Style\n\n- Pulled via forceRefresh.\n")
		runTestGit(t, seedDir, "add", "STYLE.md")
		runTestGit(t, seedDir, "commit", "-m", "remote style update")
		runTestGit(t, seedDir, "push")

		entry, brain, err := resolveBrainWithOptions("", "", true, resolveOptions{})
		if err != nil {
			t.Fatalf("resolveBrainWithOptions forceRefresh failed: %v", err)
		}
		if !strings.Contains(brain.StyleMD, "Pulled via forceRefresh.") {
			t.Fatalf("expected refreshed StyleMD to contain updated rule, got:\n%s", brain.StyleMD)
		}
		if entry.LastPulledAt.IsZero() {
			t.Fatalf("expected LastPulledAt to be updated after remote refresh")
		}
	})
}
