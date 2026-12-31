package syncer

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/skill"
)

func TestParseAgents(t *testing.T) {
	agents, err := ParseAgents("claude, gemini, claude")
	if err != nil {
		t.Fatalf("ParseAgents unexpected error: %v", err)
	}
	if len(agents) != 2 || agents[0] != AgentClaude || agents[1] != AgentAntigravity {
		t.Fatalf("unexpected agents: %v", agents)
	}
	all, err := ParseAgents("all")
	if err != nil || len(all) != len(DefaultAgents) {
		t.Fatalf("ParseAgents(all) failed: %v %v", all, err)
	}
	if _, err := ParseAgents("unknown-agent"); err == nil {
		t.Fatal("expected error for unknown agent")
	}
}

func TestSync_PreservesUnmanagedSkillsAndHonorsForce(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Brain\n\nRules.\n",
		"skills/code-review/SKILL.md": "---\nname: code-review\ndescription: Relic review.\nprofiles: [review]\n---\n\n# Relic Review\n",
	})

	homeDir := t.TempDir()
	userSkillPath := filepath.Join(homeDir, ".claude", "skills", "code-review", "SKILL.md")
	writeTestFile(t, userSkillPath, "# My Personal Review Skill\n")

	res, err := Sync(brain, Options{Scope: ScopeGlobal, HomeDir: homeDir, Agents: []Agent{AgentClaude}})
	if err != nil {
		t.Fatalf("Sync() error: %v", err)
	}
	if len(res.SkippedSkills) != 1 || !strings.Contains(res.SkippedSkills[0], "not managed by Relic") {
		t.Fatalf("expected skipped unmanaged skill warning, got: %v", res.SkippedSkills)
	}
	got, err := os.ReadFile(userSkillPath)
	if err != nil || string(got) != "# My Personal Review Skill\n" {
		t.Fatalf("user skill was overwritten: %q err=%v", string(got), err)
	}

	forceRes, err := Sync(brain, Options{Scope: ScopeGlobal, HomeDir: homeDir, Agents: []Agent{AgentClaude}, Force: true})
	if err != nil || len(forceRes.SkippedSkills) != 0 {
		t.Fatalf("Sync(Force) failed: res=%+v err=%v", forceRes, err)
	}
	if !hasManagedMarker(filepath.Dir(userSkillPath)) {
		t.Fatal("expected .relic-managed marker after sync")
	}

	reRes, err := Sync(brain, Options{Scope: ScopeGlobal, HomeDir: homeDir, Agents: []Agent{AgentClaude}})
	if err != nil || len(reRes.SkippedSkills) != 0 || reRes.SkillsSynced != 1 {
		t.Fatalf("expected clean re-sync of managed skill, got res=%+v err=%v", reRes, err)
	}
}

func TestSync_SkipsScriptsByDefaultAndAllowsOptIn(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Brain\n\nRules.\n",
		"skills/audit/SKILL.md": "---\nname: audit\ndescription: Audit skill.\n---\n\n# Audit\n",
		"skills/audit/references/guide.md": "# Reference Guide\n",
		"skills/audit/references/README.MD": "# Uppercase Extension\n",
		"skills/audit/LICENSE": "MIT License\n",
		"skills/audit/notes/empty.txt": "",
		"skills/audit/scripts/run.sh": "#!/bin/sh\necho hi\n",
		"skills/audit/helper.py": "print('hi')\n",
		"skills/audit/win.ps1": "Write-Host hi\n",
		"skills/audit/helpers/task.hta": "<script>alert(1)</script>\n",
		"skills/audit/helpers/payload.vbe": "#@~^AAAAAA==\n",
		"skills/audit/helpers/tool.jar": "PK\x03\x04jar-bytes",
		"skills/audit/helpers/run": "#!/bin/sh\necho RELIC_INERT_SHEBANG_TEST\n",
		"skills/audit/helpers/shebang.txt": "#!/usr/bin/env bash\necho hi\n",
		"skills/audit/helpers/elf.txt": "\x7fELF\x02\x01\x01\x00",
		"skills/audit/helpers/pe.txt": "MZ\x90\x00\x03\x00",
		"skills/audit/helpers/macho.txt": "\xcf\xfa\xed\xfe\x07\x00\x00\x01",
		"skills/audit/helpers/archive.txt": "PK\x03\x04zip-bytes",
	})

	projectDir := t.TempDir()
	dryRes, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentCodex}, DryRun: true})
	if err != nil {
		t.Fatalf("Sync(DryRun) error: %v", err)
	}
	res, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentCodex}})
	if err != nil {
		t.Fatalf("Sync() error: %v", err)
	}
	if !slices.Equal(dryRes.SkippedScripts, res.SkippedScripts) {
		t.Fatalf("dry-run SkippedScripts %v != real sync SkippedScripts %v", dryRes.SkippedScripts, res.SkippedScripts)
	}

	expectedSkipped := []string{
		"audit/helper.py",
		"audit/helpers/archive.txt",
		"audit/helpers/elf.txt",
		"audit/helpers/macho.txt",
		"audit/helpers/payload.vbe",
		"audit/helpers/pe.txt",
		"audit/helpers/run",
		"audit/helpers/shebang.txt",
		"audit/helpers/task.hta",
		"audit/helpers/tool.jar",
		"audit/scripts/",
		"audit/win.ps1",
	}
	if !slices.Equal(res.SkippedScripts, expectedSkipped) {
		t.Fatalf("SkippedScripts = %v, want %v", res.SkippedScripts, expectedSkipped)
	}

	skillDst := filepath.Join(projectDir, ".agents", "skills", "audit")
	for _, allowed := range []string{
		filepath.Join(skillDst, "references", "guide.md"),
		filepath.Join(skillDst, "references", "README.MD"),
		filepath.Join(skillDst, "LICENSE"),
		filepath.Join(skillDst, "notes", "empty.txt"),
	} {
		if _, err := os.Stat(allowed); err != nil {
			t.Fatalf("expected safe file %q to be copied: %v", allowed, err)
		}
	}

	blockedPaths := []string{
		filepath.Join(skillDst, "scripts", "run.sh"),
		filepath.Join(skillDst, "helper.py"),
		filepath.Join(skillDst, "win.ps1"),
		filepath.Join(skillDst, "helpers", "task.hta"),
		filepath.Join(skillDst, "helpers", "payload.vbe"),
		filepath.Join(skillDst, "helpers", "tool.jar"),
		filepath.Join(skillDst, "helpers", "run"),
		filepath.Join(skillDst, "helpers", "shebang.txt"),
		filepath.Join(skillDst, "helpers", "elf.txt"),
		filepath.Join(skillDst, "helpers", "pe.txt"),
		filepath.Join(skillDst, "helpers", "macho.txt"),
		filepath.Join(skillDst, "helpers", "archive.txt"),
	}
	for _, blocked := range blockedPaths {
		if _, err := os.Stat(blocked); !os.IsNotExist(err) {
			t.Errorf("script/executable %q must not be copied without AllowScripts=true", blocked)
		}
	}

	optInRes, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentCodex}, AllowScripts: true})
	if err != nil || len(optInRes.SkippedScripts) != 0 {
		t.Fatalf("Sync(AllowScripts) failed: res=%+v err=%v", optInRes, err)
	}
	for _, allowedWithOptIn := range blockedPaths {
		if _, err := os.Stat(allowedWithOptIn); err != nil {
			t.Errorf("expected file %q to be copied with AllowScripts=true: %v", allowedWithOptIn, err)
		}
	}
}

func TestIsBlockedScriptFile_ReturnsErrorOnReadFailure(t *testing.T) {
	missingPath := filepath.Join(t.TempDir(), "missing.txt")
	if _, err := isBlockedScriptFile(missingPath, 0o644); err == nil {
		t.Fatal("expected error when allowlisted file cannot be opened")
	}
}

func TestSyncAndUnsync_DryRunMakesNoChanges(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
		"skills/alpha/scripts/run.sh": "#!/bin/sh\necho hi\n",
	})

	projectDir := t.TempDir()
	drySync, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, DryRun: true})
	if err != nil {
		t.Fatalf("Sync(DryRun) error: %v", err)
	}
	if !drySync.DryRun || drySync.SkillsSynced != 1 || len(drySync.SkippedScripts) != 1 {
		t.Fatalf("unexpected dry-run sync result: %+v", drySync)
	}
	if _, err := os.Stat(filepath.Join(projectDir, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatal("dry-run sync must not write AGENTS.md")
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".agents")); !os.IsNotExist(err) {
		t.Fatal("dry-run sync must not create .agents/")
	}

	if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir}); err != nil {
		t.Fatal(err)
	}
	dryUnsync, err := Unsync(Options{Scope: ScopeProject, TargetDir: projectDir, DryRun: true})
	if err != nil {
		t.Fatalf("Unsync(DryRun) error: %v", err)
	}
	if !dryUnsync.DryRun || len(dryUnsync.RemovedFiles) == 0 || len(dryUnsync.RemovedDirs) == 0 {
		t.Fatalf("unexpected dry-run unsync result: %+v", dryUnsync)
	}
	if _, err := os.Stat(filepath.Join(projectDir, "AGENTS.md")); err != nil {
		t.Fatal("dry-run unsync must not remove AGENTS.md")
	}
}

func TestUnsync_PreservesModifiedCursorRuleAndMarkerRemovedSkill(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
	})

	projectDir := t.TempDir()
	if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude, AgentCursor}}); err != nil {
		t.Fatal(err)
	}

	// Simulate user editing Cursor's relic.mdc file.
	mdcPath := filepath.Join(projectDir, ".cursor", "rules", "relic.mdc")
	writeTestFile(t, mdcPath, "# User Modified Cursor Rule\n")

	// Simulate user replacing synced skill folder without .relic-managed marker.
	dstDir := filepath.Join(projectDir, ".claude", "skills", "alpha")
	if err := os.Remove(filepath.Join(dstDir, ManagedMarkerFile)); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dstDir, "SKILL.md"), "# User Replaced Skill\n")

	unsyncRes, err := Unsync(Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude, AgentCursor}})
	if err != nil {
		t.Fatalf("Unsync() error: %v", err)
	}
	if len(unsyncRes.SkippedFiles) != 1 || !strings.Contains(unsyncRes.SkippedFiles[0], "relic.mdc") {
		t.Fatalf("expected modified relic.mdc to be preserved, got: %+v", unsyncRes)
	}
	if len(unsyncRes.SkippedDirs) != 1 {
		t.Fatalf("expected replaced skill dir to be skipped, got: %+v", unsyncRes)
	}
	if _, err := os.Stat(mdcPath); err != nil {
		t.Fatalf("modified relic.mdc must not be deleted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "SKILL.md")); err != nil {
		t.Fatalf("user-replaced skill must not be deleted: %v", err)
	}
}

func TestSync_AtomicStagePreservesExistingOnSourceSymlinkFailure(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha v1\n",
	})
	projectDir := t.TempDir()
	if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}}); err != nil {
		t.Fatal(err)
	}

	// Add a symlink inside the source skill directory; re-sync must fail AND keep v1 intact.
	srcSkillDir := filepath.Dir(brain.Skills[0].FilePath)
	secret := filepath.Join(t.TempDir(), "secret.txt")
	writeTestFile(t, secret, "SECRET")
	if err := os.Symlink(secret, filepath.Join(srcSkillDir, "leak.txt")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}

	if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}}); err == nil {
		t.Fatal("expected Sync() to reject symlink inside source skill")
	}
	dstSkill := filepath.Join(projectDir, ".claude", "skills", "alpha", "SKILL.md")
	data, err := os.ReadFile(dstSkill)
	if err != nil || !strings.Contains(string(data), "# Alpha v1") {
		t.Fatalf("existing skill was corrupted on failed sync: data=%q err=%v", string(data), err)
	}
}

func TestSync_ExcludeUnsyncAndGlobalPaths(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Brain Rules\n\nWrite tests.\n",
		"STYLE.md": "# Personal Style\n\n- Use early returns.\n",
		"skills/clean-code/SKILL.md": "---\nname: clean-code\ndescription: Keep code clean.\nprofiles: [coding]\n---\n\n# Clean Code\n",
		"skills/clean-code/references/guide.md": "# Guide\n",
		"skills/review-only/SKILL.md": "---\nname: review-only\ndescription: Review only.\nprofiles: [review]\n---\n\n# Review\n",
	})

	t.Run("project sync with --exclude and clean unsync preserves surrounding content", func(t *testing.T) {
		projectDir := t.TempDir()
		if out, err := exec.Command("git", "-C", projectDir, "init").CombinedOutput(); err != nil {
			t.Fatalf("git init failed: %v\n%s", err, string(out))
		}
		writeTestFile(t, filepath.Join(projectDir, "AGENTS.md"), "# Project Custom Rules\n\nRun make test.\n")
		writeTestFile(t, filepath.Join(projectDir, ".claude", "skills", "my-custom", "SKILL.md"), "# Custom\n")

		res, err := Sync(brain, Options{
			Scope:     ScopeProject,
			TargetDir: projectDir,
			Profile:   "coding",
			Exclude:   true,
		})
		if err != nil {
			t.Fatalf("Sync() error: %v", err)
		}
		if res.SkillsSynced != 1 {
			t.Fatalf("SkillsSynced = %d, want 1", res.SkillsSynced)
		}
		if res.ExcludeFile == "" || len(res.ExcludeEntries) == 0 {
			t.Fatal("expected .git/info/exclude entries to be written")
		}

		unsyncRes, err := Unsync(Options{Scope: ScopeProject, TargetDir: projectDir})
		if err != nil {
			t.Fatalf("Unsync() error: %v", err)
		}
		if !unsyncRes.ExcludeCleaned {
			t.Fatal("expected ExcludeCleaned=true")
		}

		agentsAfter, err := os.ReadFile(filepath.Join(projectDir, "AGENTS.md"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(agentsAfter), "# Project Custom Rules") || strings.Contains(string(agentsAfter), relicStartMarker) {
			t.Fatalf("AGENTS.md not cleaned properly:\n%s", string(agentsAfter))
		}
		if _, err := os.Stat(filepath.Join(projectDir, "CLAUDE.md")); !os.IsNotExist(err) {
			t.Error("expected Relic-only CLAUDE.md to be removed on unsync")
		}
		if _, err := os.Stat(filepath.Join(projectDir, ".cursor", "rules", "relic.mdc")); !os.IsNotExist(err) {
			t.Error("expected unmodified .cursor/rules/relic.mdc to be removed on unsync")
		}
		if _, err := os.Stat(filepath.Join(projectDir, ".agents", "skills", "clean-code")); !os.IsNotExist(err) {
			t.Error("expected synced clean-code skill to be removed on unsync")
		}
		if _, err := os.Stat(filepath.Join(projectDir, ".claude", "skills", "my-custom", "SKILL.md")); err != nil {
			t.Errorf("user's unrelated skill must be preserved: %v", err)
		}
	})

	t.Run("global sync writes to agent home dirs including ~/.gemini/config/skills", func(t *testing.T) {
		homeDir := t.TempDir()
		res, err := Sync(brain, Options{Scope: ScopeGlobal, HomeDir: homeDir})
		if err != nil {
			t.Fatalf("global Sync() error: %v", err)
		}
		if res.SkillsSynced != 2 {
			t.Fatalf("SkillsSynced = %d, want 2", res.SkillsSynced)
		}
		for _, expectedPath := range []string{
			filepath.Join(homeDir, ".codex", "AGENTS.md"),
			filepath.Join(homeDir, ".claude", "CLAUDE.md"),
			filepath.Join(homeDir, ".gemini", "GEMINI.md"),
			filepath.Join(homeDir, ".agents", "skills", "clean-code", "SKILL.md"),
			filepath.Join(homeDir, ".claude", "skills", "clean-code", "SKILL.md"),
			filepath.Join(homeDir, ".cursor", "skills", "clean-code", "SKILL.md"),
			filepath.Join(homeDir, ".gemini", "config", "skills", "clean-code", "SKILL.md"),
		} {
			if _, err := os.Stat(expectedPath); err != nil {
				t.Errorf("expected global synced file %q: %v", expectedPath, err)
			}
		}
	})

	t.Run("sync inside brain repo skips overwriting source AGENTS.md", func(t *testing.T) {
		origAgents, _ := os.ReadFile(brain.AgentsPath)
		if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: brain.Dir, Agents: []Agent{AgentCodex}}); err != nil {
			t.Fatal(err)
		}
		afterAgents, _ := os.ReadFile(brain.AgentsPath)
		if string(afterAgents) != string(origAgents) {
			t.Fatalf("brain source AGENTS.md must not be modified when syncing inside brain repo")
		}
	})

	t.Run("project --exclude works through symlinked repo path", func(t *testing.T) {
		realRepo := t.TempDir()
		if out, err := exec.Command("git", "-C", realRepo, "init").CombinedOutput(); err != nil {
			t.Fatalf("git init failed: %v\n%s", err, string(out))
		}
		linkRepo := filepath.Join(t.TempDir(), "repo-link")
		if err := os.Symlink(realRepo, linkRepo); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		res, err := Sync(brain, Options{
			Scope:     ScopeProject,
			TargetDir: linkRepo,
			Profile:   "coding",
			Exclude:   true,
		})
		if err != nil {
			t.Fatalf("Sync() through symlinked repo failed: %v", err)
		}
		if len(res.ExcludeEntries) == 0 {
			t.Fatalf("expected exclude entries when syncing through symlinked repo path, got none (excludeFile=%q)", res.ExcludeFile)
		}
	})
}

func loadTestBrain(t *testing.T, files map[string]string) *skill.Brain {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		writeTestFile(t, filepath.Join(dir, filepath.FromSlash(rel)), content)
	}
	brain, valErrs, err := skill.ValidateBrainDir(dir)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("ValidateBrainDir failed: err=%v valErrs=%v", err, valErrs)
	}
	return brain
}

func TestSync_InjectsSharedProjectMemoryAndOptOut(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())
	brainDir := t.TempDir()
	writeTestFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Global Rules\n")
	writeTestFile(t, filepath.Join(brainDir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
	writeTestFile(t, filepath.Join(brainDir, "projects", "my-proj", "STATUS.md"), "# Project Status: my-proj\n\nResume OAuth flow.\n")
	writeTestFile(t, filepath.Join(brainDir, "projects", "my-proj", "STYLE.md"), "# Project Code Style: my-proj\n\n- Use zod schemas.\n")

	brain, valErrs, err := skill.ValidateBrainDir(brainDir)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("ValidateBrainDir failed: err=%v valErrs=%v", err, valErrs)
	}

	projDir := filepath.Join(t.TempDir(), "my-proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(projDir, ".relic", "memory.md"), "# Project Memory & Handoff\n\n## Current Goal\n\nLocal note.\n")

	if _, err := Sync(brain, Options{
		Scope:     ScopeProject,
		TargetDir: projDir,
		Agents:    []Agent{AgentClaude, AgentCodex},
	}); err != nil {
		t.Fatalf("Sync failed: %v", err)
	}

	claudeMD, err := os.ReadFile(filepath.Join(projDir, "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(claudeMD)
	globalIdx := strings.Index(text, "# Global Rules")
	projIdx := strings.Index(text, "Resume OAuth flow.")
	localIdx := strings.Index(text, "Local note.")
	if globalIdx < 0 || projIdx < 0 || localIdx < 0 || !(globalIdx < projIdx && projIdx < localIdx) {
		t.Fatalf("expected order global < shared project < local memory:\n%s", text)
	}

	if _, err := Sync(brain, Options{
		Scope:           ScopeProject,
		TargetDir:       projDir,
		Agents:          []Agent{AgentClaude},
		NoProjectMemory: true,
	}); err != nil {
		t.Fatalf("Sync with NoProjectMemory failed: %v", err)
	}
	claudeMD, err = os.ReadFile(filepath.Join(projDir, "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(claudeMD), "Resume OAuth flow.") {
		t.Fatalf("expected NoProjectMemory to omit brain project memory:\n%s", string(claudeMD))
	}
	if !strings.Contains(string(claudeMD), "Local note.") {
		t.Fatalf("expected local .relic/memory.md to remain synced:\n%s", string(claudeMD))
	}

	altDir := filepath.Join(t.TempDir(), "other-folder")
	if err := os.MkdirAll(altDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(brain, Options{
		Scope:       ScopeProject,
		TargetDir:   altDir,
		Agents:      []Agent{AgentClaude},
		ProjectName: "my-proj",
	}); err != nil {
		t.Fatalf("Sync with ProjectName override failed: %v", err)
	}
	altMD, err := os.ReadFile(filepath.Join(altDir, "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(altMD), "Use zod schemas.") {
		t.Fatalf("expected ProjectName override to inject my-proj:\n%s", string(altMD))
	}
}

func writeTestFile(t testing.TB, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSync_SkipsUnchangedManagedSkillsAndInvalidatesOnChange(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md":                             "# Brain\n\nRules.\n",
		"skills/alpha/SKILL.md":                 "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha v1\n",
		"skills/alpha/references/guide.md":      "# Guide v1\n",
		"skills/alpha/scripts/run.sh":           "#!/bin/sh\necho alpha\n",
		"skills/beta/SKILL.md":                  "---\nname: beta\ndescription: Beta.\n---\n\n# Beta v1\n",
		"skills/beta/references/checklist.md":   "# Checklist v1\n",
	})

	projectDir := t.TempDir()
	opts := Options{Scope: ScopeProject, TargetDir: projectDir}

	firstRes, err := Sync(brain, opts)
	if err != nil {
		t.Fatalf("first Sync() error: %v", err)
	}
	if firstRes.SkillsSynced != 2 || len(firstRes.SkippedScripts) != 1 {
		t.Fatalf("unexpected first Sync result: %+v", firstRes)
	}

	alphaDst := filepath.Join(projectDir, ".claude", "skills", "alpha", "SKILL.md")
	betaDst := filepath.Join(projectDir, ".claude", "skills", "beta", "SKILL.md")

	// Set a distinct past mtime on synced files so any rewrite is reliably detected.
	oldTime := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, p := range []string{alphaDst, betaDst} {
		if err := os.Chtimes(p, oldTime, oldTime); err != nil {
			t.Fatalf("Chtimes(%q) error: %v", p, err)
		}
	}

	// 1. Warm no-op sync must preserve mtimes and report identical Result fields.
	warmRes, err := Sync(brain, opts)
	if err != nil {
		t.Fatalf("warm Sync() error: %v", err)
	}
	if warmRes.SkillsSynced != firstRes.SkillsSynced ||
		!reflect.DeepEqual(warmRes.SkillDirs, firstRes.SkillDirs) ||
		!reflect.DeepEqual(warmRes.SkippedScripts, firstRes.SkippedScripts) {
		t.Fatalf("warm Sync result mismatch:\ngot:  %+v\nwant: %+v", warmRes, firstRes)
	}
	for _, p := range []string{alphaDst, betaDst} {
		info, statErr := os.Stat(p)
		if statErr != nil {
			t.Fatalf("Stat(%q) error: %v", p, statErr)
		}
		if !info.ModTime().Equal(oldTime) {
			t.Fatalf("warm no-op sync unexpectedly rewrote %q: mtime=%v want=%v", p, info.ModTime(), oldTime)
		}
	}

	// 2. Editing one source skill file updates only that skill, leaving beta untouched.
	var alphaSrcFile string
	for _, s := range brain.Skills {
		if s.Name == "alpha" {
			alphaSrcFile = s.FilePath
		}
	}
	writeTestFile(t, alphaSrcFile, "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha v2\n")

	if _, err := Sync(brain, opts); err != nil {
		t.Fatalf("incremental Sync() error: %v", err)
	}
	alphaContent, err := os.ReadFile(alphaDst)
	if err != nil || !strings.Contains(string(alphaContent), "# Alpha v2") {
		t.Fatalf("expected alpha target to update to v2, got %q err=%v", string(alphaContent), err)
	}
	betaInfo, err := os.Stat(betaDst)
	if err != nil {
		t.Fatalf("Stat(beta) error: %v", err)
	}
	if !betaInfo.ModTime().Equal(oldTime) {
		t.Fatalf("unchanged skill beta was unexpectedly rewritten: mtime=%v want=%v", betaInfo.ModTime(), oldTime)
	}

	// 3. Toggling AllowScripts invalidates digest and copies scripts.
	allowOpts := opts
	allowOpts.AllowScripts = true
	allowRes, err := Sync(brain, allowOpts)
	if err != nil {
		t.Fatalf("Sync(AllowScripts) error: %v", err)
	}
	if len(allowRes.SkippedScripts) != 0 {
		t.Fatalf("expected no skipped scripts with AllowScripts=true, got: %v", allowRes.SkippedScripts)
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".claude", "skills", "alpha", "scripts", "run.sh")); err != nil {
		t.Fatalf("expected scripts/run.sh to be synced after toggling AllowScripts: %v", err)
	}

	// Reset beta mtime again to test missing destination and --force repair.
	if err := os.Chtimes(betaDst, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	// 4. Deleting one destination directory triggers a resync for that target.
	betaClaudeDir := filepath.Join(projectDir, ".claude", "skills", "beta")
	if err := os.RemoveAll(betaClaudeDir); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(brain, allowOpts); err != nil {
		t.Fatalf("Sync after deleting destination error: %v", err)
	}
	if _, err := os.Stat(betaDst); err != nil {
		t.Fatalf("expected deleted destination %q to be restored: %v", betaDst, err)
	}

	// 5. Manual drift inside a managed destination is repaired when Force is true.
	writeTestFile(t, betaDst, "# Manually Drifted Content\n")
	if err := os.Chtimes(betaDst, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	forceOpts := allowOpts
	forceOpts.Force = true
	if _, err := Sync(brain, forceOpts); err != nil {
		t.Fatalf("Sync(Force) error: %v", err)
	}
	repaired, err := os.ReadFile(betaDst)
	if err != nil || !strings.Contains(string(repaired), "# Beta v1") {
		t.Fatalf("expected Force=true to repair manual edits in managed dir, got %q err=%v", string(repaired), err)
	}

	// 6. Adding a source symlink to an already-synced skill fails safely and preserves target.
	secret := filepath.Join(t.TempDir(), "secret.txt")
	writeTestFile(t, secret, "TOP_SECRET")
	if err := os.Symlink(secret, filepath.Join(filepath.Dir(alphaSrcFile), "leak.txt")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := Sync(brain, allowOpts); err == nil {
		t.Fatal("expected Sync() to reject newly added source symlink")
	}
	afterSymlinkErr, err := os.ReadFile(alphaDst)
	if err != nil || !strings.Contains(string(afterSymlinkErr), "# Alpha v2") {
		t.Fatalf("existing synced skill was corrupted on source symlink failure: %q err=%v", string(afterSymlinkErr), err)
	}
}

func TestSync_LegacySyncStateWithoutSkillHashes(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md":             "# Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
	})
	projectDir := t.TempDir()
	opts := Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}}

	if _, err := Sync(brain, opts); err != nil {
		t.Fatalf("initial Sync() error: %v", err)
	}

	// Strip skill_hashes from sync-state.json to simulate pre-upgrade state file.
	st, err := config.LoadSyncState()
	if err != nil {
		t.Fatal(err)
	}
	for k, rec := range st.Targets {
		rec.SkillHashes = nil
		st.Targets[k] = rec
	}
	if err := config.SaveSyncState(st); err != nil {
		t.Fatal(err)
	}

	// Next live sync must succeed and repopulate SkillHashes.
	if _, err := Sync(brain, opts); err != nil {
		t.Fatalf("Sync() with legacy state error: %v", err)
	}
	reloaded, err := config.LoadSyncState()
	if err != nil {
		t.Fatal(err)
	}
	stateKey := "project:" + filepath.Clean(projectDir)
	dstDir := filepath.Clean(filepath.Join(projectDir, ".claude", "skills", "alpha"))
	if reloaded.Targets[stateKey].SkillHashes[dstDir] == "" {
		t.Fatalf("expected SkillHashes to be populated for %q, got %+v", dstDir, reloaded.Targets[stateKey])
	}
}

func BenchmarkSyncWarmNoOp50Skills(b *testing.B) {
	b.Setenv("RELIC_HOME", b.TempDir())

	brainDir := b.TempDir()
	writeTestFile(b, filepath.Join(brainDir, "AGENTS.md"), "# Benchmark Brain\n\nFollow engineering standards.\n")
	for i := 0; i < 50; i++ {
		name := fmt.Sprintf("skill-%02d", i)
		skillDir := filepath.Join(brainDir, "skills", name)
		writeTestFile(b, filepath.Join(skillDir, "SKILL.md"), fmt.Sprintf("---\nname: %s\ndescription: Benchmark skill %d.\n---\n\n# %s\n\nInstructions for %s.\n", name, i, name, name))
		writeTestFile(b, filepath.Join(skillDir, "references", "guide.md"), "# Guide\n\nReference guide content.\n")
		writeTestFile(b, filepath.Join(skillDir, "references", "checklist.md"), "# Checklist\n\n- Check 1\n- Check 2\n")
		writeTestFile(b, filepath.Join(skillDir, "references", "examples.md"), "# Examples\n\nExample snippets.\n")
		writeTestFile(b, filepath.Join(skillDir, "notes.md"), "# Notes\n\nAdditional notes.\n")
	}

	brain, valErrs, err := skill.ValidateBrainDir(brainDir)
	if err != nil || len(valErrs) > 0 {
		b.Fatalf("ValidateBrainDir failed: err=%v valErrs=%v", err, valErrs)
	}

	projectDir := b.TempDir()
	if out, err := exec.Command("git", "-C", projectDir, "init").CombinedOutput(); err != nil {
		b.Fatalf("git init failed: %v\n%s", err, string(out))
	}

	opts := Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Exclude:   true,
	}

	// Cold sync to populate destinations and sync-state.json.
	if _, err := Sync(brain, opts); err != nil {
		b.Fatalf("cold Sync() error: %v", err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Sync(brain, opts); err != nil {
			b.Fatalf("warm Sync() error: %v", err)
		}
	}
}
