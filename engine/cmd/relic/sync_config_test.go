package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/syncer"
)

func TestParseSyncArgs_ExplicitTrackingAndNegation(t *testing.T) {
	cli, err := parseSyncArgs([]string{})
	if err != nil {
		t.Fatalf("parseSyncArgs empty failed: %v", err)
	}
	if cli.Scope != nil || cli.Agents != nil || cli.Profile != nil || cli.ProjectName != nil ||
		cli.Exclude != nil || cli.NoProjectMemory != nil || cli.Source != nil || cli.Branch != nil {
		t.Fatalf("expected all optional CLI pointers to be nil when unset, got %+v", cli)
	}

	cli, err = parseSyncArgs([]string{
		"--global",
		"--agents", "claude,codex",
		"--profile", "ui",
		"--project-name", "my-app",
		"--exclude=false",
		"--project-memory",
		"--config", "/tmp/custom.json",
		"--source", "NCG77/relic",
		"--branch", "work",
		"--dry-run",
	})
	if err != nil {
		t.Fatalf("parseSyncArgs full failed: %v", err)
	}
	if cli.Scope == nil || *cli.Scope != syncer.ScopeGlobal {
		t.Fatalf("Scope = %v, want global", cli.Scope)
	}
	if cli.Agents == nil || !slices.Equal(*cli.Agents, []syncer.Agent{syncer.AgentClaude, syncer.AgentCodex}) {
		t.Fatalf("Agents = %v, want [claude codex]", cli.Agents)
	}
	if cli.Exclude == nil || *cli.Exclude {
		t.Fatalf("Exclude = %v, want false", cli.Exclude)
	}
	if cli.NoProjectMemory == nil || *cli.NoProjectMemory {
		t.Fatalf("NoProjectMemory = %v, want false (--project-memory)", cli.NoProjectMemory)
	}
	if cli.ConfigPath != "/tmp/custom.json" {
		t.Fatalf("ConfigPath = %q, want /tmp/custom.json", cli.ConfigPath)
	}

	cliNoExclude, err := parseSyncArgs([]string{"--no-exclude"})
	if err != nil {
		t.Fatalf("parseSyncArgs --no-exclude failed: %v", err)
	}
	if cliNoExclude.Exclude == nil || *cliNoExclude.Exclude {
		t.Fatalf("Exclude = %v, want false for --no-exclude", cliNoExclude.Exclude)
	}

	if _, err := parseSyncArgs([]string{"--exclude=maybe"}); err == nil {
		t.Fatal("expected error for invalid boolean --exclude=maybe")
	}
}

func TestCLI_SyncWithRepoConfigAndAllFields(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	// Create a git brain repo with two branches and two profiles + project memory.
	brainDir := filepath.Join(t.TempDir(), "team-brain")
	writeCLIFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Team Brain Main\n")
	writeCLIFile(t, filepath.Join(brainDir, "STYLE.md"), "# Style\n\n- Keep commits atomic.\n")
	writeCLIFile(t, filepath.Join(brainDir, "skills", "ui-skill", "SKILL.md"), "---\nname: ui-skill\ndescription: UI skill.\nprofiles: [ui]\n---\n\n# UI Skill\n")
	writeCLIFile(t, filepath.Join(brainDir, "skills", "sec-skill", "SKILL.md"), "---\nname: sec-skill\ndescription: Security skill.\nprofiles: [security]\n---\n\n# Security Skill\n")
	writeCLIFile(t, filepath.Join(brainDir, "projects", "custom-slug", "STATUS.md"), "# Status\n\n- Goal: Verify project_name config.\n")
	initGitRepo(t, brainDir)

	// Create a second branch "team-branch" with a distinct AGENTS.md marker.
	runTestGit(t, brainDir, "checkout", "-b", "team-branch")
	writeCLIFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Team Brain Branch Marker\n")
	runTestGit(t, brainDir, "add", "AGENTS.md")
	runTestGit(t, brainDir, "commit", "-m", "branch marker")
	runTestGit(t, brainDir, "checkout", "-")

	projectDir := t.TempDir()
	runTestGit(t, projectDir, "init")
	writeCLIFile(t, filepath.Join(projectDir, ".relic", "config.json"), `{
		"scope": "project",
		"agents": ["claude"],
		"profile": "ui",
		"project_name": "custom-slug",
		"exclude": true,
		"no_project_memory": false,
		"source": "`+filepath.ToSlash(brainDir)+`",
		"branch": "team-branch"
	}`)

	origWD, _ := os.Getwd()
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	// Bare `relic sync` must apply every field from .relic/config.json.
	var stdout, stderr bytes.Buffer
	if code := run([]string{"sync"}, &stdout, &stderr); code != 0 {
		t.Fatalf("bare sync failed (code %d): %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Excluded ") {
		t.Fatalf("expected exclude output from .relic/config.json, got:\n%s", stdout.String())
	}

	claudeMD, err := os.ReadFile(filepath.Join(projectDir, "CLAUDE.md"))
	if err != nil {
		t.Fatalf("expected CLAUDE.md to be written: %v", err)
	}
	if !strings.Contains(string(claudeMD), "Team Brain Branch Marker") {
		t.Fatalf("expected branch marker from source+branch config, got:\n%s", string(claudeMD))
	}
	if !strings.Contains(string(claudeMD), "Verify project_name config.") {
		t.Fatalf("expected shared project memory for custom-slug, got:\n%s", string(claudeMD))
	}

	// Only claude agent should be synced, and only ui-skill (profile: ui).
	if _, err := os.Stat(filepath.Join(projectDir, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatal("expected AGENTS.md NOT to be created when agents=[claude]")
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".claude", "skills", "ui-skill", "SKILL.md")); err != nil {
		t.Fatalf("expected ui-skill to be synced: %v", err)
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".claude", "skills", "sec-skill", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatal("expected sec-skill NOT to be synced under profile=ui")
	}

	// Bare `relic unsync` must reuse scope and agents from .relic/config.json and clean everything.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"unsync"}, &stdout, &stderr); code != 0 {
		t.Fatalf("bare unsync failed (code %d): %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(projectDir, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatal("expected bare unsync to remove CLAUDE.md")
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".claude", "skills", "ui-skill")); !os.IsNotExist(err) {
		t.Fatal("expected bare unsync to remove .claude/skills/ui-skill")
	}
}

func TestCLI_SyncLayeredPrecedenceAndBooleanOverrides(t *testing.T) {
	relicHome := t.TempDir()
	t.Setenv("RELIC_HOME", relicHome)

	brainDir := filepath.Join(t.TempDir(), "layered-brain")
	writeCLIFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Layered Brain\n")
	writeCLIFile(t, filepath.Join(brainDir, "skills", "ui-skill", "SKILL.md"), "---\nname: ui-skill\ndescription: UI skill.\nprofiles: [ui]\n---\n\n# UI\n")
	writeCLIFile(t, filepath.Join(brainDir, "skills", "go-skill", "SKILL.md"), "---\nname: go-skill\ndescription: Go skill.\nprofiles: [go]\n---\n\n# Go\n")
	writeCLIFile(t, filepath.Join(brainDir, "projects", "demo-proj", "STATUS.md"), "# Status\n\n- Goal: Shared memory check.\n")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	// Layer 1 (global): exclude=true, no_project_memory=true, agents=["claude"], profile="ui"
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	excludeTrue := true
	noMemTrue := true
	profUI := "ui"
	globalAgents := config.AgentList{"claude"}
	cfg.SyncDefaults = &config.SyncDefaults{
		Agents:          &globalAgents,
		Profile:         &profUI,
		Exclude:         &excludeTrue,
		NoProjectMemory: &noMemTrue,
	}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}

	projectDir := t.TempDir()
	runTestGit(t, projectDir, "init")

	// Layer 2 (repo): agents=["claude","cursor"], project_name="demo-proj"
	writeCLIFile(t, filepath.Join(projectDir, ".relic", "config.json"), `{
		"agents": ["claude", "cursor"],
		"project_name": "demo-proj"
	}`)

	// Layer 3 (local): profile="go" (overrides global "ui")
	writeCLIFile(t, filepath.Join(projectDir, ".relic", "config.local.json"), `{
		"profile": "go"
	}`)

	origWD, _ := os.Getwd()
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	// Layer 4 (CLI): --agents codex --no-exclude --project-memory overrides repo agents, global exclude=true, global no_project_memory=true.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"sync", "--agents", "codex", "--no-exclude", "--project-memory"}, &stdout, &stderr); code != 0 {
		t.Fatalf("sync with CLI overrides failed (code %d): %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "Excluded ") {
		t.Fatalf("expected --no-exclude to override global exclude=true, stdout:\n%s", stdout.String())
	}

	agentsMD, err := os.ReadFile(filepath.Join(projectDir, "AGENTS.md"))
	if err != nil {
		t.Fatalf("expected AGENTS.md for CLI --agents codex: %v", err)
	}
	if !strings.Contains(string(agentsMD), "Shared memory check.") {
		t.Fatalf("expected --project-memory to override global no_project_memory=true, got:\n%s", string(agentsMD))
	}
	if _, err := os.Stat(filepath.Join(projectDir, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatal("expected CLAUDE.md NOT to exist when CLI --agents codex overrode repo agents")
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".agents", "skills", "go-skill", "SKILL.md")); err != nil {
		t.Fatalf("expected go-skill from local profile override: %v", err)
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".agents", "skills", "ui-skill", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatal("expected ui-skill NOT to be synced when local profile=go overrode global profile=ui")
	}

	// Also verify --exclude=false overrides repo/global exclude=true.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"sync", "--agents", "codex", "--exclude=false", "--dry-run"}, &stdout, &stderr); code != 0 {
		t.Fatalf("sync --exclude=false failed (code %d): %s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "Would exclude") {
		t.Fatalf("expected --exclude=false to disable exclude, stdout:\n%s", stdout.String())
	}
}

func TestCLI_SyncExplicitConfigFlagAndErrors(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "cfg-brain")
	writeCLIFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Brain\n")
	writeCLIFile(t, filepath.Join(brainDir, "skills", "base", "SKILL.md"), "---\nname: base\ndescription: Base skill.\n---\n\n# Base\n")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	projectDir := t.TempDir()
	// Put an invalid/unsafe .relic/config.json in repo root; --config should bypass it.
	writeCLIFile(t, filepath.Join(projectDir, ".relic", "config.json"), `{"allow_scripts": true}`)

	explicitCfg := filepath.Join(t.TempDir(), "explicit.json")
	writeCLIFile(t, explicitCfg, `{"agents": ["codex"]}`)

	origWD, _ := os.Getwd()
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	// Without --config, committed .relic/config.json containing allow_scripts MUST fail.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"sync"}, &stdout, &stderr); code == 0 {
		t.Fatal("expected non-zero exit code for .relic/config.json with allow_scripts")
	}
	if !strings.Contains(stderr.String(), "allow_scripts") {
		t.Fatalf("expected actionable error mentioning allow_scripts, stderr:\n%s", stderr.String())
	}

	// With --config <path>, repo .relic/config.json is ignored and explicit config is applied.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"sync", "--config", explicitCfg}, &stdout, &stderr); code != 0 {
		t.Fatalf("sync --config failed (code %d): %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(projectDir, "AGENTS.md")); err != nil {
		t.Fatalf("expected AGENTS.md from explicit config: %v", err)
	}
	if _, err := os.Stat(filepath.Join(projectDir, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatal("expected CLAUDE.md NOT to exist under explicit config agents=[codex]")
	}

	// Missing --config path MUST fail.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"sync", "--config", filepath.Join(t.TempDir(), "missing.json")}, &stdout, &stderr); code == 0 {
		t.Fatal("expected non-zero exit code for missing --config file")
	}
	if !strings.Contains(stderr.String(), "not found") {
		t.Fatalf("expected not found error for missing --config, stderr:\n%s", stderr.String())
	}

	// Unknown field in .relic/config.json MUST fail with field name and file path.
	writeCLIFile(t, filepath.Join(projectDir, ".relic", "config.json"), `{"unknown_key": true}`)
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"sync"}, &stdout, &stderr); code == 0 {
		t.Fatal("expected non-zero exit code for unknown field in .relic/config.json")
	}
	if !strings.Contains(stderr.String(), "unknown_key") || !strings.Contains(stderr.String(), "config.json") {
		t.Fatalf("expected error with field name and file path, stderr:\n%s", stderr.String())
	}
}

func TestCLI_UnsyncReusesGlobalScopeFromConfig(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)

	brainDir := filepath.Join(t.TempDir(), "global-brain")
	writeCLIFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Global Brain\n")
	writeCLIFile(t, filepath.Join(brainDir, "skills", "base", "SKILL.md"), "---\nname: base\ndescription: Base skill.\n---\n\n# Base\n")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	projectDir := t.TempDir()
	writeCLIFile(t, filepath.Join(projectDir, ".relic", "config.json"), `{
		"scope": "global",
		"agents": ["claude"]
	}`)

	origWD, _ := os.Getwd()
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"sync"}, &stdout, &stderr); code != 0 {
		t.Fatalf("sync with global config failed (code %d): %s", code, stderr.String())
	}
	globalClaude := filepath.Join(fakeHome, ".claude", "CLAUDE.md")
	if _, err := os.Stat(globalClaude); err != nil {
		t.Fatalf("expected global CLAUDE.md to be synced: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"unsync"}, &stdout, &stderr); code != 0 {
		t.Fatalf("bare unsync with global config failed (code %d): %s", code, stderr.String())
	}
	if _, err := os.Stat(globalClaude); !os.IsNotExist(err) {
		t.Fatal("expected bare unsync to remove global CLAUDE.md using scope/agents from .relic/config.json")
	}
}
