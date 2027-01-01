package skill

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
}

func TestLockfile_SaveLoadDeterministicAndSymlinkRejection(t *testing.T) {
	brainDir := t.TempDir()

	lf, exists, err := LoadLockfile(brainDir)
	if err != nil {
		t.Fatalf("LoadLockfile missing error: %v", err)
	}
	if exists {
		t.Fatal("expected exists=false when skills-lock.json is absent")
	}
	if lf.Version != LockfileVersion {
		t.Fatalf("version = %d, want %d", lf.Version, LockfileVersion)
	}

	lf.Skills["zeta-skill"] = LockEntry{
		Source:      "https://github.com/acme/skills",
		CloneURL:    "https://github.com/acme/skills.git",
		Branch:      "main",
		Subpath:     "skills/zeta-skill",
		CommitSHA:   "1111111",
		ContentHash: "sha256:" + strings.Repeat("a", 64),
		InstalledAt: "2026-01-01T00:00:00Z",
	}
	lf.Skills["alpha-skill"] = LockEntry{
		Source:      "https://github.com/acme/skills",
		CloneURL:    "https://github.com/acme/skills.git",
		Branch:      "main",
		Subpath:     "skills/alpha-skill",
		CommitSHA:   "2222222",
		ContentHash: "sha256:" + strings.Repeat("b", 64),
		InstalledAt: "2026-01-01T00:00:00Z",
	}

	if err := SaveLockfile(brainDir, lf); err != nil {
		t.Fatalf("SaveLockfile error: %v", err)
	}

	raw1, err := os.ReadFile(filepath.Join(brainDir, LockfileName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Index(string(raw1), `"alpha-skill"`) > strings.Index(string(raw1), `"zeta-skill"`) {
		t.Fatalf("expected deterministic sorted JSON keys, got:\n%s", string(raw1))
	}

	if err := SaveLockfile(brainDir, lf); err != nil {
		t.Fatalf("second SaveLockfile error: %v", err)
	}
	raw2, err := os.ReadFile(filepath.Join(brainDir, LockfileName))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw1, raw2) {
		t.Fatalf("expected identical deterministic JSON output across saves")
	}

	loaded, exists, err := LoadLockfile(brainDir)
	if err != nil {
		t.Fatalf("LoadLockfile error: %v", err)
	}
	if !exists || len(loaded.Skills) != 2 {
		t.Fatalf("loaded exists=%v len=%d", exists, len(loaded.Skills))
	}

	// Symlink rejection on LoadLockfile and SaveLockfile.
	symBrain := t.TempDir()
	outsideFile := filepath.Join(t.TempDir(), "outside.json")
	writeTestFile(t, outsideFile, `{"version":1,"skills":{}}`)
	symlinkOrSkip(t, outsideFile, filepath.Join(symBrain, LockfileName))

	if _, _, err := LoadLockfile(symBrain); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("LoadLockfile on symlink = %v, want symlink error", err)
	}
	if err := SaveLockfile(symBrain, lf); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("SaveLockfile on symlink = %v, want symlink error", err)
	}
}

func TestHashSkillDir_DeterministicExcludesGitAndRejectsSymlinks(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "SKILL.md"), "---\nname: demo\ndescription: Demo.\n---\n\n# Demo\n")
	writeTestFile(t, filepath.Join(dir, "assets", "note.txt"), "hello\n")
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")

	h1, err := HashSkillDir(dir)
	if err != nil {
		t.Fatalf("HashSkillDir error: %v", err)
	}
	if !IsValidLockfileHash(h1) {
		t.Fatalf("unexpected hash format %q", h1)
	}

	// Mutating .git must not change content_hash.
	writeTestFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/other\n")
	h2, err := HashSkillDir(dir)
	if err != nil {
		t.Fatalf("second HashSkillDir error: %v", err)
	}
	if h1 != h2 {
		t.Fatalf("expected .git changes not to affect hash: %s != %s", h1, h2)
	}

	// Mutating SKILL.md must change content_hash.
	writeTestFile(t, filepath.Join(dir, "SKILL.md"), "---\nname: demo\ndescription: Demo updated.\n---\n\n# Demo\n")
	h3, err := HashSkillDir(dir)
	if err != nil {
		t.Fatalf("third HashSkillDir error: %v", err)
	}
	if h3 == h1 {
		t.Fatal("expected content edit to change hash")
	}

	// Symlink inside skill dir must be rejected.
	outside := filepath.Join(t.TempDir(), "secret.txt")
	writeTestFile(t, outside, "secret")
	symlinkOrSkip(t, outside, filepath.Join(dir, "link.txt"))
	if _, err := HashSkillDir(dir); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("HashSkillDir with symlink = %v, want symlink error", err)
	}
}

func TestInitSkill_ValidInvalidDuplicateAndSymlink(t *testing.T) {
	brainDir := t.TempDir()
	writeTestFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Agents\n")

	s, fullPath, err := InitSkill(brainDir, InitOptions{
		Name:        "review-helper",
		Description: "Review helper: checks diffs & risks",
		Profiles:    []string{"review", "coding"},
		License:     "MIT",
	})
	if err != nil {
		t.Fatalf("InitSkill error: %v", err)
	}
	if s.Name != "review-helper" || !strings.HasSuffix(fullPath, filepath.Join("skills", "review-helper", "SKILL.md")) {
		t.Fatalf("unexpected skill result: name=%q path=%q", s.Name, fullPath)
	}

	brain, valErrs, err := ValidateBrainDir(brainDir)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("ValidateBrainDir failed: err=%v valErrs=%v", err, valErrs)
	}
	if len(brain.Skills) != 1 || brain.Skills[0].License != "MIT" || len(brain.Skills[0].Profiles) != 2 {
		t.Fatalf("unexpected validated skill: %+v", brain.Skills)
	}

	// Duplicate init must fail.
	if _, _, err := InitSkill(brainDir, InitOptions{Name: "review-helper"}); err == nil {
		t.Fatal("expected duplicate InitSkill to fail")
	}

	// Invalid slug must fail.
	for _, bad := range []string{"", "Bad_Name", "../escape", "-leading", "trailing-", strings.Repeat("a", MaxNameLength+1)} {
		if _, _, err := InitSkill(brainDir, InitOptions{Name: bad}); err == nil {
			t.Fatalf("expected InitSkill(%q) to fail", bad)
		}
	}

	// Symlinked skills/ dir must be rejected.
	symBrain := t.TempDir()
	outside := t.TempDir()
	symlinkOrSkip(t, outside, filepath.Join(symBrain, "skills"))
	if _, _, err := InitSkill(symBrain, InitOptions{Name: "clean-skill"}); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("InitSkill through symlinked skills/ = %v, want symlink error", err)
	}
}

func TestDiscoverSourceSkills_RootSkillsDirSubpathAndSecurity(t *testing.T) {
	t.Run("root SKILL.md", func(t *testing.T) {
		repoDir := filepath.Join(t.TempDir(), "custom-repo-folder-name")
		writeTestFile(t, filepath.Join(repoDir, "SKILL.md"), "---\nname: root-helper\ndescription: Root skill.\n---\n\n# Root Helper\n")

		discovered, err := DiscoverSourceSkills(repoDir, "", nil)
		if err != nil {
			t.Fatalf("DiscoverSourceSkills error: %v", err)
		}
		if len(discovered) != 1 || discovered[0].Skill.Name != "root-helper" || discovered[0].Subpath != "" || !discovered[0].IsRoot {
			t.Fatalf("unexpected discovered root skill: %+v", discovered)
		}
	})

	t.Run("skills subdir and selection filter", func(t *testing.T) {
		repoDir := t.TempDir()
		writeTestFile(t, filepath.Join(repoDir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha skill.\n---\n\n# Alpha\n")
		writeTestFile(t, filepath.Join(repoDir, "skills", "beta", "SKILL.md"), "not valid frontmatter")

		discovered, err := DiscoverSourceSkills(repoDir, "", []string{"alpha"})
		if err != nil {
			t.Fatalf("DiscoverSourceSkills(--skill alpha) error: %v", err)
		}
		if len(discovered) != 1 || discovered[0].Skill.Name != "alpha" || discovered[0].Subpath != "skills/alpha" {
			t.Fatalf("unexpected discovered: %+v", discovered)
		}

		// Requesting invalid skill must fail.
		if _, err := DiscoverSourceSkills(repoDir, "", []string{"beta"}); err == nil {
			t.Fatal("expected invalid frontmatter in beta to fail")
		}
	})

	t.Run("explicit subpath and traversal rejection", func(t *testing.T) {
		repoDir := t.TempDir()
		writeTestFile(t, filepath.Join(repoDir, "custom", "my-skill", "SKILL.md"), "---\nname: my-skill\ndescription: Custom subpath skill.\n---\n\n# My Skill\n")

		discovered, err := DiscoverSourceSkills(repoDir, "custom/my-skill", nil)
		if err != nil {
			t.Fatalf("DiscoverSourceSkills subpath error: %v", err)
		}
		if len(discovered) != 1 || discovered[0].Skill.Name != "my-skill" || discovered[0].Subpath != "custom/my-skill" {
			t.Fatalf("unexpected subpath skill: %+v", discovered)
		}

		if _, err := DiscoverSourceSkills(repoDir, "../escape", nil); err == nil {
			t.Fatal("expected path traversal subpath to fail")
		}
	})

	t.Run("rejects symlink in source skill", func(t *testing.T) {
		repoDir := t.TempDir()
		writeTestFile(t, filepath.Join(repoDir, "skills", "bad-link", "SKILL.md"), "---\nname: bad-link\ndescription: Bad.\n---\n\n# Bad\n")
		outside := filepath.Join(t.TempDir(), "secret.md")
		writeTestFile(t, outside, "secret")
		symlinkOrSkip(t, outside, filepath.Join(repoDir, "skills", "bad-link", "leak.md"))

		if _, err := DiscoverSourceSkills(repoDir, "", []string{"bad-link"}); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("expected symlink rejection, got: %v", err)
		}
	})

	t.Run("enforces MaxMarkdownBytes", func(t *testing.T) {
		repoDir := t.TempDir()
		oversized := "---\nname: huge\ndescription: Huge.\n---\n\n" + strings.Repeat("x", MaxMarkdownBytes+10)
		writeTestFile(t, filepath.Join(repoDir, "skills", "huge", "SKILL.md"), oversized)

		if _, err := DiscoverSourceSkills(repoDir, "", []string{"huge"}); err == nil || !strings.Contains(err.Error(), "exceeds maximum size") {
			t.Fatalf("expected max size error, got: %v", err)
		}
	})
}

func TestInstallAndRemoveSkill_ConflictForceAndSymlinkProtection(t *testing.T) {
	brainDir := t.TempDir()
	writeTestFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Agents\n")

	srcRepo := t.TempDir()
	writeTestFile(t, filepath.Join(srcRepo, "skills", "helper", "SKILL.md"), "---\nname: helper\ndescription: Helper v1.\n---\n\n# Helper v1\n")
	writeTestFile(t, filepath.Join(srcRepo, "skills", "helper", "assets", "guide.md"), "guide\n")
	writeTestFile(t, filepath.Join(srcRepo, "skills", "helper", ".git", "config"), "should-not-copy\n")

	discovered, err := DiscoverSourceSkills(srcRepo, "", []string{"helper"})
	if err != nil {
		t.Fatalf("DiscoverSourceSkills error: %v", err)
	}

	hash1, err := InstallSkill(brainDir, discovered[0], false)
	if err != nil {
		t.Fatalf("InstallSkill error: %v", err)
	}
	if !IsValidLockfileHash(hash1) {
		t.Fatalf("invalid hash: %q", hash1)
	}
	if _, err := os.Stat(filepath.Join(brainDir, "skills", "helper", ".git")); !os.IsNotExist(err) {
		t.Fatal("expected .git metadata to be excluded from installed skill")
	}

	// Second install without force must fail.
	if _, err := InstallSkill(brainDir, discovered[0], false); err == nil {
		t.Fatal("expected duplicate InstallSkill without force to fail")
	}

	// Install with force overwrites cleanly.
	writeTestFile(t, filepath.Join(srcRepo, "skills", "helper", "SKILL.md"), "---\nname: helper\ndescription: Helper v2.\n---\n\n# Helper v2\n")
	discovered2, err := DiscoverSourceSkills(srcRepo, "", []string{"helper"})
	if err != nil {
		t.Fatal(err)
	}
	hash2, err := InstallSkill(brainDir, discovered2[0], true)
	if err != nil {
		t.Fatalf("InstallSkill(force=true) error: %v", err)
	}
	if hash2 == hash1 {
		t.Fatal("expected updated skill hash to differ")
	}

	// Save lockfile entry and test RemoveSkill.
	lf := NewLockfile()
	lf.Skills["helper"] = LockEntry{Source: srcRepo, ContentHash: hash2, InstalledAt: "2026-01-01T00:00:00Z"}
	if err := SaveLockfile(brainDir, lf); err != nil {
		t.Fatal(err)
	}

	removedLock, err := RemoveSkill(brainDir, "helper")
	if err != nil {
		t.Fatalf("RemoveSkill error: %v", err)
	}
	if !removedLock {
		t.Fatal("expected lockfile entry to be removed")
	}
	if _, err := os.Stat(filepath.Join(brainDir, "skills", "helper")); !os.IsNotExist(err) {
		t.Fatal("expected skills/helper directory to be removed")
	}

	// Symlinked destination skill dir must be refused by RemoveSkill.
	outside := t.TempDir()
	writeTestFile(t, filepath.Join(outside, "keep.txt"), "important")
	symlinkOrSkip(t, outside, filepath.Join(brainDir, "skills", "linked-skill"))
	if _, err := RemoveSkill(brainDir, "linked-skill"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("RemoveSkill on symlink = %v, want symlink error", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "keep.txt")); err != nil {
		t.Fatalf("expected outside target to remain untouched: %v", err)
	}

	// Path traversal name must be rejected.
	if _, err := RemoveSkill(brainDir, "../outside"); err == nil {
		t.Fatal("expected RemoveSkill with path traversal to fail")
	}
}
