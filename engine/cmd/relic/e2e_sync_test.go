package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/syncer"
)

var e2eBinaryPath string

func TestMain(m *testing.M) {
	tmpDir, err := os.MkdirTemp("", "relic-e2e-bin-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create temp dir for e2e binary: %v\n", err)
		os.Exit(1)
	}

	binName := "relic"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	e2eBinaryPath = filepath.Join(tmpDir, binName)

	buildCmd := exec.Command("go", "build", "-o", e2eBinaryPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		_ = os.RemoveAll(tmpDir)
		fmt.Fprintf(os.Stderr, "build relic binary for e2e tests: %v\n%s\n", err, string(out))
		os.Exit(1)
	}

	code := m.Run()
	_ = os.RemoveAll(tmpDir)
	if relicBinDir != "" {
		_ = os.RemoveAll(relicBinDir)
	}
	os.Exit(code)
}

type e2eEnv struct {
	homeDir   string
	relicHome string
	workDir   string
	binDir    string
	pathEnv   string
}

type e2eResult struct {
	exitCode int
	stdout   string
	stderr   string
}

func newE2EEnv(t *testing.T) *e2eEnv {
	t.Helper()
	root := t.TempDir()
	env := &e2eEnv{
		homeDir:   filepath.Join(root, "home"),
		relicHome: filepath.Join(root, "relic-home"),
		workDir:   filepath.Join(root, "workspace"),
		binDir:    filepath.Join(root, "bin"),
	}
	for _, dir := range []string{env.homeDir, env.relicHome, env.workDir, env.binDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	env.pathEnv = env.binDir
	if gitPath, err := exec.LookPath("git"); err == nil {
		if runtime.GOOS == "windows" {
			env.pathEnv = env.binDir + string(os.PathListSeparator) + filepath.Dir(gitPath)
		} else {
			linkPath := filepath.Join(env.binDir, "git")
			if linkErr := os.Symlink(gitPath, linkPath); linkErr != nil {
				env.pathEnv = env.binDir + string(os.PathListSeparator) + filepath.Dir(gitPath)
			}
		}
	}
	return env
}

func (e *e2eEnv) installFakeBinary(t *testing.T, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		p := filepath.Join(e.binDir, name+".cmd")
		if err := os.WriteFile(p, []byte("@echo off\r\nexit /b 0\r\n"), 0o755); err != nil {
			t.Fatalf("write fake binary %s: %v", p, err)
		}
		return p
	}
	p := filepath.Join(e.binDir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake binary %s: %v", p, err)
	}
	return p
}

func (e *e2eEnv) subprocessEnv() []string {
	skip := map[string]bool{
		"HOME":            true,
		"USERPROFILE":     true,
		"HOMEDRIVE":       true,
		"HOMEPATH":        true,
		"PATH":            true,
		"RELIC_HOME":      true,
		"XDG_CONFIG_HOME": true,
		"GIT_DIR":         true,
		"GIT_WORK_TREE":   true,
		"GIT_INDEX_FILE":  true,
	}

	base := os.Environ()
	out := make([]string, 0, len(base)+5)
	for _, kv := range base {
		key, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if skip[strings.ToUpper(key)] {
			continue
		}
		out = append(out, kv)
	}
	out = append(out,
		"HOME="+e.homeDir,
		"USERPROFILE="+e.homeDir,
		"PATH="+e.pathEnv,
		"RELIC_HOME="+e.relicHome,
		"GIT_TERMINAL_PROMPT=0",
	)
	return out
}

func (e *e2eEnv) run(t *testing.T, dir string, args ...string) e2eResult {
	t.Helper()
	if dir == "" {
		dir = e.workDir
	}
	cmd := exec.Command(e2eBinaryPath, args...)
	cmd.Dir = dir
	cmd.Env = e.subprocessEnv()

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("exec %q %v failed: %v", e2eBinaryPath, args, err)
		}
	}
	return e2eResult{
		exitCode: exitCode,
		stdout:   stdout.String(),
		stderr:   stderr.String(),
	}
}

func (e *e2eEnv) mustRun(t *testing.T, dir string, args ...string) e2eResult {
	t.Helper()
	res := e.run(t, dir, args...)
	if res.exitCode != 0 {
		t.Fatalf("relic %v exited %d (want 0)\nstdout:\n%s\nstderr:\n%s", args, res.exitCode, res.stdout, res.stderr)
	}
	return res
}

func e2eWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func e2eReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func e2eAssertExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected %s to exist: %v", path, err)
	}
}

func e2eAssertNotExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s not to exist (stat err=%v)", path, err)
	}
}

func e2eAssertFileContains(t *testing.T, path, substr string) {
	t.Helper()
	got := e2eReadFile(t, path)
	if !strings.Contains(got, substr) {
		t.Fatalf("expected %s to contain %q, got:\n%s", path, substr, got)
	}
}

func e2eAssertFileNotContains(t *testing.T, path, substr string) {
	t.Helper()
	got := e2eReadFile(t, path)
	if strings.Contains(got, substr) {
		t.Fatalf("expected %s NOT to contain %q, got:\n%s", path, substr, got)
	}
}

func e2eAssertManagedSkill(t *testing.T, skillDir string) {
	t.Helper()
	e2eAssertExists(t, filepath.Join(skillDir, "SKILL.md"))
	marker := filepath.Join(skillDir, syncer.ManagedMarkerFile)
	e2eAssertFileContains(t, marker, "managed-by: relic")
}

func e2eGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmdArgs := args
	if dir != "" {
		cmdArgs = append([]string{"-C", dir}, args...)
	}
	cmd := exec.Command("git", cmdArgs...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func e2eInitGitRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	e2eGit(t, dir, "init", "-b", "main")
	e2eGit(t, dir, "config", "user.email", "e2e@example.com")
	e2eGit(t, dir, "config", "user.name", "E2E Tester")
}

func TestE2E_SyncAndUnsync_ProjectScopeWithExclude(t *testing.T) {
	t.Parallel()

	env := newE2EEnv(t)
	brainDir := filepath.Join(t.TempDir(), "starter-e2e-brain")
	env.mustRun(t, "", "init", brainDir)
	env.mustRun(t, "", "use", brainDir)

	projectDir := filepath.Join(env.workDir, "proj-repo")
	e2eInitGitRepo(t, projectDir)
	excludePath := filepath.Join(projectDir, ".git", "info", "exclude")
	e2eWriteFile(t, excludePath, "# user-managed exclude\n*.local\n")

	// Sync with --project and --exclude.
	syncRes := env.mustRun(t, projectDir, "sync", "--project", "--exclude")
	if !strings.Contains(syncRes.stdout, "Synced brain") || !strings.Contains(syncRes.stdout, "Excluded ") {
		t.Fatalf("unexpected sync stdout:\n%s", syncRes.stdout)
	}

	// Verify instruction files on disk.
	e2eAssertFileContains(t, filepath.Join(projectDir, "AGENTS.md"), "<!-- relic:start -->")
	e2eAssertFileContains(t, filepath.Join(projectDir, "AGENTS.md"), "<!-- relic:end -->")
	e2eAssertFileContains(t, filepath.Join(projectDir, "CLAUDE.md"), "<!-- relic:start -->")
	e2eAssertFileContains(t, filepath.Join(projectDir, ".cursor", "rules", "relic.mdc"), "alwaysApply: true")

	// Verify managed skill directories across all project agent roots.
	for _, root := range []string{
		filepath.Join(projectDir, ".agents", "skills"),
		filepath.Join(projectDir, ".claude", "skills"),
		filepath.Join(projectDir, ".cursor", "skills"),
	} {
		e2eAssertManagedSkill(t, filepath.Join(root, "no-comments"))
	}

	// Verify .git/info/exclude contains Relic block and preserves user entry.
	e2eAssertFileContains(t, excludePath, "*.local")
	e2eAssertFileContains(t, excludePath, "# relic:start")
	e2eAssertFileContains(t, excludePath, "AGENTS.md")
	e2eAssertFileContains(t, excludePath, "CLAUDE.md")
	e2eAssertFileContains(t, excludePath, ".cursor/rules/relic.mdc")
	e2eAssertFileContains(t, excludePath, ".agents/skills/no-comments/")
	e2eAssertFileContains(t, excludePath, "# relic:end")

	// Unsync with --project.
	unsyncRes := env.mustRun(t, projectDir, "unsync", "--project")
	if !strings.Contains(unsyncRes.stdout, "Unsynced Relic (scope: project):") ||
		!strings.Contains(unsyncRes.stdout, "cleaned Relic entries from .git/info/exclude") {
		t.Fatalf("unexpected unsync stdout:\n%s", unsyncRes.stdout)
	}

	// Verify all Relic-managed files and skill dirs are removed on disk.
	e2eAssertNotExists(t, filepath.Join(projectDir, "AGENTS.md"))
	e2eAssertNotExists(t, filepath.Join(projectDir, "CLAUDE.md"))
	e2eAssertNotExists(t, filepath.Join(projectDir, ".cursor", "rules", "relic.mdc"))
	for _, root := range []string{
		filepath.Join(projectDir, ".agents", "skills"),
		filepath.Join(projectDir, ".claude", "skills"),
		filepath.Join(projectDir, ".cursor", "skills"),
	} {
		e2eAssertNotExists(t, filepath.Join(root, "no-comments"))
	}

	// Verify .git/info/exclude cleaned Relic entries while preserving user entries.
	e2eAssertFileContains(t, excludePath, "*.local")
	e2eAssertFileNotContains(t, excludePath, "# relic:start")
	e2eAssertFileNotContains(t, excludePath, "AGENTS.md")

	// Second unsync is a clean no-op with exit code 0.
	noopRes := env.mustRun(t, projectDir, "unsync", "--project")
	if !strings.Contains(noopRes.stdout, "No Relic-managed files or skills found to remove.") {
		t.Fatalf("expected no-op unsync message, got:\n%s", noopRes.stdout)
	}
}

func TestE2E_SyncAndUnsync_GlobalScope(t *testing.T) {
	t.Parallel()

	for _, flag := range []string{"--global", "-g"} {
		flag := flag
		t.Run("flag_"+strings.TrimLeft(flag, "-"), func(t *testing.T) {
			t.Parallel()

			env := newE2EEnv(t)
			brainDir := filepath.Join(t.TempDir(), "global-brain")
			e2eWriteFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Global E2E Brain\n")
			e2eWriteFile(t, filepath.Join(brainDir, "skills", "global-skill", "SKILL.md"), "---\nname: global-skill\ndescription: Global test skill.\n---\n\n# Global Skill\n")
			env.mustRun(t, "", "use", brainDir)

			// Place an unrelated user file inside ~/.claude to ensure unsync preserves it.
			userSettings := filepath.Join(env.homeDir, ".claude", "settings.json")
			e2eWriteFile(t, userSettings, `{"theme":"dark"}`+"\n")

			syncRes := env.mustRun(t, env.workDir, "sync", flag, "--agents", "all")
			if !strings.Contains(syncRes.stdout, "scope: global") {
				t.Fatalf("expected global scope in stdout:\n%s", syncRes.stdout)
			}

			// Verify nothing was written to workDir.
			e2eAssertNotExists(t, filepath.Join(env.workDir, "AGENTS.md"))
			e2eAssertNotExists(t, filepath.Join(env.workDir, "CLAUDE.md"))

			// Verify global instruction files inside isolated HOME.
			globalInstrFiles := []string{
				filepath.Join(env.homeDir, ".codex", "AGENTS.md"),
				filepath.Join(env.homeDir, ".claude", "CLAUDE.md"),
				filepath.Join(env.homeDir, ".gemini", "GEMINI.md"),
			}
			for _, f := range globalInstrFiles {
				e2eAssertFileContains(t, f, "Global E2E Brain")
				e2eAssertFileContains(t, f, "<!-- relic:start -->")
			}

			// Verify global skill directories with .relic-managed markers.
			globalSkillDirs := []string{
				filepath.Join(env.homeDir, ".agents", "skills", "global-skill"),
				filepath.Join(env.homeDir, ".claude", "skills", "global-skill"),
				filepath.Join(env.homeDir, ".cursor", "skills", "global-skill"),
				filepath.Join(env.homeDir, ".gemini", "config", "skills", "global-skill"),
			}
			for _, d := range globalSkillDirs {
				e2eAssertManagedSkill(t, d)
			}

			// Unsync with the same global flag (--global or -g).
			unsyncRes := env.mustRun(t, env.workDir, "unsync", flag)
			if !strings.Contains(unsyncRes.stdout, "Unsynced Relic (scope: global):") {
				t.Fatalf("unexpected global unsync stdout:\n%s", unsyncRes.stdout)
			}

			for _, f := range globalInstrFiles {
				e2eAssertNotExists(t, f)
			}
			for _, d := range globalSkillDirs {
				e2eAssertNotExists(t, d)
			}
			// User file must remain intact.
			e2eAssertFileContains(t, userSettings, `"theme":"dark"`)
		})
	}
}

func TestE2E_SyncAndUnsync_AgentsFilter(t *testing.T) {
	t.Parallel()

	env := newE2EEnv(t)
	brainDir := filepath.Join(t.TempDir(), "agents-brain")
	e2eWriteFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Agent Filter Brain\n")
	e2eWriteFile(t, filepath.Join(brainDir, "skills", "sample", "SKILL.md"), "---\nname: sample\ndescription: Sample.\n---\n\n# Sample\n")
	env.mustRun(t, "", "use", brainDir)

	projectDir := filepath.Join(env.workDir, "agent-filter-proj")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Sync only claude and cursor using space-separated --agents.
	env.mustRun(t, projectDir, "sync", "--project", "--agents", "claude,cursor")
	e2eAssertExists(t, filepath.Join(projectDir, "CLAUDE.md"))
	e2eAssertExists(t, filepath.Join(projectDir, ".cursor", "rules", "relic.mdc"))
	e2eAssertManagedSkill(t, filepath.Join(projectDir, ".claude", "skills", "sample"))
	e2eAssertManagedSkill(t, filepath.Join(projectDir, ".cursor", "skills", "sample"))
	e2eAssertNotExists(t, filepath.Join(projectDir, "AGENTS.md"))
	e2eAssertNotExists(t, filepath.Join(projectDir, ".agents", "skills", "sample"))

	// Unsync using --agents=claude,cursor.
	env.mustRun(t, projectDir, "unsync", "--project", "--agents=claude,cursor")
	e2eAssertNotExists(t, filepath.Join(projectDir, "CLAUDE.md"))
	e2eAssertNotExists(t, filepath.Join(projectDir, ".cursor", "rules", "relic.mdc"))
	e2eAssertNotExists(t, filepath.Join(projectDir, ".claude", "skills", "sample"))
	e2eAssertNotExists(t, filepath.Join(projectDir, ".cursor", "skills", "sample"))

	// Sync using --agents=gemini (alias for antigravity) in global scope.
	env.mustRun(t, projectDir, "sync", "--global", "--agents=gemini")
	e2eAssertFileContains(t, filepath.Join(env.homeDir, ".gemini", "GEMINI.md"), "Agent Filter Brain")
	e2eAssertManagedSkill(t, filepath.Join(env.homeDir, ".gemini", "config", "skills", "sample"))
	e2eAssertNotExists(t, filepath.Join(env.homeDir, ".claude", "CLAUDE.md"))
	e2eAssertNotExists(t, filepath.Join(env.homeDir, ".codex", "AGENTS.md"))

	env.mustRun(t, projectDir, "unsync", "--global", "--agents", "gemini")
	e2eAssertNotExists(t, filepath.Join(env.homeDir, ".gemini", "GEMINI.md"))
	e2eAssertNotExists(t, filepath.Join(env.homeDir, ".gemini", "config", "skills", "sample"))
}

func TestE2E_Sync_ProfileProjectNameAndNoProjectMemory(t *testing.T) {
	t.Parallel()

	env := newE2EEnv(t)
	brainDir := filepath.Join(t.TempDir(), "profile-proj-brain")
	e2eWriteFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Profile Brain\n")
	e2eWriteFile(t, filepath.Join(brainDir, "skills", "go-style", "SKILL.md"), "---\nname: go-style\ndescription: Go coding.\nprofiles:\n  - coding\n---\n\n# Go Style\n")
	e2eWriteFile(t, filepath.Join(brainDir, "skills", "docs-tone", "SKILL.md"), "---\nname: docs-tone\ndescription: Docs writing.\nprofiles:\n  - writing\n---\n\n# Docs Tone\n")
	e2eWriteFile(t, filepath.Join(brainDir, "projects", "custom-alpha", "STATUS.md"), "# Status\n\n- Goal: Ship Alpha Custom Context\n")
	e2eWriteFile(t, filepath.Join(brainDir, "projects", "auto-repo", "STATUS.md"), "# Status\n\n- Goal: Auto Matched Repo Context\n")
	env.mustRun(t, "", "use", brainDir)

	// 1. Test --profile coding + --project-name custom-alpha.
	proj1 := filepath.Join(env.workDir, "proj-one")
	if err := os.MkdirAll(proj1, 0o755); err != nil {
		t.Fatal(err)
	}
	env.mustRun(t, proj1, "sync", "--project", "--agents=codex", "--profile", "coding", "--project-name", "custom-alpha")
	e2eAssertManagedSkill(t, filepath.Join(proj1, ".agents", "skills", "go-style"))
	e2eAssertNotExists(t, filepath.Join(proj1, ".agents", "skills", "docs-tone"))
	e2eAssertFileContains(t, filepath.Join(proj1, "AGENTS.md"), "Ship Alpha Custom Context")

	// 2. Test --profile=writing + --project-name=custom-alpha (= syntax).
	proj2 := filepath.Join(env.workDir, "proj-two")
	if err := os.MkdirAll(proj2, 0o755); err != nil {
		t.Fatal(err)
	}
	env.mustRun(t, proj2, "sync", "--project", "--agents=codex", "--profile=writing", "--project-name=custom-alpha")
	e2eAssertManagedSkill(t, filepath.Join(proj2, ".agents", "skills", "docs-tone"))
	e2eAssertNotExists(t, filepath.Join(proj2, ".agents", "skills", "go-style"))
	e2eAssertFileContains(t, filepath.Join(proj2, "AGENTS.md"), "Ship Alpha Custom Context")

	// 3. Test auto-matched project context vs --no-project-memory.
	proj3 := filepath.Join(env.workDir, "auto-repo")
	if err := os.MkdirAll(proj3, 0o755); err != nil {
		t.Fatal(err)
	}
	env.mustRun(t, proj3, "sync", "--project", "--agents=codex")
	e2eAssertFileContains(t, filepath.Join(proj3, "AGENTS.md"), "Auto Matched Repo Context")

	env.mustRun(t, proj3, "sync", "--project", "--agents=codex", "--no-project-memory")
	e2eAssertFileNotContains(t, filepath.Join(proj3, "AGENTS.md"), "Auto Matched Repo Context")
}

func TestE2E_Sync_ConflictPreservationForceAndAllowScripts(t *testing.T) {
	t.Parallel()

	env := newE2EEnv(t)
	brainDir := filepath.Join(t.TempDir(), "scripts-brain")
	e2eWriteFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Scripted Brain\n")
	e2eWriteFile(t, filepath.Join(brainDir, "skills", "custom", "SKILL.md"), "---\nname: custom\ndescription: Custom skill.\n---\n\n# Relic Custom Content\n")
	e2eWriteFile(t, filepath.Join(brainDir, "skills", "custom", "scripts", "setup.sh"), "#!/bin/sh\necho hello\n")
	env.mustRun(t, "", "use", brainDir)

	projectDir := filepath.Join(env.workDir, "conflict-proj")
	unmanagedSkill := filepath.Join(projectDir, ".claude", "skills", "custom", "SKILL.md")
	e2eWriteFile(t, unmanagedSkill, "# Hand-Written User Skill\n")

	// First sync without --force or --allow-scripts: preserves unmanaged dir and skips script.
	res := env.mustRun(t, projectDir, "sync", "--project", "--agents", "claude,codex")
	if !strings.Contains(res.stderr, "not managed by Relic") {
		t.Fatalf("expected unmanaged skill warning on stderr:\n%s", res.stderr)
	}
	if !strings.Contains(res.stderr, "skipped script/executable file(s)") || !strings.Contains(res.stderr, "custom/scripts/") {
		t.Fatalf("expected skipped script warning on stderr:\n%s", res.stderr)
	}
	e2eAssertFileContains(t, unmanagedSkill, "# Hand-Written User Skill")
	e2eAssertNotExists(t, filepath.Join(projectDir, ".claude", "skills", "custom", syncer.ManagedMarkerFile))
	e2eAssertManagedSkill(t, filepath.Join(projectDir, ".agents", "skills", "custom"))
	e2eAssertNotExists(t, filepath.Join(projectDir, ".agents", "skills", "custom", "scripts", "setup.sh"))

	// Sync with --force and --allow-scripts: overwrites unmanaged dir and copies script.
	forceRes := env.mustRun(t, projectDir, "sync", "--project", "--agents", "claude,codex", "--force", "--allow-scripts")
	if strings.Contains(forceRes.stderr, "skipped script/executable file(s)") {
		t.Fatalf("did not expect skipped script warning with --allow-scripts:\n%s", forceRes.stderr)
	}
	e2eAssertFileContains(t, unmanagedSkill, "# Relic Custom Content")
	e2eAssertManagedSkill(t, filepath.Join(projectDir, ".claude", "skills", "custom"))
	e2eAssertFileContains(t, filepath.Join(projectDir, ".claude", "skills", "custom", "scripts", "setup.sh"), "echo hello")
	e2eAssertFileContains(t, filepath.Join(projectDir, ".agents", "skills", "custom", "scripts", "setup.sh"), "echo hello")
}

func TestE2E_Unsync_HybridBlocksAndPreservation(t *testing.T) {
	t.Parallel()

	env := newE2EEnv(t)
	brainDir := filepath.Join(t.TempDir(), "hybrid-brain")
	e2eWriteFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Relic Managed Rules\n")
	e2eWriteFile(t, filepath.Join(brainDir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
	e2eWriteFile(t, filepath.Join(brainDir, "skills", "beta", "SKILL.md"), "---\nname: beta\ndescription: Beta.\n---\n\n# Beta\n")
	env.mustRun(t, "", "use", brainDir)

	projectDir := filepath.Join(env.workDir, "hybrid-proj")
	e2eInitGitRepo(t, projectDir)

	// Pre-populate AGENTS.md with user-authored content before syncing.
	agentsMD := filepath.Join(projectDir, "AGENTS.md")
	e2eWriteFile(t, agentsMD, "# Project Local Instructions\n\nKeep this user section.\n")

	env.mustRun(t, projectDir, "sync", "--project", "--agents", "all", "--exclude")

	// Confirm hybrid AGENTS.md contains both user content and Relic block.
	e2eAssertFileContains(t, agentsMD, "Keep this user section.")
	e2eAssertFileContains(t, agentsMD, "<!-- relic:start -->")
	e2eAssertFileContains(t, agentsMD, "Relic Managed Rules")

	// Manually edit .cursor/rules/relic.mdc so its SHA-256 no longer matches sync-state.json.
	cursorRule := filepath.Join(projectDir, ".cursor", "rules", "relic.mdc")
	e2eWriteFile(t, cursorRule, e2eReadFile(t, cursorRule)+"\n# User hand-edit\n")

	// Strip .relic-managed from one synced skill directory so unsync treats it as unmanaged.
	unmanagedBeta := filepath.Join(projectDir, ".claude", "skills", "beta")
	if err := os.Remove(filepath.Join(unmanagedBeta, syncer.ManagedMarkerFile)); err != nil {
		t.Fatalf("remove marker: %v", err)
	}

	// Run unsync.
	res := env.mustRun(t, projectDir, "unsync", "--project")
	if !strings.Contains(res.stdout, "cleaned "+agentsMD) && !strings.Contains(res.stdout, "cleaned ") {
		t.Fatalf("expected cleaned hybrid AGENTS.md in stdout:\n%s", res.stdout)
	}
	if !strings.Contains(res.stderr, "preserved modified instruction file(s):") {
		t.Fatalf("expected modified instruction file warning on stderr:\n%s", res.stderr)
	}
	if !strings.Contains(res.stderr, "preserved unmanaged skill directorie(s):") {
		t.Fatalf("expected unmanaged skill dir warning on stderr:\n%s", res.stderr)
	}

	// Hybrid AGENTS.md exists, keeps user text, and has Relic block removed.
	e2eAssertFileContains(t, agentsMD, "Keep this user section.")
	e2eAssertFileNotContains(t, agentsMD, "<!-- relic:start -->")
	e2eAssertFileNotContains(t, agentsMD, "Relic Managed Rules")

	// Purely Relic-managed CLAUDE.md is completely deleted.
	e2eAssertNotExists(t, filepath.Join(projectDir, "CLAUDE.md"))

	// Hand-edited relic.mdc is preserved untouched.
	e2eAssertFileContains(t, cursorRule, "# User hand-edit")

	// Managed skills removed; unmanaged beta preserved.
	e2eAssertNotExists(t, filepath.Join(projectDir, ".claude", "skills", "alpha"))
	e2eAssertNotExists(t, filepath.Join(projectDir, ".agents", "skills", "beta"))
	e2eAssertExists(t, filepath.Join(unmanagedBeta, "SKILL.md"))
}

func TestE2E_Sync_SourceBranchAndRefresh(t *testing.T) {
	t.Parallel()

	t.Run("local_source_and_branch", func(t *testing.T) {
		t.Parallel()

		env := newE2EEnv(t)
		localRepo := filepath.Join(t.TempDir(), "local-brain-repo")
		e2eInitGitRepo(t, localRepo)
		e2eWriteFile(t, filepath.Join(localRepo, "AGENTS.md"), "# Main Branch Brain\n")
		e2eWriteFile(t, filepath.Join(localRepo, "skills", "base", "SKILL.md"), "---\nname: base\ndescription: Base.\n---\n\n# Base\n")
		e2eGit(t, localRepo, "add", ".")
		e2eGit(t, localRepo, "commit", "-m", "main branch")

		e2eGit(t, localRepo, "switch", "-c", "feature-x")
		e2eWriteFile(t, filepath.Join(localRepo, "AGENTS.md"), "# Feature X Branch Brain\n")
		e2eGit(t, localRepo, "add", "AGENTS.md")
		e2eGit(t, localRepo, "commit", "-m", "feature-x branch")
		e2eGit(t, localRepo, "switch", "main")

		projectDir := filepath.Join(env.workDir, "branch-proj")
		if err := os.MkdirAll(projectDir, 0o755); err != nil {
			t.Fatal(err)
		}

		// Sync using --source and --branch without prior `relic use`.
		env.mustRun(t, projectDir, "sync", "--project", "--agents=codex", "--source", localRepo, "--branch", "feature-x")
		e2eAssertFileContains(t, filepath.Join(projectDir, "AGENTS.md"), "Feature X Branch Brain")

		// Sync back to main using --source=... and -b=main.
		env.mustRun(t, projectDir, "sync", "--project", "--agents=codex", "--source="+localRepo, "-b=main")
		e2eAssertFileContains(t, filepath.Join(projectDir, "AGENTS.md"), "Main Branch Brain")
		e2eAssertFileNotContains(t, filepath.Join(projectDir, "AGENTS.md"), "Feature X Branch Brain")
	})

	t.Run("refresh_cached_remote_from_local_bare_repo", func(t *testing.T) {
		t.Parallel()

		env := newE2EEnv(t)

		// Create a local bare repository to act as the upstream remote with zero network access.
		bareRemote := filepath.Join(t.TempDir(), "remote-brain.git")
		e2eGit(t, "", "init", "--bare", bareRemote)

		seedDir := filepath.Join(t.TempDir(), "seed-brain")
		e2eGit(t, "", "clone", bareRemote, seedDir)
		e2eGit(t, seedDir, "config", "user.email", "e2e@example.com")
		e2eGit(t, seedDir, "config", "user.name", "E2E Tester")
		e2eWriteFile(t, filepath.Join(seedDir, "AGENTS.md"), "# Remote Version 1\n")
		e2eWriteFile(t, filepath.Join(seedDir, "skills", "netless", "SKILL.md"), "---\nname: netless\ndescription: Offline.\n---\n\n# Netless\n")
		e2eGit(t, seedDir, "add", ".")
		e2eGit(t, seedDir, "commit", "-m", "v1")
		e2eGit(t, seedDir, "push", "-u", "origin", "HEAD")

		// Clone into RELIC_HOME cache and register as a pinned remote brain in config.json.
		cachedBrain := filepath.Join(env.relicHome, "brains", "octocat", "e2e-remote")
		e2eGit(t, "", "clone", bareRemote, cachedBrain)

		cfg := config.Config{
			ActiveBrain: "octocat/e2e-remote",
			Brains: map[string]config.BrainEntry{
				"octocat/e2e-remote": {
					Name:      "octocat/e2e-remote",
					Source:    "https://github.com/octocat/e2e-remote",
					CloneURL:  bareRemote,
					LocalPath: cachedBrain,
					BrainDir:  cachedBrain,
					IsRemote:  true,
				},
			},
		}
		cfgBytes, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			t.Fatalf("marshal config: %v", err)
		}
		e2eWriteFile(t, filepath.Join(env.relicHome, "config.json"), string(cfgBytes)+"\n")

		// Push a new upstream commit after pinning.
		e2eWriteFile(t, filepath.Join(seedDir, "AGENTS.md"), "# Remote Version 2 Refreshed\n")
		e2eGit(t, seedDir, "add", "AGENTS.md")
		e2eGit(t, seedDir, "commit", "-m", "v2")
		e2eGit(t, seedDir, "push")

		projectDir := filepath.Join(env.workDir, "refresh-proj")
		if err := os.MkdirAll(projectDir, 0o755); err != nil {
			t.Fatal(err)
		}

		// Without --refresh, sync stays pinned at v1.
		env.mustRun(t, projectDir, "sync", "--project", "--agents=codex")
		e2eAssertFileContains(t, filepath.Join(projectDir, "AGENTS.md"), "Remote Version 1")
		e2eAssertFileNotContains(t, filepath.Join(projectDir, "AGENTS.md"), "Remote Version 2 Refreshed")

		// With --refresh, sync fetches and fast-forwards to v2.
		env.mustRun(t, projectDir, "sync", "--project", "--agents=codex", "--refresh")
		e2eAssertFileContains(t, filepath.Join(projectDir, "AGENTS.md"), "Remote Version 2 Refreshed")
	})
}

func TestE2E_DryRunHelpAndErrorExitCodes(t *testing.T) {
	t.Parallel()

	t.Run("dry_run_sync_and_unsync_leave_disk_untouched", func(t *testing.T) {
		t.Parallel()

		env := newE2EEnv(t)
		brainDir := filepath.Join(t.TempDir(), "dryrun-brain")
		e2eWriteFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Dry Run Brain\n")
		e2eWriteFile(t, filepath.Join(brainDir, "skills", "demo", "SKILL.md"), "---\nname: demo\ndescription: Demo.\n---\n\n# Demo\n")
		env.mustRun(t, "", "use", brainDir)

		projectDir := filepath.Join(env.workDir, "dryrun-proj")
		e2eInitGitRepo(t, projectDir)
		excludePath := filepath.Join(projectDir, ".git", "info", "exclude")
		origExclude := e2eReadFile(t, excludePath)

		// Dry-run sync with --exclude.
		syncDry := env.mustRun(t, projectDir, "sync", "--project", "--exclude", "--dry-run")
		if !strings.Contains(syncDry.stdout, "Dry-run sync plan") || !strings.Contains(syncDry.stdout, "Would exclude") {
			t.Fatalf("unexpected sync --dry-run stdout:\n%s", syncDry.stdout)
		}
		e2eAssertNotExists(t, filepath.Join(projectDir, "AGENTS.md"))
		e2eAssertNotExists(t, filepath.Join(projectDir, "CLAUDE.md"))
		e2eAssertNotExists(t, filepath.Join(projectDir, ".cursor", "rules", "relic.mdc"))
		e2eAssertNotExists(t, filepath.Join(projectDir, ".agents", "skills", "demo"))
		if gotExclude := e2eReadFile(t, excludePath); gotExclude != origExclude {
			t.Fatalf("sync --dry-run mutated .git/info/exclude:\n%s", gotExclude)
		}

		// Perform a real sync, then run unsync --dry-run and confirm nothing is removed.
		env.mustRun(t, projectDir, "sync", "--project", "--exclude")
		syncedExclude := e2eReadFile(t, excludePath)

		unsyncDry := env.mustRun(t, projectDir, "unsync", "--project", "--dry-run")
		if !strings.Contains(unsyncDry.stdout, "Dry-run unsync plan") || !strings.Contains(unsyncDry.stdout, "clean Relic entries") {
			t.Fatalf("unexpected unsync --dry-run stdout:\n%s", unsyncDry.stdout)
		}
		e2eAssertExists(t, filepath.Join(projectDir, "AGENTS.md"))
		e2eAssertExists(t, filepath.Join(projectDir, "CLAUDE.md"))
		e2eAssertExists(t, filepath.Join(projectDir, ".cursor", "rules", "relic.mdc"))
		e2eAssertManagedSkill(t, filepath.Join(projectDir, ".agents", "skills", "demo"))
		if gotExclude := e2eReadFile(t, excludePath); gotExclude != syncedExclude {
			t.Fatalf("unsync --dry-run mutated .git/info/exclude:\n%s", gotExclude)
		}
	})

	t.Run("help_flags_exit_0", func(t *testing.T) {
		t.Parallel()

		env := newE2EEnv(t)
		cases := []struct {
			args     []string
			wantText string
		}{
			{args: []string{"sync", "--help"}, wantText: "Usage: relic sync"},
			{args: []string{"sync", "-h"}, wantText: "Usage: relic sync"},
			{args: []string{"unsync", "--help"}, wantText: "Usage: relic unsync"},
			{args: []string{"unsync", "-h"}, wantText: "Usage: relic unsync"},
		}
		for _, tc := range cases {
			res := env.mustRun(t, "", tc.args...)
			if !strings.Contains(res.stdout, tc.wantText) {
				t.Fatalf("relic %v stdout missing %q:\n%s", tc.args, tc.wantText, res.stdout)
			}
		}
	})

	t.Run("invalid_flags_exit_2", func(t *testing.T) {
		t.Parallel()

		env := newE2EEnv(t)
		invalidArgCases := [][]string{
			{"sync", "--unknown-flag"},
			{"sync", "unexpected-positional"},
			{"sync", "--agents", "bogus-agent"},
			{"sync", "--agents"},
			{"sync", "--agents="},
			{"sync", "--profile"},
			{"sync", "--profile="},
			{"sync", "--project-name"},
			{"sync", "--project-name="},
			{"sync", "--source"},
			{"sync", "--source="},
			{"sync", "--branch"},
			{"sync", "-b"},
			{"sync", "--branch="},
			{"unsync", "--unknown-flag"},
			{"unsync", "unexpected-positional"},
			{"unsync", "--agents", "bogus-agent"},
			{"unsync", "--agents"},
			{"unsync", "--agents="},
		}
		for _, args := range invalidArgCases {
			res := env.run(t, "", args...)
			if res.exitCode != 2 {
				t.Fatalf("relic %v exited %d, want 2 (stdout=%q stderr=%q)", args, res.exitCode, res.stdout, res.stderr)
			}
			if !strings.Contains(res.stderr, "error:") {
				t.Fatalf("relic %v stderr missing error message: %q", args, res.stderr)
			}
		}
	})

	t.Run("runtime_errors_exit_1", func(t *testing.T) {
		t.Parallel()

		env := newE2EEnv(t)

		// Missing active brain in fresh RELIC_HOME -> exit 1.
		noBrainRes := env.run(t, "", "sync", "--project")
		if noBrainRes.exitCode != 1 {
			t.Fatalf("sync without active brain exited %d, want 1 (stderr=%q)", noBrainRes.exitCode, noBrainRes.stderr)
		}
		if !strings.Contains(noBrainRes.stderr, "no active brain") {
			t.Fatalf("expected 'no active brain' in stderr, got: %q", noBrainRes.stderr)
		}

		// Nonexistent --source path -> exit 1.
		missingSrc := filepath.Join(t.TempDir(), "does-not-exist")
		badSrcRes := env.run(t, "", "sync", "--project", "--source", missingSrc)
		if badSrcRes.exitCode != 1 {
			t.Fatalf("sync with missing --source exited %d, want 1 (stderr=%q)", badSrcRes.exitCode, badSrcRes.stderr)
		}

		// Invalid --project-name slug -> exit 1.
		brainDir := filepath.Join(t.TempDir(), "err-brain")
		env.mustRun(t, "", "init", brainDir)
		env.mustRun(t, "", "use", brainDir)
		badProjRes := env.run(t, "", "sync", "--project", "--project-name", "../escape")
		if badProjRes.exitCode != 1 {
			t.Fatalf("sync with invalid --project-name exited %d, want 1 (stderr=%q)", badProjRes.exitCode, badProjRes.stderr)
		}
	})
}

func TestE2E_Sync_AutoDetectAgents(t *testing.T) {
	t.Parallel()

	setupBrain := func(t *testing.T, env *e2eEnv) {
		t.Helper()
		brainDir := filepath.Join(t.TempDir(), "autodetect-brain")
		e2eWriteFile(t, filepath.Join(brainDir, "AGENTS.md"), "# AutoDetect Brain\n")
		e2eWriteFile(t, filepath.Join(brainDir, "skills", "sample", "SKILL.md"), "---\nname: sample\ndescription: Sample.\n---\n\n# Sample\n")
		env.mustRun(t, "", "use", brainDir)
	}

	t.Run("home_dir_detection_dry_run_override_and_unsync_after_uninstall", func(t *testing.T) {
		t.Parallel()

		env := newE2EEnv(t)
		setupBrain(t, env)

		// Install only ~/.claude in isolated HOME.
		claudeHome := filepath.Join(env.homeDir, ".claude")
		if err := os.MkdirAll(claudeHome, 0o755); err != nil {
			t.Fatal(err)
		}

		projectDir := filepath.Join(env.workDir, "proj-home-detect")
		if err := os.MkdirAll(projectDir, 0o755); err != nil {
			t.Fatal(err)
		}

		// Dry-run reports auto-detected claude without writing files.
		dryRes := env.mustRun(t, projectDir, "sync", "--project", "--dry-run")
		if !strings.Contains(dryRes.stdout, "agents: claude (auto-detected)") {
			t.Fatalf("expected auto-detected claude in dry-run stdout:\n%s", dryRes.stdout)
		}
		e2eAssertNotExists(t, filepath.Join(projectDir, "CLAUDE.md"))

		// Real sync writes only Claude targets.
		syncRes := env.mustRun(t, projectDir, "sync", "--project")
		if !strings.Contains(syncRes.stdout, "agents: claude (auto-detected)") {
			t.Fatalf("expected auto-detected claude in sync stdout:\n%s", syncRes.stdout)
		}
		e2eAssertExists(t, filepath.Join(projectDir, "CLAUDE.md"))
		e2eAssertManagedSkill(t, filepath.Join(projectDir, ".claude", "skills", "sample"))
		e2eAssertNotExists(t, filepath.Join(projectDir, "AGENTS.md"))
		e2eAssertNotExists(t, filepath.Join(projectDir, ".cursor", "rules", "relic.mdc"))

		// Explicit --agents all overrides auto-detection.
		allRes := env.mustRun(t, projectDir, "sync", "--project", "--agents", "all")
		if !strings.Contains(allRes.stdout, "agents: claude, cursor, codex, antigravity)") {
			t.Fatalf("expected explicit all agents in stdout:\n%s", allRes.stdout)
		}
		e2eAssertExists(t, filepath.Join(projectDir, "AGENTS.md"))
		e2eAssertExists(t, filepath.Join(projectDir, ".cursor", "rules", "relic.mdc"))

		// Remove ~/.claude (simulate uninstall) and confirm unsync still cleans everything.
		if err := os.RemoveAll(claudeHome); err != nil {
			t.Fatal(err)
		}
		env.mustRun(t, projectDir, "unsync", "--project")
		e2eAssertNotExists(t, filepath.Join(projectDir, "CLAUDE.md"))
		e2eAssertNotExists(t, filepath.Join(projectDir, "AGENTS.md"))
		e2eAssertNotExists(t, filepath.Join(projectDir, ".cursor", "rules", "relic.mdc"))
		e2eAssertNotExists(t, filepath.Join(projectDir, ".claude", "skills", "sample"))
	})

	t.Run("path_binary_and_project_marker_detection", func(t *testing.T) {
		t.Parallel()

		env := newE2EEnv(t)
		setupBrain(t, env)
		env.installFakeBinary(t, "codex")

		projectDir := filepath.Join(env.workDir, "proj-path-marker")
		if err := os.MkdirAll(filepath.Join(projectDir, ".cursor"), 0o755); err != nil {
			t.Fatal(err)
		}

		res := env.mustRun(t, projectDir, "sync", "--project")
		if !strings.Contains(res.stdout, "agents: cursor, codex (auto-detected)") {
			t.Fatalf("expected cursor, codex auto-detected in stdout:\n%s", res.stdout)
		}
		e2eAssertExists(t, filepath.Join(projectDir, ".cursor", "rules", "relic.mdc"))
		e2eAssertExists(t, filepath.Join(projectDir, "AGENTS.md"))
		e2eAssertNotExists(t, filepath.Join(projectDir, "CLAUDE.md"))
	})

	t.Run("empty_environment_falls_back_to_all_agents", func(t *testing.T) {
		t.Parallel()

		env := newE2EEnv(t)
		setupBrain(t, env)

		projectDir := filepath.Join(env.workDir, "proj-fallback")
		if err := os.MkdirAll(projectDir, 0o755); err != nil {
			t.Fatal(err)
		}

		res := env.mustRun(t, projectDir, "sync", "--project")
		if !strings.Contains(res.stdout, "agents: claude, cursor, codex, antigravity (no agents detected; fallback to all)") {
			t.Fatalf("expected fallback notice in stdout:\n%s", res.stdout)
		}
		e2eAssertExists(t, filepath.Join(projectDir, "CLAUDE.md"))
		e2eAssertExists(t, filepath.Join(projectDir, "AGENTS.md"))
		e2eAssertExists(t, filepath.Join(projectDir, ".cursor", "rules", "relic.mdc"))
	})

	t.Run("handoff_sync_uses_auto_detection", func(t *testing.T) {
		t.Parallel()

		env := newE2EEnv(t)
		setupBrain(t, env)
		if err := os.MkdirAll(filepath.Join(env.homeDir, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}

		projectDir := filepath.Join(env.workDir, "proj-handoff")
		e2eInitGitRepo(t, projectDir)

		env.mustRun(t, projectDir, "handoff", "save", "--goal", "Ship auto-detect", "--sync")
		e2eAssertFileContains(t, filepath.Join(projectDir, "CLAUDE.md"), "Ship auto-detect")
		e2eAssertNotExists(t, filepath.Join(projectDir, "AGENTS.md"))
		e2eAssertNotExists(t, filepath.Join(projectDir, ".cursor", "rules", "relic.mdc"))
	})
}
