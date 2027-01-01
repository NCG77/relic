package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/skill"
)

func TestCLI_SkillInitValidateAndCommit(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "my-brain")
	var stdout, stderr bytes.Buffer

	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed (%d): %s", code, stderr.String())
	}
	initGitRepo(t, brainDir)

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed (%d): %s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"skill", "init", "my-skill", "--description", "Review helper", "--profile", "review,coding", "--license", "MIT"}, &stdout, &stderr); code != 0 {
		t.Fatalf("skill init failed (%d): stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "committed locally") {
		t.Fatalf("expected local commit confirmation, got: %s", stdout.String())
	}

	// Verify skill passes `relic validate`.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate"}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate failed (%d): %s", code, stderr.String())
	}

	// Verify git log contains the commit.
	logOut, err := exec.Command("git", "-C", brainDir, "log", "-1", "--pretty=%s").CombinedOutput()
	if err != nil {
		t.Fatalf("git log failed: %v\n%s", err, string(logOut))
	}
	if !strings.Contains(string(logOut), "skill: init my-skill") {
		t.Fatalf("expected commit message for skill init, got %q", string(logOut))
	}

	// Alias `skills` works too.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"skills", "ls"}, &stdout, &stderr); code != 0 {
		t.Fatalf("skills ls failed (%d): %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "my-skill") || !strings.Contains(stdout.String(), "Review helper") {
		t.Fatalf("expected my-skill in list output, got:\n%s", stdout.String())
	}
}

func TestCLI_SkillAddListUpdateRemoveLifecycle(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "my-brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	initGitRepo(t, brainDir)
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	// Create a local Git repository with two skills under skills/.
	srcRepo := filepath.Join(t.TempDir(), "community-skills")
	writeCLIFile(t, filepath.Join(srcRepo, "skills", "sql-lint", "SKILL.md"), "---\nname: sql-lint\ndescription: Lint SQL queries.\nprofiles: [db]\n---\n\n# SQL Lint\n\nVersion 1.\n")
	writeCLIFile(t, filepath.Join(srcRepo, "skills", "sql-lint", "assets", "rules.md"), "Rule 1\n")
	writeCLIFile(t, filepath.Join(srcRepo, "skills", "api-check", "SKILL.md"), "---\nname: api-check\ndescription: Check API contracts.\n---\n\n# API Check\n\nVersion 1.\n")
	initGitRepo(t, srcRepo)

	// Install one skill using --skill.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"skill", "add", srcRepo, "--skill", "sql-lint"}, &stdout, &stderr); code != 0 {
		t.Fatalf("skill add failed (%d): stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "committed locally") {
		t.Fatalf("expected commit confirmation, got: %s", stdout.String())
	}

	// Verify skills-lock.json was created with all required fields.
	lockPath := filepath.Join(brainDir, skill.LockfileName)
	lockData, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("read skills-lock.json: %v", err)
	}
	var lf skill.Lockfile
	if err := json.Unmarshal(lockData, &lf); err != nil {
		t.Fatalf("unmarshal skills-lock.json: %v", err)
	}
	if lf.Version != 1 {
		t.Fatalf("lockfile version = %d, want 1", lf.Version)
	}
	entry, ok := lf.Skills["sql-lint"]
	if !ok {
		t.Fatalf("expected sql-lint in skills-lock.json, got %+v", lf.Skills)
	}
	if entry.Source == "" || entry.Subpath != "skills/sql-lint" || entry.CommitSHA == "" || !skill.IsValidLockfileHash(entry.ContentHash) || entry.InstalledAt == "" {
		t.Fatalf("incomplete lockfile entry: %+v", entry)
	}

	// Re-adding without --force must fail.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"skill", "add", srcRepo, "--skill", "sql-lint"}, &stdout, &stderr); code == 0 {
		t.Fatalf("expected duplicate add without --force to fail")
	}

	// Also test installing a root SKILL.md repository.
	rootSkillRepo := filepath.Join(t.TempDir(), "single-skill-repo")
	writeCLIFile(t, filepath.Join(rootSkillRepo, "SKILL.md"), "---\nname: solo-skill\ndescription: Single root skill.\n---\n\n# Solo Skill\n\nBody.\n")
	initGitRepo(t, rootSkillRepo)

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"skill", "add", rootSkillRepo}, &stdout, &stderr); code != 0 {
		t.Fatalf("skill add root repo failed (%d): %s", code, stderr.String())
	}

	// Verify `relic skill list` shows provenance.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"skill", "list"}, &stdout, &stderr); code != 0 {
		t.Fatalf("skill list failed (%d): %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "sql-lint") || !strings.Contains(stdout.String(), entry.CommitSHA) || !strings.Contains(stdout.String(), "solo-skill") {
		t.Fatalf("expected provenance in skill list output, got:\n%s", stdout.String())
	}

	// Commit an upstream update to sql-lint in srcRepo.
	writeCLIFile(t, filepath.Join(srcRepo, "skills", "sql-lint", "SKILL.md"), "---\nname: sql-lint\ndescription: Lint SQL queries v2.\nprofiles: [db]\n---\n\n# SQL Lint\n\nVersion 2.\n")
	gitCommitAll(t, srcRepo, "upstream v2")

	// Dry-run update must report available update without modifying brain files.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"skill", "update", "--all", "--dry-run"}, &stdout, &stderr); code != 0 {
		t.Fatalf("skill update --all --dry-run failed (%d): %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "sql-lint: update available") || !strings.Contains(stdout.String(), "Dry run complete") {
		t.Fatalf("unexpected dry-run output:\n%s", stdout.String())
	}
	beforeContent, err := os.ReadFile(filepath.Join(brainDir, "skills", "sql-lint", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(beforeContent), "Version 1.") {
		t.Fatalf("dry-run modified SKILL.md:\n%s", string(beforeContent))
	}

	// Locally edit sql-lint: update without --force must refuse to overwrite.
	writeCLIFile(t, filepath.Join(brainDir, "skills", "sql-lint", "SKILL.md"), "---\nname: sql-lint\ndescription: Local edit.\nprofiles: [db]\n---\n\n# SQL Lint\n\nLocal edit.\n")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"skill", "update", "sql-lint"}, &stdout, &stderr); code == 0 {
		t.Fatalf("expected update of locally edited skill without --force to fail; stdout=%s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "local modifications") {
		t.Fatalf("expected local modifications message, got stderr=%q", stderr.String())
	}

	// Update with --force overwrites and updates skills-lock.json.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"skill", "update", "sql-lint", "--force"}, &stdout, &stderr); code != 0 {
		t.Fatalf("skill update --force failed (%d): %s", code, stderr.String())
	}
	afterContent, err := os.ReadFile(filepath.Join(brainDir, "skills", "sql-lint", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(afterContent), "Version 2.") {
		t.Fatalf("expected updated Version 2 content, got:\n%s", string(afterContent))
	}

	// Remove sql-lint via alias `rm` and verify directory + lockfile entry are cleaned and committed.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"skill", "rm", "sql-lint"}, &stdout, &stderr); code != 0 {
		t.Fatalf("skill rm failed (%d): %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(brainDir, "skills", "sql-lint")); !os.IsNotExist(err) {
		t.Fatal("expected skills/sql-lint to be deleted")
	}
	lfAfter, _, err := skill.LoadLockfile(brainDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, stillTracked := lfAfter.Skills["sql-lint"]; stillTracked {
		t.Fatal("expected sql-lint to be removed from skills-lock.json")
	}
	if _, otherTracked := lfAfter.Skills["solo-skill"]; !otherTracked {
		t.Fatal("expected solo-skill to remain in skills-lock.json")
	}
}

func TestCLI_SkillAddRejectsInvalidTransportSymlinksAndFrontmatter(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "my-brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	// Disallowed Git transports must be rejected before modifying brain.
	for _, badSource := range []string{
		"http://github.com/owner/repo",
		"ext::sh -c echo",
		"fd::1",
		"git::https://github.com/owner/repo",
		"https://gitlab.com/owner/repo",
	} {
		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"skill", "add", badSource}, &stdout, &stderr); code == 0 {
			t.Fatalf("expected disallowed source %q to fail", badSource)
		}
	}

	// Invalid frontmatter must be rejected before modifying brain.
	badFMRepo := t.TempDir()
	writeCLIFile(t, filepath.Join(badFMRepo, "skills", "broken", "SKILL.md"), "no frontmatter here\n")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"skill", "add", badFMRepo, "--skill", "broken"}, &stdout, &stderr); code == 0 {
		t.Fatal("expected invalid frontmatter to fail")
	}
	if _, err := os.Stat(filepath.Join(brainDir, "skills", "broken")); !os.IsNotExist(err) {
		t.Fatal("brain should not be modified when source skill is invalid")
	}

	// Symlink in source skill must be rejected before modifying brain.
	symRepo := t.TempDir()
	writeCLIFile(t, filepath.Join(symRepo, "skills", "sym-skill", "SKILL.md"), "---\nname: sym-skill\ndescription: Symlink test.\n---\n\n# Sym\n")
	outside := filepath.Join(t.TempDir(), "secret.txt")
	writeCLIFile(t, outside, "secret")
	if err := os.Symlink(outside, filepath.Join(symRepo, "skills", "sym-skill", "leak.txt")); err == nil {
		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"skill", "add", symRepo, "--skill", "sym-skill"}, &stdout, &stderr); code == 0 {
			t.Fatal("expected symlinked source skill to fail")
		}
		if _, err := os.Stat(filepath.Join(brainDir, "skills", "sym-skill")); !os.IsNotExist(err) {
			t.Fatal("brain should not be modified when source skill contains symlink")
		}
	}
}

func TestCLI_SkillRemoveRejectsSymlinkAndTraversal(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "my-brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	// Traversal name must be rejected.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"skill", "remove", "../outside"}, &stdout, &stderr); code == 0 {
		t.Fatal("expected path traversal remove to fail")
	}

	// Symlinked skill directory must be refused.
	outside := t.TempDir()
	writeCLIFile(t, filepath.Join(outside, "SKILL.md"), "---\nname: ext-skill\ndescription: External.\n---\n\n# Ext\n")
	if err := os.Symlink(outside, filepath.Join(brainDir, "skills", "ext-skill")); err == nil {
		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"skill", "remove", "ext-skill"}, &stdout, &stderr); code == 0 {
			t.Fatal("expected remove of symlinked skill to fail")
		}
		if _, err := os.Stat(filepath.Join(outside, "SKILL.md")); err != nil {
			t.Fatalf("outside directory should not be modified: %v", err)
		}
	}
}

func TestCLI_BrainWithSkillsLockfileWorksWithValidateSyncAndCompile(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "my-brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	initGitRepo(t, brainDir)
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	// Install a community skill that also contains scripts/ to verify relic sync keeps default-deny.
	srcRepo := filepath.Join(t.TempDir(), "ext-skills")
	writeCLIFile(t, filepath.Join(srcRepo, "skills", "scripted-skill", "SKILL.md"), "---\nname: scripted-skill\ndescription: Skill with script.\n---\n\n# Scripted\n")
	writeCLIFile(t, filepath.Join(srcRepo, "skills", "scripted-skill", "scripts", "run.sh"), "#!/bin/sh\necho hi\n")
	initGitRepo(t, srcRepo)

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"skill", "add", srcRepo, "--skill", "scripted-skill"}, &stdout, &stderr); code != 0 {
		t.Fatalf("skill add failed: %s", stderr.String())
	}

	// 1. relic validate
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate"}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate failed on brain with skills-lock.json: %s", stderr.String())
	}

	// 2. relic sync --project (verify scripts/ is still skipped by default)
	projectDir := t.TempDir()
	origWD, _ := os.Getwd()
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"sync", "--project"}, &stdout, &stderr); code != 0 {
		t.Fatalf("sync failed on brain with skills-lock.json: %s", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".claude", "skills", "scripted-skill", "SKILL.md")); err != nil {
		t.Fatalf("expected scripted-skill/SKILL.md to be synced: %v", err)
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".claude", "skills", "scripted-skill", "scripts", "run.sh")); !os.IsNotExist(err) {
		t.Fatal("expected scripts/run.sh to remain skipped by default during relic sync")
	}

	// 3. relic compile
	outDir := filepath.Join(t.TempDir(), "dist")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"compile", "--out", outDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("compile failed on brain with skills-lock.json: %s", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(outDir, "brain-full.md")); err != nil {
		t.Fatalf("expected compiled brain-full.md: %v", err)
	}
}

func gitCommitAll(t *testing.T, dir, msg string) {
	t.Helper()
	for _, args := range [][]string{
		{"add", "."},
		{"commit", "-m", msg},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
}
