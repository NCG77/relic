package skill

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeMinimalBrain(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "skills", "core"), 0o755); err != nil {
		t.Fatalf("mkdir skills: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# Engineering Brain\n\nFollow clean architecture.\n"), 0o644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}
	skillMD := "---\nname: core\ndescription: Core engineering skill\nprofiles:\n  - coding\n---\n\nAlways write tests.\n"
	if err := os.WriteFile(filepath.Join(dir, "skills", "core", "SKILL.md"), []byte(skillMD), 0o644); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}
}

func TestParseCommandAndAgent(t *testing.T) {
	cmdContent := "---\nname: review-pr\ndescription: Review the current pull request\nprofiles:\n  - coding\n  - review\nmodel: claude-sonnet\ntools:\n  - Read\n  - Grep\n---\n\nInspect the diff carefully.\n"
	cmd, err := ParseCommand(cmdContent, "review-pr", "commands/review-pr.md")
	if err != nil {
		t.Fatalf("ParseCommand failed: %v", err)
	}
	if cmd.Name != "review-pr" || cmd.Slug != "review-pr" {
		t.Fatalf("unexpected name/slug: %q / %q", cmd.Name, cmd.Slug)
	}
	if cmd.Description != "Review the current pull request" {
		t.Fatalf("unexpected description: %q", cmd.Description)
	}
	if cmd.Model != "claude-sonnet" {
		t.Fatalf("unexpected model: %q", cmd.Model)
	}
	if len(cmd.Tools) != 2 || cmd.Tools[0] != "Read" || cmd.Tools[1] != "Grep" {
		t.Fatalf("unexpected tools: %#v", cmd.Tools)
	}
	if len(cmd.Profiles) != 2 || cmd.Profiles[0] != "coding" {
		t.Fatalf("unexpected profiles: %#v", cmd.Profiles)
	}
	if cmd.Body != "Inspect the diff carefully." {
		t.Fatalf("unexpected body: %q", cmd.Body)
	}

	// Also verify comma-separated tools string and default name from slug.
	agentContent := "---\ndescription: Security reviewer subagent\ntools: Read, Grep, Glob\n---\n\nAudit all user inputs.\n"
	agent, err := ParseAgent(agentContent, "security-auditor", "agents/security-auditor.md")
	if err != nil {
		t.Fatalf("ParseAgent failed: %v", err)
	}
	if agent.Name != "security-auditor" {
		t.Fatalf("expected default name from slug, got %q", agent.Name)
	}
	if len(agent.Tools) != 3 || agent.Tools[0] != "Read" || agent.Tools[2] != "Glob" {
		t.Fatalf("unexpected comma-separated tools: %#v", agent.Tools)
	}
}

func TestValidateBrainDir_OptionalCommandsAndAgents(t *testing.T) {
	dir := t.TempDir()
	writeMinimalBrain(t, dir)

	// Brain without commands/ or agents/ must still validate cleanly.
	brain, valErrs, err := ValidateBrainDir(dir)
	if err != nil {
		t.Fatalf("ValidateBrainDir error: %v", err)
	}
	if len(valErrs) != 0 {
		t.Fatalf("expected 0 validation errors without commands/agents, got %v", valErrs)
	}
	if len(brain.Commands) != 0 || len(brain.Agents) != 0 {
		t.Fatalf("expected 0 commands and 0 agents, got %d / %d", len(brain.Commands), len(brain.Agents))
	}

	// Add valid commands/ and agents/.
	if err := os.MkdirAll(filepath.Join(dir, "commands"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "commands", "review.md"), []byte("---\nname: review\ndescription: Run code review\nprofiles:\n  - coding\n---\n\nCheck edge cases.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agents", "reviewer.md"), []byte("---\nname: reviewer\ndescription: Reviews PRs\nmodel: gpt-5\ntools:\n  - Read\n---\n\nFocus on correctness.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	brain, valErrs, err = ValidateBrainDir(dir)
	if err != nil {
		t.Fatalf("ValidateBrainDir error: %v", err)
	}
	if len(valErrs) != 0 {
		t.Fatalf("expected 0 validation errors with valid commands/agents, got %v", valErrs)
	}
	if len(brain.Commands) != 1 || brain.Commands[0].Name != "review" {
		t.Fatalf("unexpected commands: %#v", brain.Commands)
	}
	if len(brain.Agents) != 1 || brain.Agents[0].Name != "reviewer" {
		t.Fatalf("unexpected agents: %#v", brain.Agents)
	}
}

func TestValidateBrainDir_RejectsInvalidCommandsAndAgents(t *testing.T) {
	dir := t.TempDir()
	writeMinimalBrain(t, dir)

	if err := os.MkdirAll(filepath.Join(dir, "commands"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Invalid slug (uppercase + underscore)
	if err := os.WriteFile(filepath.Join(dir, "commands", "Bad_Slug.md"), []byte("---\ndescription: Bad slug\n---\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 2. Missing description and empty body
	if err := os.WriteFile(filepath.Join(dir, "commands", "empty-cmd.md"), []byte("---\nname: empty-cmd\ndescription: \"\"\n---\n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 3. Reserved Relic marker in body
	if err := os.WriteFile(filepath.Join(dir, "agents", "marker-agent.md"), []byte("---\nname: marker-agent\ndescription: Has marker\n---\n\n<!-- relic:start -->\nsmuggled\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 4. Mismatched name vs filename slug
	if err := os.WriteFile(filepath.Join(dir, "agents", "actual-slug.md"), []byte("---\nname: other-slug\ndescription: Mismatch\n---\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, valErrs, err := ValidateBrainDir(dir)
	if err != nil {
		t.Fatalf("ValidateBrainDir error: %v", err)
	}

	joined := make([]string, len(valErrs))
	for i, ve := range valErrs {
		joined[i] = ve.Error()
	}
	all := strings.Join(joined, "\n")

	for _, want := range []string{
		"Bad_Slug",
		"description is required",
		"markdown body must not be empty",
		"reserved Relic markers",
		`must match filename slug "actual-slug"`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("expected validation error containing %q, got:\n%s", want, all)
		}
	}
}

func TestValidateBrainDir_RejectsSymlinkCommandAndAgent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}

	dir := t.TempDir()
	writeMinimalBrain(t, dir)

	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte("---\ndescription: Outside\n---\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "commands"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "commands", "linked.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "agents")); err != nil {
		t.Fatal(err)
	}

	_, valErrs, err := ValidateBrainDir(dir)
	if err != nil {
		t.Fatalf("ValidateBrainDir error: %v", err)
	}
	if len(valErrs) < 2 {
		t.Fatalf("expected symlink validation errors for command file and agents dir, got: %v", valErrs)
	}
	all := ""
	for _, ve := range valErrs {
		all += ve.Error() + "\n"
	}
	if !strings.Contains(all, "linked.md must not be a symlink") {
		t.Errorf("expected linked.md symlink error, got:\n%s", all)
	}
	if !strings.Contains(all, "agents directory must not be a symlink") {
		t.Errorf("expected agents directory symlink error, got:\n%s", all)
	}
}
