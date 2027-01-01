package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompile_IncludesCommandsAndSubagents(t *testing.T) {
	brainDir := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "dist")

	for _, sub := range []string{"skills/core", "commands", "agents", "projects/demo"} {
		if err := os.MkdirAll(filepath.Join(brainDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(brainDir, "AGENTS.md"), []byte("# Relic Test Brain\n\nEngineering rules.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brainDir, "skills", "core", "SKILL.md"), []byte("---\nname: core\ndescription: Core skill\nprofiles:\n  - coding\n---\n\nWrite clean code.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brainDir, "commands", "review.md"), []byte("---\nname: review\ndescription: Run code review\nprofiles:\n  - coding\n---\n\nCheck all diffs.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brainDir, "agents", "reviewer.md"), []byte("---\nname: reviewer\ndescription: Security and quality reviewer\nprofiles:\n  - coding\nmodel: claude-sonnet\ntools:\n  - Read\n  - Grep\n---\n\nAudit everything.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(brainDir, "projects", "demo", "STATUS.md"), []byte("# Demo Status\n\nActive.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := Compile(brainDir, outDir)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	if res.CommandsCount != 1 || res.AgentsCount != 1 {
		t.Fatalf("expected CommandsCount=1 AgentsCount=1, got %d / %d", res.CommandsCount, res.AgentsCount)
	}

	brainFullBytes, err := os.ReadFile(res.BrainFull)
	if err != nil {
		t.Fatal(err)
	}
	brainFull := string(brainFullBytes)
	for _, want := range []string{
		"## Skill: `core`",
		"## Command: `/review`",
		"Check all diffs.",
		"## Subagent: `reviewer`",
		"> **Model:** claude-sonnet",
		"> **Tools:** Read, Grep",
		"Audit everything.",
	} {
		if !strings.Contains(brainFull, want) {
			t.Errorf("expected brain-full.md to contain %q, got:\n%s", want, brainFull)
		}
	}

	llmsBytes, err := os.ReadFile(res.LLMsTxt)
	if err != nil {
		t.Fatal(err)
	}
	llms := string(llmsBytes)
	for _, want := range []string{
		"## Skills",
		"## Commands",
		"- [/review](commands/review.md): Run code review (profiles: coding)",
		"## Subagents",
		"- [reviewer](agents/reviewer.md): Security and quality reviewer (profiles: coding; model: claude-sonnet)",
		"## Profiles",
		"## Projects",
	} {
		if !strings.Contains(llms, want) {
			t.Errorf("expected llms.txt to contain %q, got:\n%s", want, llms)
		}
	}

	// Verify profiles/*.md and projects/*.md still exist and remain valid.
	if _, err := os.Stat(res.ProfileFiles["coding"]); err != nil {
		t.Errorf("expected coding profile file: %v", err)
	}
	if _, err := os.Stat(res.ProjectFiles["demo"]); err != nil {
		t.Errorf("expected demo project file: %v", err)
	}
}
