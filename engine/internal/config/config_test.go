package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSource_BranchesSubpathsAndSecurity(t *testing.T) {
	relicHome := t.TempDir()
	t.Setenv("RELIC_HOME", relicHome)

	tests := []struct {
		name         string
		input        string
		branchFlag   string
		wantName     string
		wantBranch   string
		wantSubpath  string
		wantCloneURL string
		wantRemote   bool
		wantErr      bool
	}{
		{
			name:         "github https url",
			input:        "https://github.com/NCG77/Relic",
			wantName:     "NCG77/Relic",
			wantCloneURL: "https://github.com/NCG77/Relic.git",
			wantRemote:   true,
		},
		{
			name:         "github tree branch and subpath",
			input:        "https://github.com/NCG77/Relic/tree/work/starter-brain",
			wantName:     "NCG77/Relic@work/starter-brain",
			wantBranch:   "work",
			wantSubpath:  "starter-brain",
			wantCloneURL: "https://github.com/NCG77/Relic.git",
			wantRemote:   true,
		},
		{
			name:         "slug with inline branch",
			input:        "NCG77/my-brain@feat/go",
			wantName:     "NCG77/my-brain@feat/go",
			wantBranch:   "feat/go",
			wantCloneURL: "https://github.com/NCG77/my-brain.git",
			wantRemote:   true,
		},
		{
			name:         "branch flag overrides inline branch",
			input:        "NCG77/my-brain@old",
			branchFlag:   "new-branch",
			wantName:     "NCG77/my-brain@new-branch",
			wantBranch:   "new-branch",
			wantCloneURL: "https://github.com/NCG77/my-brain.git",
			wantRemote:   true,
		},
		{
			name:         "github ssh url",
			input:        "git@github.com:NCG77/Relic.git",
			wantName:     "NCG77/Relic",
			wantCloneURL: "https://github.com/NCG77/Relic.git",
			wantRemote:   true,
		},
		{name: "reject insecure http", input: "http://github.com/NCG77/Relic", wantErr: true},
		{name: "reject non-github host", input: "https://evil.example/NCG77/Relic", wantErr: true},
		{name: "reject ext protocol", input: "ext::sh -c id", wantErr: true},
		{name: "reject fd protocol", input: "fd::0", wantErr: true},
		{name: "reject leading dash source", input: "--upload-pack=evil", wantErr: true},
		{name: "reject path traversal subpath", input: "https://github.com/NCG77/Relic/tree/main/../../etc", wantErr: true},
		{name: "reject branch option injection", input: "NCG77/Relic", branchFlag: "--upload-pack=evil", wantErr: true},
		{name: "reject branch double dots", input: "NCG77/Relic", branchFlag: "main..other", wantErr: true},
		{name: "reject owner starting with dash", input: "-evil/repo", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			parsed, err := ParseSource(tc.input, tc.branchFlag)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q (branch=%q), got %+v", tc.input, tc.branchFlag, parsed)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSource(%q) unexpected error: %v", tc.input, err)
			}
			if parsed.Name != tc.wantName || parsed.Branch != tc.wantBranch ||
				parsed.Subpath != tc.wantSubpath || parsed.CloneURL != tc.wantCloneURL ||
				parsed.IsRemote != tc.wantRemote {
				t.Fatalf("unexpected ParseSource result: %+v", parsed)
			}
		})
	}

	b1, err := ParseSource("NCG77/my-brain@feat/a", "")
	if err != nil {
		t.Fatal(err)
	}
	b2, err := ParseSource("NCG77/my-brain@feat-a", "")
	if err != nil {
		t.Fatal(err)
	}
	if b1.LocalPath == b2.LocalPath {
		t.Fatalf("branch cache paths collided: %s", b1.LocalPath)
	}
	if strings.Contains(filepath.Base(b1.LocalPath), "/") {
		t.Fatalf("cache dir base must not contain slash: %s", b1.LocalPath)
	}
}

func TestResolveBrainSubdir_AutoDetectAndEscapeGuard(t *testing.T) {
	root := t.TempDir()
	starterDir := filepath.Join(root, "starter-brain")
	if err := os.MkdirAll(starterDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(starterDir, "AGENTS.md"), []byte("# Starter\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	resolved, err := ResolveBrainSubdir(root, "")
	if err != nil {
		t.Fatalf("ResolveBrainSubdir auto-detect error: %v", err)
	}
	realStarter, _ := filepath.EvalSymlinks(starterDir)
	if resolved != realStarter {
		t.Fatalf("resolved = %q, want %q", resolved, realStarter)
	}

	if _, err := ResolveBrainSubdir(root, "../escape"); err == nil {
		t.Fatal("expected error for escaping subpath")
	}
}

func TestConfig_SaveLoadAndActiveEntry(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ActiveEntry(cfg); err == nil {
		t.Fatal("expected error when no active brain is configured")
	}

	cfg.ActiveBrain = "local"
	cfg.Brains["local"] = BrainEntry{Name: "local", Source: "/tmp/local", LocalPath: "/tmp/local"}
	if err := Save(cfg); err != nil {
		t.Fatal(err)
	}

	reloaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	active, err := ActiveEntry(reloaded)
	if err != nil || active.LocalPath != "/tmp/local" {
		t.Fatalf("unexpected active entry: %+v err=%v", active, err)
	}
}
