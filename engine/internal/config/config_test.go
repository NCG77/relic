package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/testutil"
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
		{
			name:         "github ssh url with branch override",
			input:        "git@github.com:NCG77/Relic.git",
			branchFlag:   "personal",
			wantName:     "NCG77/Relic@personal",
			wantBranch:   "personal",
			wantCloneURL: "https://github.com/NCG77/Relic.git",
			wantRemote:   true,
		},
		{name: "reject empty source", input: "   ", wantErr: true},
		{name: "reject newline source", input: "NCG77/Relic\n", wantErr: true},
		{name: "reject unsupported scheme", input: "ftp://github.com/NCG77/Relic", wantErr: true},
		{name: "reject insecure http", input: "http://github.com/NCG77/Relic", wantErr: true},
		{name: "reject non-github host", input: "https://evil.example/NCG77/Relic", wantErr: true},
		{name: "reject unsupported github path", input: "https://github.com/NCG77/Relic/blob/main/README.md", wantErr: true},
		{name: "reject ext protocol", input: "ext::sh -c id", wantErr: true},
		{name: "reject fd protocol", input: "fd::0", wantErr: true},
		{name: "reject git helper protocol", input: "git::https://github.com/NCG77/Relic", wantErr: true},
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

func TestValidateBranchAndSubpath(t *testing.T) {
	badBranches := []string{"-bad", "/leading", "trailing/", "foo.lock", ".hidden", "trail.", "a..b", "a@{0}", "a//b", "has space", "a?b", "a*b", "a[b", "a~b", "a^b", "a:b", `a\b`}
	for _, br := range badBranches {
		if err := ValidateBranch(br); err == nil {
			t.Errorf("ValidateBranch(%q) expected error", br)
		}
	}
	for _, ok := range []string{"", "main", "work", "feat/go-v2", "release_1.0"} {
		if err := ValidateBranch(ok); err != nil {
			t.Errorf("ValidateBranch(%q) unexpected error: %v", ok, err)
		}
	}

	badSubpaths := []string{"/abs", "-dash", "a/../b", `a\b`, "a\nb", "a\x00b"}
	for _, sp := range badSubpaths {
		if err := ValidateSubpath(sp); err == nil {
			t.Errorf("ValidateSubpath(%q) expected error", sp)
		}
	}
	for _, ok := range []string{"", "starter-brain", "brains/work"} {
		if err := ValidateSubpath(ok); err != nil {
			t.Errorf("ValidateSubpath(%q) unexpected error: %v", ok, err)
		}
	}
}

func TestIsWithinDir_PrefixCollision(t *testing.T) {
	base := filepath.Join(t.TempDir(), "foo")
	sibling := base + "2"
	inside := filepath.Join(base, "bar", "baz")

	if !IsWithinDir(base, base) {
		t.Error("expected base to be within base")
	}
	if !IsWithinDir(base, inside) {
		t.Error("expected nested path to be within base")
	}
	if IsWithinDir(base, sibling) {
		t.Errorf("sibling prefix %q must NOT be treated as within %q", sibling, base)
	}
	if IsWithinDir(base, filepath.Dir(base)) {
		t.Error("parent directory must NOT be within base")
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
	if _, err := ResolveBrainSubdir(root, "missing-subpath"); err == nil {
		t.Fatal("expected error for missing explicit subpath")
	}

	// Root AGENTS.md takes precedence over starter-brain/.
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("# Root\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolvedRoot, err := ResolveBrainSubdir(root, "")
	if err != nil {
		t.Fatal(err)
	}
	realRoot, _ := filepath.EvalSymlinks(root)
	if resolvedRoot != realRoot {
		t.Fatalf("expected root AGENTS.md precedence, got %q want %q", resolvedRoot, realRoot)
	}

	t.Run("rejects escaping explicit subpath symlink", func(t *testing.T) {
		repoRoot := t.TempDir()
		outside := t.TempDir()
		if err := os.WriteFile(filepath.Join(outside, "AGENTS.md"), []byte("# Outside\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		testutil.RequireSymlink(t, outside, filepath.Join(repoRoot, "linked-brain"))

		_, err := ResolveBrainSubdir(repoRoot, "linked-brain")
		if err == nil || !strings.Contains(err.Error(), "escapes repository root") {
			t.Fatalf("ResolveBrainSubdir escaping symlink err = %v, want escape error", err)
		}
	})

	t.Run("ignores escaping starter-brain symlink", func(t *testing.T) {
		repoRoot := t.TempDir()
		outsideStarter := t.TempDir()
		if err := os.WriteFile(filepath.Join(outsideStarter, "AGENTS.md"), []byte("# Outside Starter\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		testutil.RequireSymlink(t, outsideStarter, filepath.Join(repoRoot, "starter-brain"))

		got, err := ResolveBrainSubdir(repoRoot, "")
		if err != nil {
			t.Fatalf("ResolveBrainSubdir unexpected error: %v", err)
		}
		wantRoot, err := filepath.EvalSymlinks(repoRoot)
		if err != nil {
			t.Fatal(err)
		}
		if got != wantRoot {
			t.Fatalf("ResolveBrainSubdir followed escaping starter-brain symlink: got %q, want %q", got, wantRoot)
		}
	})

	t.Run("ignores symlinked root AGENTS.md and falls through to starter-brain", func(t *testing.T) {
		repoRoot := t.TempDir()
		starter := filepath.Join(repoRoot, "starter-brain")
		if err := os.MkdirAll(starter, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(starter, "AGENTS.md"), []byte("# Starter\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		outsideAgents := filepath.Join(t.TempDir(), "AGENTS.md")
		if err := os.WriteFile(outsideAgents, []byte("# Outside\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		testutil.RequireSymlink(t, outsideAgents, filepath.Join(repoRoot, "AGENTS.md"))

		got, err := ResolveBrainSubdir(repoRoot, "")
		if err != nil {
			t.Fatalf("ResolveBrainSubdir unexpected error: %v", err)
		}
		wantStarter, err := filepath.EvalSymlinks(starter)
		if err != nil {
			t.Fatal(err)
		}
		if got != wantStarter {
			t.Fatalf("ResolveBrainSubdir treated symlinked root AGENTS.md as regular file: got %q, want %q", got, wantStarter)
		}
	})
}

func TestConfigAndSyncState_RoundTripAndCorruptJSON(t *testing.T) {
	relicHome := t.TempDir()
	t.Setenv("RELIC_HOME", relicHome)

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

	// EffectiveBrainDir prefers BrainDir over LocalPath.
	entry := BrainEntry{LocalPath: "/repo", BrainDir: "/repo/starter-brain"}
	if got := entry.EffectiveBrainDir(); got != "/repo/starter-brain" {
		t.Fatalf("EffectiveBrainDir() = %q, want /repo/starter-brain", got)
	}

	// SyncState round-trip including FileHashes.
	st, err := LoadSyncState()
	if err != nil {
		t.Fatal(err)
	}
	st.Targets["project:/app"] = SyncRecord{
		InstructionFiles: []string{"/app/.cursor/rules/relic.mdc"},
		SkillDirs:        []string{"/app/.claude/skills/alpha"},
		FileHashes:       map[string]string{"/app/.cursor/rules/relic.mdc": "abc123"},
		Excluded:         true,
	}
	if err := SaveSyncState(st); err != nil {
		t.Fatal(err)
	}
	st2, err := LoadSyncState()
	if err != nil {
		t.Fatal(err)
	}
	if st2.Targets["project:/app"].FileHashes["/app/.cursor/rules/relic.mdc"] != "abc123" {
		t.Fatalf("FileHashes did not round-trip: %+v", st2)
	}

	// Corrupt config.json and sync-state.json must return errors rather than silently resetting.
	if err := os.WriteFile(filepath.Join(relicHome, "config.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil {
		t.Fatal("expected error on corrupt config.json")
	}
	if err := os.WriteFile(filepath.Join(relicHome, "sync-state.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSyncState(); err == nil {
		t.Fatal("expected error on corrupt sync-state.json")
	}
}
