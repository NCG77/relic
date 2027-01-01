package syncer

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/skill"
)

func buildBrainWithCommandsAndAgents(t *testing.T) *skill.Brain {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"skills/core", "commands", "agents"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# Test Brain\n\nFollow tests.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skills", "core", "SKILL.md"), []byte("---\nname: core\ndescription: Core skill\nprofiles:\n  - coding\n---\n\nCore body.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "commands", "review.md"), []byte("---\nname: review\ndescription: Run focused code review\nprofiles:\n  - coding\n---\n\nReview the diff.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "commands", "ops-deploy.md"), []byte("---\nname: ops-deploy\ndescription: Deploy service safely\nprofiles:\n  - ops\n---\n\nCheck rollout.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agents", "reviewer.md"), []byte("---\nname: reviewer\ndescription: Reviews PRs for correctness\nprofiles:\n  - coding\nmodel: claude-sonnet\ntools:\n  - Read\n  - Grep\n---\n\nCheck security and tests.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agents", "ops-bot.md"), []byte("---\nname: ops-bot\ndescription: Handles incident triage\nprofiles:\n  - ops\n---\n\nInspect logs.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	brain, valErrs, err := skill.ValidateBrainDir(dir)
	if err != nil {
		t.Fatalf("ValidateBrainDir error: %v", err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("unexpected validation errors: %v", valErrs)
	}
	return brain
}

func TestSyncProject_CommandsAndAgentsAllTargets(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())
	brain := buildBrainWithCommandsAndAgents(t)
	projectDir := t.TempDir()

	// Initialize git repo to test --exclude.
	gitInit := exec.Command("git", "init")
	gitInit.Dir = projectDir
	if out, err := gitInit.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, string(out))
	}

	res, err := Sync(brain, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    DefaultAgents,
		Exclude:   true,
	})
	if err != nil {
		t.Fatalf("Sync failed: %v", err)
	}
	if res.CommandsSynced != 2 || res.AgentsSynced != 2 {
		t.Fatalf("expected 2 commands and 2 agents synced, got %d / %d", res.CommandsSynced, res.AgentsSynced)
	}

	// Verify native files for Claude, Cursor, and Codex.
	expectedFiles := []string{
		filepath.Join(projectDir, ".claude", "commands", "review.md"),
		filepath.Join(projectDir, ".claude", "commands", "ops-deploy.md"),
		filepath.Join(projectDir, ".claude", "agents", "reviewer.md"),
		filepath.Join(projectDir, ".claude", "agents", "ops-bot.md"),
		filepath.Join(projectDir, ".cursor", "commands", "review.md"),
		filepath.Join(projectDir, ".cursor", "commands", "ops-deploy.md"),
		filepath.Join(projectDir, ".cursor", "agents", "reviewer.md"),
		filepath.Join(projectDir, ".cursor", "agents", "ops-bot.md"),
		filepath.Join(projectDir, ".codex", "agents", "reviewer.toml"),
		filepath.Join(projectDir, ".codex", "agents", "ops-bot.toml"),
	}
	for _, path := range expectedFiles {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected synced file %s to exist: %v", path, err)
		}
	}

	// Verify Codex TOML content.
	codexTOML, err := os.ReadFile(filepath.Join(projectDir, ".codex", "agents", "reviewer.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(codexTOML), `name = "reviewer"`) ||
		!strings.Contains(string(codexTOML), `tools = ["Read", "Grep"]`) ||
		!strings.Contains(string(codexTOML), `developer_instructions = "Check security and tests."`) {
		t.Errorf("unexpected Codex TOML content:\n%s", string(codexTOML))
	}

	// Verify fallback catalog in AGENTS.md (Codex + Antigravity) inside managed block.
	agentsMD, err := os.ReadFile(filepath.Join(projectDir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(agentsMD), "## Commands") || !strings.Contains(string(agentsMD), "`/review`") ||
		!strings.Contains(string(agentsMD), "## Subagents") || !strings.Contains(string(agentsMD), "`reviewer`") {
		t.Errorf("expected fallback catalog in AGENTS.md, got:\n%s", string(agentsMD))
	}

	// Verify CLAUDE.md does NOT duplicate the fallback catalog.
	claudeMD, err := os.ReadFile(filepath.Join(projectDir, "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(claudeMD), "## Commands") || strings.Contains(string(claudeMD), "## Subagents") {
		t.Errorf("expected CLAUDE.md not to contain fallback catalog, got:\n%s", string(claudeMD))
	}

	// Verify .git/info/exclude contains command and agent paths.
	excludeBytes, err := os.ReadFile(filepath.Join(projectDir, ".git", "info", "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	excludeText := string(excludeBytes)
	for _, want := range []string{
		".claude/commands/review.md",
		".claude/agents/reviewer.md",
		".cursor/commands/review.md",
		".cursor/agents/reviewer.md",
		".codex/agents/reviewer.toml",
	} {
		if !strings.Contains(excludeText, want) {
			t.Errorf("expected .git/info/exclude to contain %q, got:\n%s", want, excludeText)
		}
	}

	// Verify sync-state.json records CommandFiles, AgentFiles, and FileHashes.
	st, err := config.LoadSyncState()
	if err != nil {
		t.Fatal(err)
	}
	rec := st.Targets["project:"+filepath.Clean(projectDir)]
	if len(rec.CommandFiles) != 4 || len(rec.AgentFiles) != 6 {
		t.Fatalf("unexpected sync-state counts: commands=%d agents=%d", len(rec.CommandFiles), len(rec.AgentFiles))
	}
	for _, p := range expectedFiles {
		if rec.FileHashes[filepath.Clean(p)] == "" {
			t.Errorf("expected SHA-256 hash recorded for %s", p)
		}
	}
}

func TestSyncGlobal_CommandsAndAgents(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())
	brain := buildBrainWithCommandsAndAgents(t)
	homeDir := t.TempDir()

	res, err := Sync(brain, Options{
		Scope:   ScopeGlobal,
		HomeDir: homeDir,
		Agents:  DefaultAgents,
		Profile: "coding",
	})
	if err != nil {
		t.Fatalf("global Sync failed: %v", err)
	}
	if res.CommandsSynced != 1 || res.AgentsSynced != 1 {
		t.Fatalf("expected 1 coding command and 1 coding agent, got %d / %d", res.CommandsSynced, res.AgentsSynced)
	}

	for _, path := range []string{
		filepath.Join(homeDir, ".claude", "commands", "review.md"),
		filepath.Join(homeDir, ".claude", "agents", "reviewer.md"),
		filepath.Join(homeDir, ".cursor", "commands", "review.md"),
		filepath.Join(homeDir, ".cursor", "agents", "reviewer.md"),
		filepath.Join(homeDir, ".codex", "agents", "reviewer.toml"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected global synced file %s: %v", path, err)
		}
	}
	// Profile filtering should exclude ops-deploy and ops-bot.
	if _, err := os.Stat(filepath.Join(homeDir, ".claude", "commands", "ops-deploy.md")); !os.IsNotExist(err) {
		t.Errorf("expected ops-deploy.md to be filtered out by --profile coding")
	}

	// Antigravity ~/.gemini/GEMINI.md gets both Commands and Subagents fallback.
	geminiMD, err := os.ReadFile(filepath.Join(homeDir, ".gemini", "GEMINI.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(geminiMD), "## Commands") || !strings.Contains(string(geminiMD), "## Subagents") {
		t.Errorf("expected fallback catalog in GEMINI.md, got:\n%s", string(geminiMD))
	}

	// Codex ~/.codex/AGENTS.md gets Commands fallback (no native command dir), not Subagents (native .toml exists).
	codexMD, err := os.ReadFile(filepath.Join(homeDir, ".codex", "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(codexMD), "## Commands") || strings.Contains(string(codexMD), "## Subagents") {
		t.Errorf("expected only Commands fallback in ~/.codex/AGENTS.md, got:\n%s", string(codexMD))
	}
}

func TestSyncDryRunConflictForceAndSafeUnsync(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())
	brain := buildBrainWithCommandsAndAgents(t)
	projectDir := t.TempDir()

	// Create an existing unmanaged Claude agent file.
	unmanagedPath := filepath.Join(projectDir, ".claude", "agents", "reviewer.md")
	if err := os.MkdirAll(filepath.Dir(unmanagedPath), 0o755); err != nil {
		t.Fatal(err)
	}
	unmanagedContent := "# My custom local reviewer\n"
	if err := os.WriteFile(unmanagedPath, []byte(unmanagedContent), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Dry-run reports planned targets and skips unmanaged file without modifying disk or sync-state.json.
	dryRes, err := Sync(brain, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude, AgentCodex},
		Profile:   "coding",
		DryRun:    true,
	})
	if err != nil {
		t.Fatalf("dry-run Sync failed: %v", err)
	}
	if len(dryRes.SkippedAgents) != 1 || !strings.Contains(dryRes.SkippedAgents[0], unmanagedPath) {
		t.Fatalf("expected dry-run to skip unmanaged agent %s, got %v", unmanagedPath, dryRes.SkippedAgents)
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".claude", "commands", "review.md")); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not create command files")
	}
	statePath, _ := config.SyncStatePath()
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not create sync-state.json")
	}

	// 2. Real sync without --force preserves unmanaged file and syncs others.
	syncRes, err := Sync(brain, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude, AgentCodex},
		Profile:   "coding",
	})
	if err != nil {
		t.Fatalf("Sync failed: %v", err)
	}
	if len(syncRes.SkippedAgents) != 1 {
		t.Fatalf("expected 1 skipped agent, got %v", syncRes.SkippedAgents)
	}
	gotUnmanaged, _ := os.ReadFile(unmanagedPath)
	if string(gotUnmanaged) != unmanagedContent {
		t.Fatalf("unmanaged file was overwritten: %q", string(gotUnmanaged))
	}

	// Locally edit the synced Claude command file.
	editedCmdPath := filepath.Join(projectDir, ".claude", "commands", "review.md")
	if err := os.WriteFile(editedCmdPath, []byte("# Locally customized review command\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. Unsync removes unmodified Codex TOML agent, skips locally edited command, and leaves unmanaged file untouched.
	unsyncRes, err := Unsync(Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude, AgentCodex},
	})
	if err != nil {
		t.Fatalf("Unsync failed: %v", err)
	}
	codexAgentPath := filepath.Join(projectDir, ".codex", "agents", "reviewer.toml")
	if _, err := os.Stat(codexAgentPath); !os.IsNotExist(err) {
		t.Errorf("expected unmodified Codex agent %s to be removed", codexAgentPath)
	}
	if len(unsyncRes.RemovedAgentFiles) != 1 || unsyncRes.RemovedAgentFiles[0] != codexAgentPath {
		t.Errorf("unexpected RemovedAgentFiles: %v", unsyncRes.RemovedAgentFiles)
	}
	if len(unsyncRes.SkippedCommandFiles) != 1 || !strings.Contains(unsyncRes.SkippedCommandFiles[0], editedCmdPath) {
		t.Errorf("expected edited command to be skipped with warning, got: %v", unsyncRes.SkippedCommandFiles)
	}
	if _, err := os.Stat(editedCmdPath); err != nil {
		t.Errorf("expected locally edited command to remain on disk: %v", err)
	}
	if _, err := os.Stat(unmanagedPath); err != nil {
		t.Errorf("expected unmanaged agent to remain untouched: %v", err)
	}

	// 4. Sync with --force overwrites the unmanaged file.
	forceRes, err := Sync(brain, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude},
		Profile:   "coding",
		Force:     true,
	})
	if err != nil {
		t.Fatalf("force Sync failed: %v", err)
	}
	if len(forceRes.SkippedAgents) != 0 || len(forceRes.AgentFiles) != 1 {
		t.Fatalf("expected --force to overwrite unmanaged agent, got synced=%v skipped=%v", forceRes.AgentFiles, forceRes.SkippedAgents)
	}
	overwritten, _ := os.ReadFile(unmanagedPath)
	if !strings.Contains(string(overwritten), "Check security and tests.") {
		t.Errorf("expected --force to write brain agent content, got:\n%s", string(overwritten))
	}
}

func TestSyncRejectsSymlinkCommandDestination(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}
	t.Setenv("RELIC_HOME", t.TempDir())
	brain := buildBrainWithCommandsAndAgents(t)
	projectDir := t.TempDir()

	outside := filepath.Join(t.TempDir(), "victim.md")
	if err := os.WriteFile(outside, []byte("do not overwrite"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmdDir := filepath.Join(projectDir, ".claude", "commands")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(cmdDir, "review.md")); err != nil {
		t.Fatal(err)
	}

	_, err := Sync(brain, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude},
		Profile:   "coding",
		Force:     true,
	})
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink error even with --force, got: %v", err)
	}
}
