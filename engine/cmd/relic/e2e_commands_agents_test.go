package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestE2E_CommandsAndSubagentsSyncCompileUnsync(t *testing.T) {
	env := newE2EEnv(t)

	brainDir := filepath.Join(env.workDir, "brain")
	for _, sub := range []string{"skills/core", "commands", "agents"} {
		if err := os.MkdirAll(filepath.Join(brainDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	e2eWriteFile(t, filepath.Join(brainDir, "AGENTS.md"), "# E2E Brain\n\nWrite clean Go.\n")
	e2eWriteFile(t, filepath.Join(brainDir, "skills", "core", "SKILL.md"), "---\nname: core\ndescription: Core rules\nprofiles:\n  - coding\n---\n\nAlways verify behavior.\n")
	e2eWriteFile(t, filepath.Join(brainDir, "commands", "review.md"), "---\nname: review\ndescription: Review current git diff\nprofiles:\n  - coding\n---\n\nCheck correctness and security.\n")
	e2eWriteFile(t, filepath.Join(brainDir, "agents", "reviewer.md"), "---\nname: reviewer\ndescription: Automated code reviewer\nprofiles:\n  - coding\nmodel: claude-sonnet\ntools:\n  - Read\n  - Grep\n---\n\nAudit diffs carefully.\n")

	// 1. Validate brain via CLI.
	valRes := env.mustRun(t, env.workDir, "validate", brainDir)
	if !strings.Contains(valRes.stdout, "1 command(s), 1 subagent(s)") {
		t.Fatalf("expected validate output to report commands and subagents, got:\n%s", valRes.stdout)
	}

	// 2. Compile brain via CLI and verify brain-full.md and llms.txt.
	distDir := filepath.Join(env.workDir, "dist")
	env.mustRun(t, env.workDir, "compile", brainDir, "--out", distDir)
	brainFull, err := os.ReadFile(filepath.Join(distDir, "brain-full.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(brainFull), "## Command: `/review`") || !strings.Contains(string(brainFull), "## Subagent: `reviewer`") {
		t.Fatalf("compiled brain-full.md missing command/subagent:\n%s", string(brainFull))
	}
	llmsTxt, err := os.ReadFile(filepath.Join(distDir, "llms.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(llmsTxt), "## Commands") || !strings.Contains(string(llmsTxt), "## Subagents") {
		t.Fatalf("compiled llms.txt missing Commands/Subagents sections:\n%s", string(llmsTxt))
	}

	// 3. Register brain and prepare a target git project with an existing unmanaged file.
	env.mustRun(t, env.workDir, "use", brainDir)
	projectDir := filepath.Join(env.workDir, "project")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(projectDir); err == nil {
		projectDir = resolved
	}
	gitInit := exec.Command("git", "init")
	gitInit.Dir = projectDir
	if out, err := gitInit.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, string(out))
	}
	unmanagedCursorAgent := filepath.Join(projectDir, ".cursor", "agents", "reviewer.md")
	e2eWriteFile(t, unmanagedCursorAgent, "# Hand-written Cursor agent\n")

	// 4. Dry-run sync reports planned files and warns on unmanaged file without writing anything.
	dryRes := env.mustRun(t, projectDir, "sync", "--project", "--exclude", "--dry-run")
	if !strings.Contains(dryRes.stdout, "Dry-run sync plan") || !strings.Contains(dryRes.stdout, "1 command(s), 1 subagent(s)") {
		t.Fatalf("unexpected dry-run stdout:\n%s", dryRes.stdout)
	}
	if !strings.Contains(dryRes.stderr, unmanagedCursorAgent) {
		t.Fatalf("expected dry-run stderr warning for unmanaged cursor agent, got:\n%s", dryRes.stderr)
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".codex", "agents", "reviewer.toml")); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not write .codex/agents/reviewer.toml")
	}

	// 5. Real project sync with --exclude.
	syncRes := env.mustRun(t, projectDir, "sync", "--project", "--exclude")
	if !strings.Contains(syncRes.stdout, "Synced brain") || !strings.Contains(syncRes.stdout, "1 command(s), 1 subagent(s)") {
		t.Fatalf("unexpected sync stdout:\n%s", syncRes.stdout)
	}
	if !strings.Contains(syncRes.stderr, unmanagedCursorAgent) {
		t.Fatalf("expected sync stderr warning for unmanaged cursor agent, got:\n%s", syncRes.stderr)
	}

	// Verify native outputs and git exclude.
	claudeCmd := filepath.Join(projectDir, ".claude", "commands", "review.md")
	codexAgent := filepath.Join(projectDir, ".codex", "agents", "reviewer.toml")
	for _, p := range []string{claudeCmd, codexAgent} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected %s to exist: %v", p, err)
		}
	}
	excludeData, err := os.ReadFile(filepath.Join(projectDir, ".git", "info", "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(excludeData), ".claude/commands/review.md") || !strings.Contains(string(excludeData), ".codex/agents/reviewer.toml") {
		t.Fatalf("expected command/agent paths in .git/info/exclude:\n%s", string(excludeData))
	}

	// 6. Locally edit .claude/commands/review.md and run unsync.
	e2eWriteFile(t, claudeCmd, "# Customized locally\n")
	unsyncRes := env.mustRun(t, projectDir, "unsync", "--project")
	if !strings.Contains(unsyncRes.stdout, "removed "+codexAgent) {
		t.Fatalf("expected unsync to report removed Codex agent, got:\n%s", unsyncRes.stdout)
	}
	if !strings.Contains(unsyncRes.stderr, claudeCmd) {
		t.Fatalf("expected unsync stderr warning for locally edited command, got:\n%s", unsyncRes.stderr)
	}
	if _, err := os.Stat(codexAgent); !os.IsNotExist(err) {
		t.Errorf("expected unmodified Codex agent to be deleted")
	}
	if _, err := os.Stat(claudeCmd); err != nil {
		t.Errorf("expected locally edited command to be preserved")
	}
	if _, err := os.Stat(unmanagedCursorAgent); err != nil {
		t.Errorf("expected unmanaged cursor agent to remain untouched")
	}

	// 7. Global sync and unsync.
	globalSync := env.mustRun(t, env.workDir, "sync", "--global")
	if !strings.Contains(globalSync.stdout, "1 command(s), 1 subagent(s), scope: global") {
		t.Fatalf("unexpected global sync output:\n%s", globalSync.stdout)
	}
	globalCodex := filepath.Join(env.homeDir, ".codex", "agents", "reviewer.toml")
	if _, err := os.Stat(globalCodex); err != nil {
		t.Fatalf("expected global Codex agent at %s: %v", globalCodex, err)
	}
	env.mustRun(t, env.workDir, "unsync", "--global")
	if _, err := os.Stat(globalCodex); !os.IsNotExist(err) {
		t.Fatalf("expected global Codex agent to be removed on global unsync")
	}
}
