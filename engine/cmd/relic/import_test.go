package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLI_ImportHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"import", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("import --help exit code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Usage: relic import") {
		t.Fatalf("unexpected import --help output: %q", stdout.String())
	}
	for _, flag := range []string{"--project", "--global", "--agents", "--target", "--dry-run", "--force"} {
		if !strings.Contains(stdout.String(), flag) {
			t.Errorf("import --help missing flag %q: %s", flag, stdout.String())
		}
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("--help exit code = %d", code)
	}
	if !strings.Contains(stdout.String(), "relic import") {
		t.Fatalf("top-level --help missing relic import:\n%s", stdout.String())
	}
}

func TestCLI_ImportProjectTargetAndValidate(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	projectDir := t.TempDir()
	writeCLIFile(t, filepath.Join(projectDir, "CLAUDE.md"), "# Claude\n\nWrite clear Go code.\n")
	writeCLIFile(t, filepath.Join(projectDir, ".cursorrules"), "Avoid global state.\n")
	writeCLIFile(t, filepath.Join(projectDir, ".cursor", "rules", "custom.mdc"),
		"---\ndescription: Custom\nalwaysApply: true\n---\n\nAlways handle errors.\n")
	writeCLIFile(t, filepath.Join(projectDir, ".github", "copilot-instructions.md"), "# Copilot\n\nAdd doc comments.\n")
	writeCLIFile(t, filepath.Join(projectDir, ".claude", "skills", "Release_Check", "SKILL.md"),
		"# Release Check\n\nVerify changelog and tests before tagging.\n")

	origWD, _ := os.Getwd()
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	targetBrain := filepath.Join(t.TempDir(), "new-brain")
	var stdout, stderr bytes.Buffer

	// Dry-run first: must report discoveries and not create targetBrain.
	if code := run([]string{"import", "--dry-run", "--target", targetBrain}, &stdout, &stderr); code != 0 {
		t.Fatalf("import --dry-run exit code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Dry-run import plan") ||
		!strings.Contains(stdout.String(), "CLAUDE.md") ||
		!strings.Contains(stdout.String(), "release-check") {
		t.Fatalf("unexpected dry-run output:\n%s", stdout.String())
	}
	if _, err := os.Stat(targetBrain); !os.IsNotExist(err) {
		t.Fatalf("dry-run created target brain directory")
	}

	// Real import into --target.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"import", "--target", targetBrain}, &stdout, &stderr); code != 0 {
		t.Fatalf("import exit code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Validation: passed (1 skill(s))") {
		t.Fatalf("expected validation passed in summary:\n%s", stdout.String())
	}

	// Verify `relic validate <targetBrain>` exits 0.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate", targetBrain}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate exit code = %d, stderr = %s", code, stderr.String())
	}

	// Second import without --force: must skip conflicts and not duplicate sections.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"import", "--target", targetBrain}, &stdout, &stderr); code != 0 {
		t.Fatalf("second import exit code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Skipped conflicts") {
		t.Fatalf("expected skipped conflicts on second import:\n%s", stdout.String())
	}
}

func TestCLI_ImportIntoActiveBrain(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "active-brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	projectDir := t.TempDir()
	writeCLIFile(t, filepath.Join(projectDir, "CLAUDE.md"), "# Team Rules\n\nKeep PRs small.\n")
	writeCLIFile(t, filepath.Join(projectDir, ".claude", "skills", "triage", "SKILL.md"),
		"---\nname: triage\ndescription: Triage bugs.\n---\n\n# Triage\n\nReproduce first.\n")

	origWD, _ := os.Getwd()
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"import"}, &stdout, &stderr); code != 0 {
		t.Fatalf("import into active brain exit code = %d, stderr = %s", code, stderr.String())
	}

	agentsData, err := os.ReadFile(filepath.Join(brainDir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(agentsData), "## Imported from CLAUDE.md") {
		t.Fatalf("expected imported section in active brain AGENTS.md:\n%s", string(agentsData))
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate"}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate active brain failed: %s", stderr.String())
	}
}

func TestCLI_ImportGlobalScope(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)

	writeCLIFile(t, filepath.Join(fakeHome, ".claude", "CLAUDE.md"), "# Personal Claude\n\nPrefer Go.\n")
	writeCLIFile(t, filepath.Join(fakeHome, ".codex", "AGENTS.md"), "# Personal Codex\n\nRun go vet.\n")
	writeCLIFile(t, filepath.Join(fakeHome, ".gemini", "GEMINI.md"), "# Personal Gemini\n\nCheck race detector.\n")
	writeCLIFile(t, filepath.Join(fakeHome, ".gemini", "config", "skills", "perf-audit", "SKILL.md"),
		"# Perf Audit\n\nProfile before optimizing.\n")

	targetBrain := filepath.Join(t.TempDir(), "global-brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"import", "--global", "--agents", "claude,codex,antigravity", "--target", targetBrain}, &stdout, &stderr); code != 0 {
		t.Fatalf("import --global exit code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "scope: global") || !strings.Contains(stdout.String(), "perf-audit") {
		t.Fatalf("unexpected global import output:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate", targetBrain}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate global brain failed: %s", stderr.String())
	}
}

func TestCLI_ImportErrors(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	var stdout, stderr bytes.Buffer
	if code := run([]string{"import", "--agents", "bogus"}, &stdout, &stderr); code != 2 {
		t.Fatalf("expected exit 2 for unknown agent, got %d", code)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"import", "--unknown"}, &stdout, &stderr); code != 2 {
		t.Fatalf("expected exit 2 for unknown flag, got %d", code)
	}

	// No active brain and no --target -> exit 1 with helpful error.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"import"}, &stdout, &stderr); code != 1 {
		t.Fatalf("expected exit 1 without active brain or --target, got %d", code)
	}
	if !strings.Contains(stderr.String(), "--target") {
		t.Fatalf("expected error message mentioning --target, got: %s", stderr.String())
	}
}
