package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCLI_MCPInstallDryRunAndUninstall(t *testing.T) {
	projectDir := t.TempDir()
	if out, err := exec.Command("git", "-C", projectDir, "init").CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, string(out))
	}

	origWD, _ := os.Getwd()
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	// 1. Dry-run preview creates no files.
	var stdout, stderr bytes.Buffer
	if code := run([]string{"mcp", "install", "--dry-run", "--exclude"}, &stdout, &stderr); code != 0 {
		t.Fatalf("mcp install --dry-run exit = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Dry-run MCP install plan") {
		t.Fatalf("expected dry-run header, got:\n%s", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".mcp.json")); !os.IsNotExist(err) {
		t.Fatalf("dry-run should not have created .mcp.json")
	}

	// 2. Real install across all four agents with --exclude.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"mcp", "install", "--exclude"}, &stdout, &stderr); code != 0 {
		t.Fatalf("mcp install exit = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Installed Relic MCP server (scope: project)") {
		t.Fatalf("unexpected install output:\n%s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "Excluded 4 path(s)") {
		t.Fatalf("expected exclude confirmation, got:\n%s", stdout.String())
	}

	// Verify all 4 files exist.
	for _, rel := range []string{
		".mcp.json",
		filepath.Join(".cursor", "mcp.json"),
		filepath.Join(".codex", "config.toml"),
		filepath.Join(".gemini", "settings.json"),
	} {
		if _, err := os.Stat(filepath.Join(projectDir, rel)); err != nil {
			t.Fatalf("expected %s to exist: %v", rel, err)
		}
	}

	// 3. Re-running with same flags is idempotent (unchanged).
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"mcp", "install"}, &stdout, &stderr); code != 0 {
		t.Fatalf("second mcp install exit = %d, stderr = %s", code, stderr.String())
	}
	if strings.Count(stdout.String(), "unchanged ") != 4 {
		t.Fatalf("expected 4 unchanged entries on re-run, got:\n%s", stdout.String())
	}

	// 4. Uninstall removes all 4 files and cleans .git/info/exclude.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"mcp", "uninstall"}, &stdout, &stderr); code != 0 {
		t.Fatalf("mcp uninstall exit = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "cleaned Relic MCP entries") {
		t.Fatalf("expected exclude cleanup message, got:\n%s", stdout.String())
	}
	for _, rel := range []string{
		".mcp.json",
		filepath.Join(".cursor", "mcp.json"),
		filepath.Join(".codex", "config.toml"),
		filepath.Join(".gemini", "settings.json"),
	} {
		if _, err := os.Stat(filepath.Join(projectDir, rel)); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be deleted after uninstall", rel)
		}
	}
}

func TestCLI_MCPInstallGlobalSelectedAgentsAllowWrites(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)

	var stdout, stderr bytes.Buffer
	code := run([]string{
		"mcp", "install",
		"--global",
		"--agents", "claude,codex",
		"--source", "owner/my-brain",
		"-b", "work",
		"--allow-writes",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("global mcp install exit = %d, stderr = %s", code, stderr.String())
	}

	claudePath := filepath.Join(homeDir, ".claude.json")
	codexPath := filepath.Join(homeDir, ".codex", "config.toml")

	claudeBytes, err := os.ReadFile(claudePath)
	if err != nil {
		t.Fatalf("read %s: %v", claudePath, err)
	}
	var doc map[string]any
	if err := json.Unmarshal(claudeBytes, &doc); err != nil {
		t.Fatal(err)
	}
	relic := doc["mcpServers"].(map[string]any)["relic"].(map[string]any)
	rawArgs := relic["args"].([]any)
	var gotArgs []string
	for _, a := range rawArgs {
		gotArgs = append(gotArgs, a.(string))
	}
	want := "mcp --source owner/my-brain --branch work --allow-writes"
	if strings.Join(gotArgs, " ") != want {
		t.Fatalf("claude args = %q, want %q", strings.Join(gotArgs, " "), want)
	}

	codexBytes, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatalf("read %s: %v", codexPath, err)
	}
	if !strings.Contains(string(codexBytes), `"--allow-writes"`) {
		t.Fatalf("codex config missing --allow-writes:\n%s", string(codexBytes))
	}

	// Cursor and Antigravity should be untouched.
	if _, err := os.Stat(filepath.Join(homeDir, ".cursor", "mcp.json")); !os.IsNotExist(err) {
		t.Fatalf("cursor config should not exist")
	}
	if _, err := os.Stat(filepath.Join(homeDir, ".gemini", "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("gemini config should not exist")
	}
}

func TestCLI_MCPInstallGeminiAliasAndErrorHandling(t *testing.T) {
	projectDir := t.TempDir()
	origWD, _ := os.Getwd()
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	// 1. gemini alias maps to .gemini/settings.json.
	var stdout, stderr bytes.Buffer
	if code := run([]string{"mcp", "install", "--agents", "gemini"}, &stdout, &stderr); code != 0 {
		t.Fatalf("mcp install --agents gemini exit = %d, stderr = %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".gemini", "settings.json")); err != nil {
		t.Fatalf("expected .gemini/settings.json: %v", err)
	}

	// 2. Malformed JSON exits non-zero and leaves file unchanged.
	badPath := filepath.Join(projectDir, ".mcp.json")
	if err := os.WriteFile(badPath, []byte("{bad json"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"mcp", "install", "--agents", "claude"}, &stdout, &stderr); code == 0 {
		t.Fatalf("expected non-zero exit for malformed JSON")
	}
	if !strings.Contains(stderr.String(), ".mcp.json") {
		t.Fatalf("expected error mentioning .mcp.json, got: %s", stderr.String())
	}
	gotBad, _ := os.ReadFile(badPath)
	if string(gotBad) != "{bad json" {
		t.Fatalf("malformed file was modified: %q", string(gotBad))
	}

	// 3. Symlink exits non-zero on Unix.
	if runtime.GOOS != "windows" {
		symDir := t.TempDir()
		outside := filepath.Join(t.TempDir(), "target.json")
		_ = os.WriteFile(outside, []byte("{}\n"), 0o644)
		_ = os.Symlink(outside, filepath.Join(symDir, ".mcp.json"))
		if err := os.Chdir(symDir); err != nil {
			t.Fatal(err)
		}
		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"mcp", "install", "--agents", "claude"}, &stdout, &stderr); code == 0 {
			t.Fatalf("expected non-zero exit for symlinked config")
		}
		if !strings.Contains(stderr.String(), "symlink") {
			t.Fatalf("expected symlink error, got: %s", stderr.String())
		}
	}

	// 4. Help flags succeed and preserve bare `relic mcp --help`.
	for _, args := range [][]string{
		{"mcp", "--help"},
		{"mcp", "install", "--help"},
		{"mcp", "uninstall", "--help"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("relic %v exit = %d, stderr = %s", args, code, stderr.String())
		}
	}
}
