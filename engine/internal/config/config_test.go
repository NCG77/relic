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

func TestIsExplicitPathOrRemoteURL(t *testing.T) {
	explicit := []string{
		".",
		"..",
		"./brain",
		"../brain",
		"/tmp/brain",
		"https://github.com/NCG77/relic",
		"http://github.com/NCG77/relic",
		"git@github.com:NCG77/relic.git",
		"ftp://example.com/repo",
		"ext::sh -c id",
		"fd::0",
		"git::https://github.com/NCG77/relic",
	}
	for _, in := range explicit {
		if !IsExplicitPathOrRemoteURL(in) {
			t.Errorf("IsExplicitPathOrRemoteURL(%q) = false, want true", in)
		}
	}

	names := []string{
		"brain",
		"personal-brain",
		"personal-brain-2",
		"brain@work",
		"NCG77/relic",
		"NCG77/relic@work",
		"NCG77/relic@work/starter-brain",
	}
	for _, in := range names {
		if IsExplicitPathOrRemoteURL(in) {
			t.Errorf("IsExplicitPathOrRemoteURL(%q) = true, want false", in)
		}
	}
}

func TestResolveLocalBrainName_DisambiguationAndReuse(t *testing.T) {
	root := t.TempDir()
	workBrain := filepath.Join(root, "work", "brain")
	personalBrain := filepath.Join(root, "personal", "brain")
	otherPersonalBrain := filepath.Join(root, "archive", "personal", "brain")
	for _, dir := range []string{workBrain, personalBrain, otherPersonalBrain} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cfg := &Config{Brains: make(map[string]BrainEntry)}

	// First registration gets bare basename.
	got1 := ResolveLocalBrainName(cfg, workBrain, "")
	if got1 != "brain" {
		t.Fatalf("first local brain name = %q, want %q", got1, "brain")
	}
	cfg.Brains[got1] = BrainEntry{Name: got1, LocalPath: workBrain}

	// Re-registering the same path reuses the existing key.
	if reuse := ResolveLocalBrainName(cfg, workBrain, ""); reuse != "brain" {
		t.Fatalf("re-registering workBrain = %q, want %q", reuse, "brain")
	}

	// Colliding basename derives hyphenated parent-base name.
	got2 := ResolveLocalBrainName(cfg, personalBrain, "")
	if got2 != "personal-brain" {
		t.Fatalf("second colliding brain name = %q, want %q", got2, "personal-brain")
	}
	cfg.Brains[got2] = BrainEntry{Name: got2, LocalPath: personalBrain}

	// Re-registering the disambiguated path reuses personal-brain.
	if reuse := ResolveLocalBrainName(cfg, personalBrain, ""); reuse != "personal-brain" {
		t.Fatalf("re-registering personalBrain = %q, want %q", reuse, "personal-brain")
	}

	// Another colliding path with the same parent falls back to numeric suffix.
	got3 := ResolveLocalBrainName(cfg, otherPersonalBrain, "")
	if got3 != "personal-brain-2" {
		t.Fatalf("third colliding brain name = %q, want %q", got3, "personal-brain-2")
	}
	cfg.Brains[got3] = BrainEntry{Name: got3, LocalPath: otherPersonalBrain}

	// Branch override on already-disambiguated name preserves its base name.
	gotBranch := ResolveLocalBrainNameWithBase(cfg, personalBrain, "work", "personal-brain")
	if gotBranch != "personal-brain@work" {
		t.Fatalf("ResolveLocalBrainNameWithBase = %q, want %q", gotBranch, "personal-brain@work")
	}
	cfg.Brains[gotBranch] = BrainEntry{Name: gotBranch, LocalPath: personalBrain, Branch: "work"}
	if reuseBranch := ResolveLocalBrainNameWithBase(cfg, personalBrain, "work", "personal-brain"); reuseBranch != "personal-brain@work" {
		t.Fatalf("reusing branch entry = %q, want %q", reuseBranch, "personal-brain@work")
	}
}
