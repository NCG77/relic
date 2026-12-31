package config

import (
	"os"
	"path/filepath"
	"runtime"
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

	badSubpaths := []string{"/abs", "-dash", "a/../b", `a\b`, "a\nb", "a\x00b", "C:foo", "C:/foo", "c:foo", "c:/foo", "D:", "Z:/nested/dir"}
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

func TestRelicHome_FallbackAndErrors(t *testing.T) {
	t.Run("falls back to user home when RELIC_HOME is blank", func(t *testing.T) {
		t.Setenv("RELIC_HOME", "   ")
		wantHome, err := os.UserHomeDir()
		if err != nil {
			t.Skipf("os.UserHomeDir unavailable: %v", err)
		}
		got, err := RelicHome()
		if err != nil {
			t.Fatalf("RelicHome() unexpected error: %v", err)
		}
		want := filepath.Join(wantHome, ".relic")
		if got != want {
			t.Fatalf("RelicHome() = %q, want %q", got, want)
		}
	})

	t.Run("returns error when user home env vars are unset", func(t *testing.T) {
		t.Setenv("RELIC_HOME", "")
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		if got, err := RelicHome(); err == nil {
			t.Fatalf("expected error when home directory env vars are empty, got %q", got)
		}
	})
}

func TestParseSource_LocalPathsAndLocalBrainName(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	sampleDir := filepath.Join(t.TempDir(), "my-brain")
	if got := localBrainName(sampleDir, ""); got != "my-brain" {
		t.Fatalf("localBrainName(%q, \"\") = %q, want %q", sampleDir, got, "my-brain")
	}
	if got := localBrainName(sampleDir, "work"); got != "my-brain@work" {
		t.Fatalf("localBrainName(%q, \"work\") = %q, want %q", sampleDir, got, "my-brain@work")
	}

	absParsed, err := ParseSource(sampleDir, "")
	if err != nil {
		t.Fatalf("ParseSource(abs) unexpected error: %v", err)
	}
	if absParsed.IsRemote || absParsed.LocalPath != sampleDir || absParsed.Source != sampleDir || absParsed.Name != "my-brain" || absParsed.Branch != "" {
		t.Fatalf("unexpected absolute local ParseSource result: %+v", absParsed)
	}

	absBranchParsed, err := ParseSource(sampleDir, "work")
	if err != nil {
		t.Fatalf("ParseSource(abs, branch) unexpected error: %v", err)
	}
	if absBranchParsed.IsRemote || absBranchParsed.Name != "my-brain@work" || absBranchParsed.Branch != "work" {
		t.Fatalf("unexpected absolute local ParseSource with branch: %+v", absBranchParsed)
	}

	workDir := t.TempDir()
	slugLocalDir := filepath.Join(workDir, "acme", "local-brain")
	if err := os.MkdirAll(slugLocalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(workDir)

	relParsed, err := ParseSource("./acme/local-brain", "")
	if err != nil {
		t.Fatalf("ParseSource(relative) unexpected error: %v", err)
	}
	wantRelAbs, err := filepath.Abs("./acme/local-brain")
	if err != nil {
		t.Fatal(err)
	}
	if relParsed.IsRemote || relParsed.LocalPath != wantRelAbs || relParsed.Name != "local-brain" {
		t.Fatalf("unexpected relative local ParseSource result: %+v", relParsed)
	}

	// Existing local directory matching owner/repo must be treated as local rather than a GitHub slug.
	slugParsed, err := ParseSource("acme/local-brain", "dev")
	if err != nil {
		t.Fatalf("ParseSource(existing owner/repo dir) unexpected error: %v", err)
	}
	if slugParsed.IsRemote || slugParsed.LocalPath != wantRelAbs || slugParsed.Name != "local-brain@dev" || slugParsed.Branch != "dev" {
		t.Fatalf("expected existing owner/repo directory to parse as local path, got: %+v", slugParsed)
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
	if IsWithinDir(base, "relative/path") {
		t.Error("relative target against absolute base must NOT be within base")
	}
	if IsWithinDir("relative/base", base) {
		t.Error("absolute target against relative base must NOT be within base")
	}
	if runtime.GOOS == "windows" {
		if IsWithinDir(`C:\base`, `D:\base\child`) {
			t.Error("cross-volume path must NOT be within base")
		}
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
