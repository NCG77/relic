package config

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }
func agentsPtr(a ...string) *AgentList {
	list := AgentList(a)
	return &list
}

func TestConfig_SyncDefaultsRoundTripAndBackwardCompat(t *testing.T) {
	relicHome := t.TempDir()
	t.Setenv("RELIC_HOME", relicHome)

	// Legacy config.json without sync_defaults must continue to load cleanly.
	legacyJSON := `{"active_brain":"my-brain","brains":{"my-brain":{"name":"my-brain","source":"/tmp/brain","local_path":"/tmp/brain","is_remote":false}}}`
	if err := os.WriteFile(filepath.Join(relicHome, "config.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load legacy config failed: %v", err)
	}
	if cfg.SyncDefaults != nil {
		t.Fatalf("expected nil SyncDefaults for legacy config, got %+v", cfg.SyncDefaults)
	}

	// Save with SyncDefaults and reload.
	cfg.SyncDefaults = &SyncDefaults{
		Scope:           strPtr("project"),
		Agents:          agentsPtr("claude", "codex"),
		Profile:         strPtr("security"),
		ProjectName:     strPtr("demo-app"),
		Exclude:         boolPtr(true),
		NoProjectMemory: boolPtr(true),
		Source:          strPtr("NCG77/relic"),
		Branch:          strPtr("work"),
	}
	if err := Save(cfg); err != nil {
		t.Fatalf("Save config with sync_defaults failed: %v", err)
	}

	reloaded, err := Load()
	if err != nil {
		t.Fatalf("Load round-tripped config failed: %v", err)
	}
	if reloaded.SyncDefaults == nil {
		t.Fatal("expected SyncDefaults to round-trip")
	}
	if *reloaded.SyncDefaults.Scope != "project" ||
		!slices.Equal([]string(*reloaded.SyncDefaults.Agents), []string{"claude", "codex"}) ||
		*reloaded.SyncDefaults.Profile != "security" ||
		*reloaded.SyncDefaults.ProjectName != "demo-app" ||
		!*reloaded.SyncDefaults.Exclude ||
		!*reloaded.SyncDefaults.NoProjectMemory ||
		*reloaded.SyncDefaults.Source != "NCG77/relic" ||
		*reloaded.SyncDefaults.Branch != "work" {
		t.Fatalf("SyncDefaults mismatch after round-trip: %+v", reloaded.SyncDefaults)
	}
}

func TestResolveSyncDefaults_LayerPrecedenceAndOverrides(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())
	projectDir := t.TempDir()

	global := &SyncDefaults{
		Scope:           strPtr("global"),
		Agents:          agentsPtr("claude"),
		Profile:         strPtr("global-prof"),
		ProjectName:     strPtr("global-proj"),
		Exclude:         boolPtr(true),
		NoProjectMemory: boolPtr(true),
		Source:          strPtr("NCG77/global-brain"),
		Branch:          strPtr("main"),
	}

	// Repo config overrides scope, agents, profile, source; leaves exclude=true & no_project_memory=true from global.
	repoCfgPath := filepath.Join(projectDir, ".relic", "config.json")
	if err := os.MkdirAll(filepath.Dir(repoCfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	repoJSON := `{
		"scope": "project",
		"agents": ["claude", "cursor"],
		"profile": "team-prof",
		"project_name": "team-proj",
		"source": "NCG77/team-brain"
	}`
	if err := os.WriteFile(repoCfgPath, []byte(repoJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	// Local config overrides agents (comma string), clears profile to "", flips exclude to false, overrides branch.
	localCfgPath := filepath.Join(projectDir, ".relic", "config.local.json")
	localJSON := `{
		"agents": "codex, gemini",
		"profile": "",
		"exclude": false,
		"no_project_memory": false,
		"branch": "personal"
	}`
	if err := os.WriteFile(localCfgPath, []byte(localJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	resolved, err := ResolveSyncDefaults(global, projectDir, "")
	if err != nil {
		t.Fatalf("ResolveSyncDefaults failed: %v", err)
	}

	if resolved.Scope != "project" {
		t.Errorf("Scope = %q, want project", resolved.Scope)
	}
	if !slices.Equal(resolved.Agents, []string{"codex", "antigravity"}) {
		t.Errorf("Agents = %v, want [codex antigravity]", resolved.Agents)
	}
	if resolved.Profile != "" {
		t.Errorf("Profile = %q, want empty (cleared by local)", resolved.Profile)
	}
	if resolved.ProjectName != "team-proj" {
		t.Errorf("ProjectName = %q, want team-proj", resolved.ProjectName)
	}
	if resolved.Exclude {
		t.Errorf("Exclude = true, want false (overridden by local)")
	}
	if resolved.NoProjectMemory {
		t.Errorf("NoProjectMemory = true, want false (overridden by local)")
	}
	if resolved.Source != "NCG77/team-brain" {
		t.Errorf("Source = %q, want NCG77/team-brain", resolved.Source)
	}
	if resolved.Branch != "personal" {
		t.Errorf("Branch = %q, want personal", resolved.Branch)
	}
}

func TestResolveSyncDefaults_ExplicitConfigReplacesAutoDiscovery(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())
	projectDir := t.TempDir()

	// Create auto-discovered project files that should be IGNORED when explicitConfigPath is given.
	repoCfgPath := filepath.Join(projectDir, ".relic", "config.json")
	if err := os.MkdirAll(filepath.Dir(repoCfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(repoCfgPath, []byte(`{"profile":"repo-ignored","exclude":true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	explicitPath := filepath.Join(t.TempDir(), "custom.json")
	if err := os.WriteFile(explicitPath, []byte(`{"agents":["codex"],"project_name":"custom-app"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	global := &SyncDefaults{
		Profile: strPtr("global-prof"),
		Exclude: boolPtr(false),
	}

	resolved, err := ResolveSyncDefaults(global, projectDir, explicitPath)
	if err != nil {
		t.Fatalf("ResolveSyncDefaults explicit failed: %v", err)
	}
	if resolved.Profile != "global-prof" {
		t.Errorf("Profile = %q, want global-prof (repo config must be ignored)", resolved.Profile)
	}
	if resolved.Exclude {
		t.Errorf("Exclude = true, want false (repo config must be ignored)")
	}
	if !slices.Equal(resolved.Agents, []string{"codex"}) {
		t.Errorf("Agents = %v, want [codex]", resolved.Agents)
	}
	if resolved.ProjectName != "custom-app" {
		t.Errorf("ProjectName = %q, want custom-app", resolved.ProjectName)
	}

	// Missing explicit config path must fail.
	_, err = ResolveSyncDefaults(global, projectDir, filepath.Join(t.TempDir(), "does-not-exist.json"))
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found error for missing explicit config, got %v", err)
	}
}

func TestLoadSyncDefaultsFile_StrictDecodingAndValidation(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	tests := []struct {
		name       string
		content    string
		wantSubstr string
	}{
		{
			name:       "reject allow_scripts",
			content:    `{"allow_scripts": true}`,
			wantSubstr: "allow_scripts",
		},
		{
			name:       "reject force",
			content:    `{"force": true}`,
			wantSubstr: "force",
		},
		{
			name:       "reject unknown field typo",
			content:    `{"agnts": ["claude"]}`,
			wantSubstr: `unknown field "agnts"`,
		},
		{
			name:       "reject invalid scope",
			content:    `{"scope": "workspace"}`,
			wantSubstr: "unsupported sync scope",
		},
		{
			name:       "reject empty scope",
			content:    `{"scope": ""}`,
			wantSubstr: "unsupported sync scope",
		},
		{
			name:       "reject empty agents array",
			content:    `{"agents": []}`,
			wantSubstr: "agents must not be empty",
		},
		{
			name:       "reject unknown agent",
			content:    `{"agents": ["claude", "bogus"]}`,
			wantSubstr: `unknown agent "bogus"`,
		},
		{
			name:       "reject invalid branch",
			content:    `{"branch": "--upload-pack=evil"}`,
			wantSubstr: "invalid branch name",
		},
		{
			name:       "reject insecure http source",
			content:    `{"source": "http://github.com/NCG77/relic"}`,
			wantSubstr: "insecure http://",
		},
		{
			name:       "reject ext protocol source",
			content:    `{"source": "ext::sh -c id"}`,
			wantSubstr: "unsupported git transport",
		},
		{
			name:       "reject null top-level",
			content:    `null`,
			wantSubstr: "expected JSON object",
		},
		{
			name:       "reject trailing json",
			content:    `{"exclude": true} {"scope": "global"}`,
			wantSubstr: "trailing data",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := LoadSyncDefaultsFile(path, true)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantSubstr)
			}
			if !strings.Contains(err.Error(), strconv.Quote(path)) {
				t.Fatalf("error %q should include config file path %s", err.Error(), strconv.Quote(path))
			}
		})
	}
}

func TestLoadSyncDefaultsFile_RejectsSymlinkWhenRequested(t *testing.T) {
	dir := t.TempDir()
	realFile := filepath.Join(dir, "real.json")
	if err := os.WriteFile(realFile, []byte(`{"exclude": true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	linkFile := filepath.Join(dir, "link.json")
	if err := os.Symlink(realFile, linkFile); err != nil {
		t.Skipf("symlink creation unsupported: %v", err)
	}

	if _, err := LoadSyncDefaultsFile(linkFile, true); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink rejection error, got %v", err)
	}
	if _, err := LoadSyncDefaultsFile(linkFile, false); err != nil {
		t.Fatalf("expected explicit symlink load to succeed when rejectSymlink=false, got %v", err)
	}
}

func TestLoadGlobalConfig_RejectsUnknownFieldInSyncDefaults(t *testing.T) {
	relicHome := t.TempDir()
	t.Setenv("RELIC_HOME", relicHome)

	badGlobal := `{"active_brain":"","brains":{},"sync_defaults":{"allow_scripts":true}}`
	if err := os.WriteFile(filepath.Join(relicHome, "config.json"), []byte(badGlobal), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "allow_scripts") {
		t.Fatalf("expected allow_scripts rejection in global config.json, got %v", err)
	}
}
