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
			wantCloneURL: "git@github.com:NCG77/Relic.git",
			wantRemote:   true,
		},
		{
			name:         "github ssh url with branch override",
			input:        "git@github.com:NCG77/Relic.git",
			branchFlag:   "personal",
			wantName:     "NCG77/Relic@personal",
			wantBranch:   "personal",
			wantCloneURL: "git@github.com:NCG77/Relic.git",
			wantRemote:   true,
		},
		{
			name:         "github ssh scheme url",
			input:        "ssh://git@github.com/NCG77/Relic.git",
			wantName:     "NCG77/Relic",
			wantCloneURL: "ssh://git@github.com/NCG77/Relic.git",
			wantRemote:   true,
		},
		{
			name:         "gitlab https subgroup url",
			input:        "https://gitlab.com/group/subgroup/my-brain.git",
			wantName:     "gitlab.com/group/subgroup/my-brain",
			wantCloneURL: "https://gitlab.com/group/subgroup/my-brain.git",
			wantRemote:   true,
		},
		{
			name:         "gitlab tree branch and subpath",
			input:        "https://gitlab.com/group/subgroup/my-brain/-/tree/work/starter-brain",
			wantName:     "gitlab.com/group/subgroup/my-brain@work/starter-brain",
			wantBranch:   "work",
			wantSubpath:  "starter-brain",
			wantCloneURL: "https://gitlab.com/group/subgroup/my-brain",
			wantRemote:   true,
		},
		{
			name:         "gitlab tree with branch flag override",
			input:        "https://gitlab.com/group/my-brain/-/tree/old/sub",
			branchFlag:   "release",
			wantName:     "gitlab.com/group/my-brain@release/sub",
			wantBranch:   "release",
			wantSubpath:  "sub",
			wantCloneURL: "https://gitlab.com/group/my-brain",
			wantRemote:   true,
		},
		{
			name:         "gitlab scp ssh subgroup url",
			input:        "git@gitlab.com:group/subgroup/my-brain.git",
			branchFlag:   "main",
			wantName:     "gitlab.com/group/subgroup/my-brain@main",
			wantBranch:   "main",
			wantCloneURL: "git@gitlab.com:group/subgroup/my-brain.git",
			wantRemote:   true,
		},
		{
			name:         "bitbucket https url",
			input:        "https://bitbucket.org/workspace/my-brain",
			wantName:     "bitbucket.org/workspace/my-brain",
			wantCloneURL: "https://bitbucket.org/workspace/my-brain",
			wantRemote:   true,
		},
		{
			name:         "bitbucket scp ssh url",
			input:        "git@bitbucket.org:workspace/my-brain.git",
			wantName:     "bitbucket.org/workspace/my-brain",
			wantCloneURL: "git@bitbucket.org:workspace/my-brain.git",
			wantRemote:   true,
		},
		{
			name:         "azure repos https _git url",
			input:        "https://dev.azure.com/myorg/myproject/_git/my-brain",
			wantName:     "dev.azure.com/myorg/myproject/_git/my-brain",
			wantCloneURL: "https://dev.azure.com/myorg/myproject/_git/my-brain",
			wantRemote:   true,
		},
		{
			name:         "azure repos https _git url with userinfo",
			input:        "https://myorg@dev.azure.com/myorg/myproject/_git/my-brain",
			wantName:     "dev.azure.com/myorg/myproject/_git/my-brain",
			wantCloneURL: "https://myorg@dev.azure.com/myorg/myproject/_git/my-brain",
			wantRemote:   true,
		},
		{
			name:         "azure repos scp ssh url",
			input:        "git@ssh.dev.azure.com:v3/myorg/myproject/my-brain",
			wantName:     "ssh.dev.azure.com/v3/myorg/myproject/my-brain",
			wantCloneURL: "git@ssh.dev.azure.com:v3/myorg/myproject/my-brain",
			wantRemote:   true,
		},
		{
			name:         "azure repos ssh scheme url",
			input:        "ssh://git@ssh.dev.azure.com/v3/myorg/myproject/my-brain",
			wantName:     "ssh.dev.azure.com/v3/myorg/myproject/my-brain",
			wantCloneURL: "ssh://git@ssh.dev.azure.com/v3/myorg/myproject/my-brain",
			wantRemote:   true,
		},
		{
			name:         "self-hosted https url with explicit port",
			input:        "https://Git.Example.COM:8443/team/my-brain.git",
			wantName:     "git.example.com:8443/team/my-brain",
			wantCloneURL: "https://git.example.com:8443/team/my-brain.git",
			wantRemote:   true,
		},
		{
			name:         "self-hosted ssh url with explicit port",
			input:        "ssh://git@git.example.com:2222/team/my-brain.git",
			wantName:     "git.example.com:2222/team/my-brain",
			wantCloneURL: "ssh://git@git.example.com:2222/team/my-brain.git",
			wantRemote:   true,
		},
		{
			name:         "self-hosted ssh url without username",
			input:        "ssh://git.example.com/team/my-brain.git",
			wantName:     "git.example.com/team/my-brain",
			wantCloneURL: "ssh://git.example.com/team/my-brain.git",
			wantRemote:   true,
		},
		{
			name:       "local relative path containing at and colon",
			input:      "./dir@work:v1",
			wantName:   "dir@work:v1",
			wantRemote: false,
		},
		{name: "reject empty source", input: "   ", wantErr: true},
		{name: "reject newline source", input: "NCG77/Relic\n", wantErr: true},
		{name: "reject unsupported scheme ftp", input: "ftp://github.com/NCG77/Relic", wantErr: true},
		{name: "reject unsupported scheme file", input: "file:///tmp/my-brain", wantErr: true},
		{name: "reject unsupported scheme git", input: "git://github.com/NCG77/Relic.git", wantErr: true},
		{name: "reject insecure http github", input: "http://github.com/NCG77/Relic", wantErr: true},
		{name: "reject insecure http non-github", input: "http://gitlab.com/org/repo", wantErr: true},
		{name: "reject unsupported github path", input: "https://github.com/NCG77/Relic/blob/main/README.md", wantErr: true},
		{name: "reject unsupported gitlab blob path", input: "https://gitlab.com/org/repo/-/blob/main/README.md", wantErr: true},
		{name: "reject gitlab tree missing branch", input: "https://gitlab.com/org/repo/-/tree", wantErr: true},
		{name: "reject ext protocol", input: "ext::sh -c id", wantErr: true},
		{name: "reject fd protocol", input: "fd::0", wantErr: true},
		{name: "reject git helper protocol", input: "git::https://github.com/NCG77/Relic", wantErr: true},
		{name: "reject leading dash source", input: "--upload-pack=evil", wantErr: true},
		{name: "reject path traversal subpath", input: "https://github.com/NCG77/Relic/tree/main/../../etc", wantErr: true},
		{name: "reject path traversal repo segment https", input: "https://gitlab.com/org/../etc/passwd", wantErr: true},
		{name: "reject path traversal repo segment ssh", input: "ssh://git@gitlab.com/org/../etc/passwd", wantErr: true},
		{name: "reject path traversal repo segment scp", input: "git@gitlab.com:org/../etc/passwd", wantErr: true},
		{name: "reject backslash in https url", input: `https://gitlab.com/org\repo/brain`, wantErr: true},
		{name: "reject backslash in scp ssh", input: `git@gitlab.com:org\repo/brain`, wantErr: true},
		{name: "reject empty host https", input: "https:///org/repo", wantErr: true},
		{name: "reject empty host scp", input: "git@:org/repo", wantErr: true},
		{name: "reject leading dash host https", input: "https://-evil.example/org/repo", wantErr: true},
		{name: "reject leading dash host scp", input: "git@-evil.example:org/repo.git", wantErr: true},
		{name: "reject double dot host", input: "https://a..b.example/org/repo", wantErr: true},
		{name: "reject invalid port non-numeric", input: "https://git.example.com:abc/org/repo", wantErr: true},
		{name: "reject empty port", input: "https://git.example.com:/org/repo", wantErr: true},
		{name: "reject port out of range", input: "ssh://git@git.example.com:70000/org/repo", wantErr: true},
		{name: "reject whitespace in repo path", input: "https://gitlab.com/org/my brain", wantErr: true},
		{name: "reject empty path segment", input: "https://gitlab.com/org//repo", wantErr: true},
		{name: "reject leading dash repo segment", input: "https://gitlab.com/org/-repo", wantErr: true},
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
				t.Fatalf("unexpected ParseSource result: got %+v, want name=%q branch=%q subpath=%q cloneURL=%q remote=%v",
					parsed, tc.wantName, tc.wantBranch, tc.wantSubpath, tc.wantCloneURL, tc.wantRemote)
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

	// Verify GitHub keeps existing brains/<owner>/<repo> cache path and non-GitHub hosts are namespaced without collisions.
	ghHTTPS, err := ParseSource("https://github.com/org/brain", "")
	if err != nil {
		t.Fatal(err)
	}
	ghSSH, err := ParseSource("git@github.com:org/brain.git", "")
	if err != nil {
		t.Fatal(err)
	}
	wantGHPath := filepath.Join(relicHome, "brains", "org", "brain")
	if ghHTTPS.LocalPath != wantGHPath {
		t.Fatalf("github HTTPS LocalPath = %q, want %q", ghHTTPS.LocalPath, wantGHPath)
	}
	if ghSSH.LocalPath != wantGHPath {
		t.Fatalf("github SSH LocalPath = %q, want %q", ghSSH.LocalPath, wantGHPath)
	}

	gl, err := ParseSource("https://gitlab.com/org/brain", "")
	if err != nil {
		t.Fatal(err)
	}
	bb, err := ParseSource("https://bitbucket.org/org/brain", "")
	if err != nil {
		t.Fatal(err)
	}
	portHost, err := ParseSource("https://git.example.com:8443/org/brain", "")
	if err != nil {
		t.Fatal(err)
	}
	hyphenHost, err := ParseSource("https://git.example.com-8443/org/brain", "")
	if err != nil {
		t.Fatal(err)
	}

	paths := map[string]string{
		"github":     ghHTTPS.LocalPath,
		"gitlab":     gl.LocalPath,
		"bitbucket":  bb.LocalPath,
		"portHost":   portHost.LocalPath,
		"hyphenHost": hyphenHost.LocalPath,
	}
	seen := make(map[string]string, len(paths))
	for label, p := range paths {
		if prev, dup := seen[p]; dup {
			t.Fatalf("cross-host cache path collision between %s and %s: %s", prev, label, p)
		}
		seen[p] = label
	}
	if gl.LocalPath != filepath.Join(relicHome, "brains", "gitlab.com", "org", "brain") {
		t.Fatalf("unexpected gitlab LocalPath: %q", gl.LocalPath)
	}
	relPortPath, err := filepath.Rel(relicHome, portHost.LocalPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(relPortPath, ":") {
		t.Fatalf("cache path must not contain colon for Windows compatibility: %q", relPortPath)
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
