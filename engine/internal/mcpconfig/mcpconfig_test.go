package mcpconfig

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/syncer"
)

func TestInstallAndUninstall_ProjectAllAgents(t *testing.T) {
	projectDir := t.TempDir()

	res, err := Install(InstallOptions{
		Scope:     syncer.ScopeProject,
		TargetDir: projectDir,
		Agents:    syncer.DefaultAgents,
		Command:   "relic",
	})
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	if len(res.Changes) != 4 {
		t.Fatalf("expected 4 changes, got %d", len(res.Changes))
	}

	expectedPaths := map[syncer.Agent]string{
		syncer.AgentClaude:      filepath.Join(projectDir, ".mcp.json"),
		syncer.AgentCursor:      filepath.Join(projectDir, ".cursor", "mcp.json"),
		syncer.AgentCodex:       filepath.Join(projectDir, ".codex", "config.toml"),
		syncer.AgentAntigravity: filepath.Join(projectDir, ".gemini", "settings.json"),
	}

	for _, ch := range res.Changes {
		if ch.Action != ActionCreate {
			t.Errorf("agent %s: expected ActionCreate, got %s", ch.Agent, ch.Action)
		}
		if ch.Path != expectedPaths[ch.Agent] {
			t.Errorf("agent %s: got path %q, want %q", ch.Agent, ch.Path, expectedPaths[ch.Agent])
		}
	}

	// Verify JSON configs are read-only by default (no --allow-writes).
	for _, agent := range []syncer.Agent{syncer.AgentClaude, syncer.AgentCursor, syncer.AgentAntigravity} {
		data, err := os.ReadFile(expectedPaths[agent])
		if err != nil {
			t.Fatalf("read %s config: %v", agent, err)
		}
		var doc map[string]any
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatalf("unmarshal %s config: %v", agent, err)
		}
		servers := doc["mcpServers"].(map[string]any)
		relic := servers["relic"].(map[string]any)
		if relic["command"] != "relic" {
			t.Errorf("%s: expected command 'relic', got %v", agent, relic["command"])
		}
		args := toStringSlice(t, relic["args"])
		if !slices.Equal(args, []string{"mcp"}) {
			t.Errorf("%s: expected args [mcp], got %v", agent, args)
		}
	}

	// Verify Codex TOML config.
	codexBytes, err := os.ReadFile(expectedPaths[syncer.AgentCodex])
	if err != nil {
		t.Fatalf("read codex config: %v", err)
	}
	wantCodex := "[mcp_servers.relic]\ncommand = \"relic\"\nargs = [\"mcp\"]\n"
	if string(codexBytes) != wantCodex {
		t.Fatalf("codex config mismatch:\ngot:\n%s\nwant:\n%s", string(codexBytes), wantCodex)
	}

	// Idempotency: running Install a second time produces ActionUnchanged and identical bytes.
	snapshots := make(map[string][]byte, len(expectedPaths))
	for _, p := range expectedPaths {
		b, _ := os.ReadFile(p)
		snapshots[p] = b
	}
	res2, err := Install(InstallOptions{
		Scope:     syncer.ScopeProject,
		TargetDir: projectDir,
		Agents:    syncer.DefaultAgents,
		Command:   "relic",
	})
	if err != nil {
		t.Fatalf("second Install failed: %v", err)
	}
	for _, ch := range res2.Changes {
		if ch.Action != ActionUnchanged {
			t.Errorf("second install agent %s: expected ActionUnchanged, got %s", ch.Agent, ch.Action)
		}
		after, _ := os.ReadFile(ch.Path)
		if !bytes.Equal(snapshots[ch.Path], after) {
			t.Errorf("second install drifted %s:\nbefore:\n%s\nafter:\n%s", ch.Path, snapshots[ch.Path], after)
		}
	}

	// Uninstall deletes all 4 files since no other keys exist.
	ures, err := Uninstall(UninstallOptions{
		Scope:     syncer.ScopeProject,
		TargetDir: projectDir,
		Agents:    syncer.DefaultAgents,
	})
	if err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	for _, ch := range ures.Changes {
		if ch.Action != ActionDelete {
			t.Errorf("uninstall agent %s: expected ActionDelete, got %s", ch.Agent, ch.Action)
		}
		if _, err := os.Stat(ch.Path); !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted, stat err=%v", ch.Path, err)
		}
	}
}

func TestInstallAndUninstall_GlobalScopeAndFlags(t *testing.T) {
	homeDir := t.TempDir()

	res, err := Install(InstallOptions{
		Scope:       syncer.ScopeGlobal,
		HomeDir:     homeDir,
		Agents:      []syncer.Agent{syncer.AgentClaude, syncer.AgentCodex},
		Source:      "owner/my-brain",
		Branch:      "work",
		AllowWrites: true,
		Command:     `C:\Users\dev\go\bin\relic.exe`,
	})
	if err != nil {
		t.Fatalf("global Install failed: %v", err)
	}
	if len(res.Changes) != 2 {
		t.Fatalf("expected 2 changes, got %d", len(res.Changes))
	}

	claudePath := filepath.Join(homeDir, ".claude.json")
	codexPath := filepath.Join(homeDir, ".codex", "config.toml")
	if res.Changes[0].Path != claudePath || res.Changes[1].Path != codexPath {
		t.Fatalf("unexpected global paths: %+v", res.Changes)
	}

	// Verify cursor and antigravity configs were NOT created.
	if _, err := os.Stat(filepath.Join(homeDir, ".cursor", "mcp.json")); !os.IsNotExist(err) {
		t.Fatalf("cursor config should not have been created")
	}
	if _, err := os.Stat(filepath.Join(homeDir, ".gemini", "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("gemini config should not have been created")
	}

	// Verify Claude JSON contains Windows path and all runtime flags.
	claudeData, err := os.ReadFile(claudePath)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(claudeData, &doc); err != nil {
		t.Fatal(err)
	}
	relic := doc["mcpServers"].(map[string]any)["relic"].(map[string]any)
	if relic["command"] != `C:\Users\dev\go\bin\relic.exe` {
		t.Fatalf("unexpected command: %v", relic["command"])
	}
	wantArgs := []string{"mcp", "--source", "owner/my-brain", "--branch", "work", "--allow-writes"}
	if gotArgs := toStringSlice(t, relic["args"]); !slices.Equal(gotArgs, wantArgs) {
		t.Fatalf("args = %v, want %v", gotArgs, wantArgs)
	}

	// Verify Codex TOML properly escaped Windows backslashes.
	codexData, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(codexData), `command = "C:\\Users\\dev\\go\\bin\\relic.exe"`) {
		t.Fatalf("expected escaped Windows path in TOML, got:\n%s", string(codexData))
	}
	if !strings.Contains(string(codexData), `args = ["mcp", "--source", "owner/my-brain", "--branch", "work", "--allow-writes"]`) {
		t.Fatalf("expected args in TOML, got:\n%s", string(codexData))
	}
}

func TestInstallAndUninstall_PreservesThirdPartyEntries(t *testing.T) {
	projectDir := t.TempDir()

	// Seed existing JSON config with another MCP server and unrelated top-level settings.
	geminiPath := filepath.Join(projectDir, ".gemini", "settings.json")
	writeFile(t, geminiPath, `{
  "theme": "dark",
  "mcpServers": {
    "github": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-github"]
    }
  }
}
`)

	// Seed existing Codex TOML with top-level keys, comments, multi-line array, and another MCP server.
	codexPath := filepath.Join(projectDir, ".codex", "config.toml")
	existingCodex := `# User Codex configuration
model = "o3"

[mcp_servers.github]
command = "npx"
args = [
  "-y",
  "@modelcontextprotocol/server-github",
]

[tools]
web_search = true
`
	writeFile(t, codexPath, existingCodex)

	// Install for antigravity and codex.
	res, err := Install(InstallOptions{
		Scope:     syncer.ScopeProject,
		TargetDir: projectDir,
		Agents:    []syncer.Agent{syncer.AgentAntigravity, syncer.AgentCodex},
		Command:   "relic",
	})
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	for _, ch := range res.Changes {
		if ch.Action != ActionUpdate {
			t.Errorf("agent %s: expected ActionUpdate, got %s", ch.Agent, ch.Action)
		}
	}

	// Verify JSON preserved theme and github server.
	geminiData, _ := os.ReadFile(geminiPath)
	var doc map[string]any
	if err := json.Unmarshal(geminiData, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["theme"] != "dark" {
		t.Fatalf("lost top-level 'theme' key: %v", doc)
	}
	servers := doc["mcpServers"].(map[string]any)
	if _, ok := servers["github"]; !ok {
		t.Fatalf("lost third-party 'github' MCP server: %v", servers)
	}
	if _, ok := servers["relic"]; !ok {
		t.Fatalf("missing 'relic' MCP server: %v", servers)
	}

	// Verify Codex TOML preserved comments, model, github server, and tools section.
	codexData, _ := os.ReadFile(codexPath)
	codexStr := string(codexData)
	for _, want := range []string{
		`# User Codex configuration`,
		`model = "o3"`,
		`[mcp_servers.github]`,
		`"@modelcontextprotocol/server-github"`,
		`[tools]`,
		`web_search = true`,
		`[mcp_servers.relic]`,
	} {
		if !strings.Contains(codexStr, want) {
			t.Fatalf("codex config missing %q:\n%s", want, codexStr)
		}
	}

	// Update relic flags in place without duplicating [mcp_servers.relic].
	_, err = Install(InstallOptions{
		Scope:       syncer.ScopeProject,
		TargetDir:   projectDir,
		Agents:      []syncer.Agent{syncer.AgentCodex},
		AllowWrites: true,
		Command:     "relic",
	})
	if err != nil {
		t.Fatalf("update Install failed: %v", err)
	}
	codexUpdated, _ := os.ReadFile(codexPath)
	if count := strings.Count(string(codexUpdated), "[mcp_servers.relic]"); count != 1 {
		t.Fatalf("expected exactly 1 [mcp_servers.relic] section, got %d:\n%s", count, string(codexUpdated))
	}
	if !strings.Contains(string(codexUpdated), `"--allow-writes"`) {
		t.Fatalf("expected updated --allow-writes arg:\n%s", string(codexUpdated))
	}

	// Uninstall removes only relic and keeps files intact with other entries.
	ures, err := Uninstall(UninstallOptions{
		Scope:     syncer.ScopeProject,
		TargetDir: projectDir,
		Agents:    []syncer.Agent{syncer.AgentAntigravity, syncer.AgentCodex},
	})
	if err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	for _, ch := range ures.Changes {
		if ch.Action != ActionRemove {
			t.Errorf("agent %s: expected ActionRemove, got %s", ch.Agent, ch.Action)
		}
	}

	// Verify JSON still has theme and github, without relic.
	geminiAfter, err := os.ReadFile(geminiPath)
	if err != nil {
		t.Fatalf("gemini settings should still exist: %v", err)
	}
	var docAfter map[string]any
	if err := json.Unmarshal(geminiAfter, &docAfter); err != nil {
		t.Fatal(err)
	}
	if docAfter["theme"] != "dark" {
		t.Fatalf("theme lost after uninstall")
	}
	serversAfter := docAfter["mcpServers"].(map[string]any)
	if _, ok := serversAfter["github"]; !ok {
		t.Fatalf("github server lost after uninstall")
	}
	if _, ok := serversAfter["relic"]; ok {
		t.Fatalf("relic server should have been removed")
	}

	// Verify Codex TOML still has original entries without relic.
	codexAfter, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatalf("codex config should still exist: %v", err)
	}
	if strings.Contains(string(codexAfter), "relic") {
		t.Fatalf("relic should have been removed from codex config:\n%s", string(codexAfter))
	}
	if !strings.Contains(string(codexAfter), "[mcp_servers.github]") || !strings.Contains(string(codexAfter), "web_search = true") {
		t.Fatalf("unrelated codex entries lost after uninstall:\n%s", string(codexAfter))
	}
}

func TestDryRun_DoesNotMutateDisk(t *testing.T) {
	projectDir := t.TempDir()
	initGitRepo(t, projectDir)

	res, err := Install(InstallOptions{
		Scope:     syncer.ScopeProject,
		TargetDir: projectDir,
		Agents:    syncer.DefaultAgents,
		Exclude:   true,
		DryRun:    true,
		Command:   "relic",
	})
	if err != nil {
		t.Fatalf("Install dry-run failed: %v", err)
	}
	if !res.DryRun {
		t.Fatalf("expected DryRun=true")
	}
	if len(res.Changes) != 4 {
		t.Fatalf("expected 4 planned changes, got %d", len(res.Changes))
	}
	if len(res.ExcludeEntries) != 4 {
		t.Fatalf("expected 4 planned exclude entries, got %v", res.ExcludeEntries)
	}
	for _, ch := range res.Changes {
		if _, err := os.Stat(ch.Path); !os.IsNotExist(err) {
			t.Fatalf("dry-run should not have created %s", ch.Path)
		}
	}
	excludeData, _ := os.ReadFile(filepath.Join(projectDir, ".git", "info", "exclude"))
	if strings.Contains(string(excludeData), "relic:mcp:start") {
		t.Fatalf("dry-run should not have modified .git/info/exclude")
	}
}

func TestExclude_ProjectScopeAndUninstallCleanup(t *testing.T) {
	projectDir := t.TempDir()
	initGitRepo(t, projectDir)

	// Pre-populate .git/info/exclude with existing syncer and memory blocks.
	excludePath := filepath.Join(projectDir, ".git", "info", "exclude")
	writeFile(t, excludePath, "# existing comment\n# relic:start\nCLAUDE.md\n# relic:end\n")

	res, err := Install(InstallOptions{
		Scope:     syncer.ScopeProject,
		TargetDir: projectDir,
		Agents:    syncer.DefaultAgents,
		Exclude:   true,
		Command:   "relic",
	})
	if err != nil {
		t.Fatalf("Install --exclude failed: %v", err)
	}
	if res.ExcludeFile == "" || len(res.ExcludeEntries) != 4 {
		t.Fatalf("expected 4 exclude entries, got file=%q entries=%v", res.ExcludeFile, res.ExcludeEntries)
	}

	gotExclude, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	s := string(gotExclude)
	for _, want := range []string{
		"# relic:start",
		"CLAUDE.md",
		"# relic:end",
		"# relic:mcp:start",
		".mcp.json",
		".cursor/mcp.json",
		".codex/config.toml",
		".gemini/settings.json",
		"# relic:mcp:end",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("exclude file missing %q:\n%s", want, s)
		}
	}

	// Uninstall cleans up MCP exclude block while preserving syncer block.
	ures, err := Uninstall(UninstallOptions{
		Scope:     syncer.ScopeProject,
		TargetDir: projectDir,
		Agents:    syncer.DefaultAgents,
	})
	if err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	if !ures.ExcludeCleaned {
		t.Fatalf("expected ExcludeCleaned=true")
	}
	afterExclude, _ := os.ReadFile(excludePath)
	if strings.Contains(string(afterExclude), "relic:mcp:start") {
		t.Fatalf("MCP exclude block should have been removed:\n%s", string(afterExclude))
	}
	if !strings.Contains(string(afterExclude), "CLAUDE.md") {
		t.Fatalf("syncer exclude block should have been preserved:\n%s", string(afterExclude))
	}
}

func TestSymlinkProtection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}

	// 1. Symlinked config file.
	projectDir := t.TempDir()
	outsideFile := filepath.Join(t.TempDir(), "outside.json")
	writeFile(t, outsideFile, `{"outside": true}`+"\n")
	if err := os.Symlink(outsideFile, filepath.Join(projectDir, ".mcp.json")); err != nil {
		t.Fatal(err)
	}

	_, err := Install(InstallOptions{
		Scope:     syncer.ScopeProject,
		TargetDir: projectDir,
		Agents:    []syncer.Agent{syncer.AgentClaude},
		Command:   "relic",
	})
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink error for symlinked file, got: %v", err)
	}
	gotOutside, _ := os.ReadFile(outsideFile)
	if string(gotOutside) != "{\"outside\": true}\n" {
		t.Fatalf("outside symlink target was modified: %q", string(gotOutside))
	}

	// 2. Symlinked parent directory.
	projectDir2 := t.TempDir()
	outsideDir := t.TempDir()
	if err := os.Symlink(outsideDir, filepath.Join(projectDir2, ".cursor")); err != nil {
		t.Fatal(err)
	}

	_, err = Install(InstallOptions{
		Scope:     syncer.ScopeProject,
		TargetDir: projectDir2,
		Agents:    []syncer.Agent{syncer.AgentCursor},
		Command:   "relic",
	})
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink error for symlinked dir, got: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(outsideDir, "mcp.json")); !os.IsNotExist(statErr) {
		t.Fatalf("mcp.json should not have been created inside symlinked parent dir")
	}
}

func TestMalformedConfigSafety(t *testing.T) {
	// 1. Malformed JSON.
	projectDir := t.TempDir()
	badJSONPath := filepath.Join(projectDir, ".mcp.json")
	badJSON := `{"mcpServers": {`
	writeFile(t, badJSONPath, badJSON)

	_, err := Install(InstallOptions{
		Scope:     syncer.ScopeProject,
		TargetDir: projectDir,
		Agents:    []syncer.Agent{syncer.AgentClaude},
		Command:   "relic",
	})
	if err == nil || !errorMentionsPath(err, badJSONPath) {
		t.Fatalf("expected error mentioning %q, got: %v", badJSONPath, err)
	}
	afterJSON, _ := os.ReadFile(badJSONPath)
	if string(afterJSON) != badJSON {
		t.Fatalf("malformed JSON file was overwritten: %q", string(afterJSON))
	}

	// 2. Malformed TOML.
	badTOMLPath := filepath.Join(projectDir, ".codex", "config.toml")
	badTOML := "[mcp_servers.broken\ncommand = \"foo\"\n"
	writeFile(t, badTOMLPath, badTOML)

	_, err = Install(InstallOptions{
		Scope:     syncer.ScopeProject,
		TargetDir: projectDir,
		Agents:    []syncer.Agent{syncer.AgentCodex},
		Command:   "relic",
	})
	if err == nil || !errorMentionsPath(err, badTOMLPath) {
		t.Fatalf("expected error mentioning %q, got: %v", badTOMLPath, err)
	}
	afterTOML, _ := os.ReadFile(badTOMLPath)
	if string(afterTOML) != badTOML {
		t.Fatalf("malformed TOML file was overwritten: %q", string(afterTOML))
	}

	// 3. Windows-style backslash paths in malformed config errors.
	winJSONPath := `C:\Users\dev\.mcp.json`
	if _, _, err := mergeJSONConfig(winJSONPath, []byte(badJSON), true, "relic", []string{"mcp"}); err == nil || !errorMentionsPath(err, winJSONPath) {
		t.Fatalf("expected JSON error mentioning %q, got: %v", winJSONPath, err)
	}
	winTOMLPath := `C:\Users\dev\.codex\config.toml`
	if _, _, err := mergeCodexTOML(winTOMLPath, badTOML, "relic", []string{"mcp"}); err == nil || !errorMentionsPath(err, winTOMLPath) {
		t.Fatalf("expected TOML error mentioning %q, got: %v", winTOMLPath, err)
	}
}

func errorMentionsPath(err error, path string) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, path) || strings.Contains(msg, strconv.Quote(path))
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	if out, err := exec.Command("git", "-C", dir, "init").CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, string(out))
	}
}

func toStringSlice(t *testing.T, v any) []string {
	t.Helper()
	raw, ok := v.([]any)
	if !ok {
		t.Fatalf("expected []any, got %T", v)
	}
	out := make([]string, len(raw))
	for i, item := range raw {
		s, ok := item.(string)
		if !ok {
			t.Fatalf("expected string at %d, got %T", i, item)
		}
		out[i] = s
	}
	return out
}
