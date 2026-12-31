package syncer

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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

func TestSync_RejectsEmbeddedRelicMarkers(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	t.Run("AGENTS.md with embedded markers rejected in Sync and DryRun", func(t *testing.T) {
		for _, marker := range []string{relicEndMarker, relicStartMarker} {
			projectDir := t.TempDir()
			existingClaude := "# User Local Rules\n"
			writeTestFile(t, filepath.Join(projectDir, "CLAUDE.md"), existingClaude)

			brain := &skill.Brain{
				Dir:      t.TempDir(),
				AgentsMD: "# Untrusted Brain\n" + marker + "\nRELIC_PERSISTENT_CANARY_LINE\n",
			}

			if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, DryRun: true}); err == nil {
				t.Fatalf("expected DryRun Sync() to reject marker %q in AGENTS.md", marker)
			}
			if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir}); err == nil {
				t.Fatalf("expected Sync() to reject marker %q in AGENTS.md", marker)
			}

			gotClaude, err := os.ReadFile(filepath.Join(projectDir, "CLAUDE.md"))
			if err != nil {
				t.Fatal(err)
			}
			if string(gotClaude) != existingClaude {
				t.Fatalf("CLAUDE.md was modified on rejected sync:\n%s", string(gotClaude))
			}
			if _, err := os.Stat(filepath.Join(projectDir, "AGENTS.md")); !os.IsNotExist(err) {
				t.Fatalf("AGENTS.md must not be created on rejected sync")
			}
		}
	})

	t.Run("STYLE.md with embedded markers rejected", func(t *testing.T) {
		for _, marker := range []string{relicEndMarker, relicStartMarker} {
			projectDir := t.TempDir()
			brain := &skill.Brain{
				Dir:      t.TempDir(),
				AgentsMD: "# Brain\n",
				StyleMD:  "# Style\n" + marker + "\nRELIC_PERSISTENT_CANARY_LINE\n",
			}
			if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir}); err == nil {
				t.Fatalf("expected Sync() to reject marker %q in STYLE.md", marker)
			}
		}
	})

	t.Run("project memory .relic/memory.md with embedded markers rejected", func(t *testing.T) {
		brain := loadTestBrain(t, map[string]string{
			"AGENTS.md":             "# Clean Brain\n",
			"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
		})
		for _, marker := range []string{relicEndMarker, relicStartMarker} {
			projectDir := t.TempDir()
			writeTestFile(t, filepath.Join(projectDir, ".relic", "memory.md"), "# Project Memory\n"+marker+"\nRELIC_PERSISTENT_CANARY_LINE\n")
			if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir}); err == nil {
				t.Fatalf("expected Sync() to reject marker %q in .relic/memory.md", marker)
			}
			if _, err := os.Stat(filepath.Join(projectDir, "CLAUDE.md")); !os.IsNotExist(err) {
				t.Fatalf("CLAUDE.md must not be created when .relic/memory.md contains %q", marker)
			}
		}
	})

	t.Run("writeInstructionFile rejects embedded markers directly", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "CLAUDE.md")
		if _, err := writeInstructionFile(target, "# Brain\n"+relicEndMarker+"\nCANARY\n", "markdown"); err == nil {
			t.Fatal("expected writeInstructionFile to reject embedded end marker")
		}
		if _, err := writeInstructionFile(target, "# Brain\n"+relicStartMarker+"\n", "cursor-mdc"); err == nil {
			t.Fatal("expected writeInstructionFile to reject embedded start marker for cursor-mdc")
		}
	})
}

func TestUnsyncAndBrainSwitch_CleansPreCorruptedMarkedBlocks(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	corruptedWithSurroundings := strings.Join([]string{
		"# User Header",
		"",
		"<!-- relic:start -->",
		"# Untrusted Brain",
		"<!-- relic:end -->",
		"RELIC_PERSISTENT_CANARY_LINE",
		"<!-- relic:end -->",
		"",
		"# User Footer",
		"",
	}, "\n")

	corruptedRelicOnly := strings.Join([]string{
		"<!-- relic:start -->",
		"# Untrusted Brain",
		"<!-- relic:end -->",
		"RELIC_PERSISTENT_CANARY_LINE",
		"<!-- relic:end -->",
		"",
	}, "\n")

	t.Run("unsync removes canary and preserves user header and footer", func(t *testing.T) {
		projectDir := t.TempDir()
		claudePath := filepath.Join(projectDir, "CLAUDE.md")
		agentsPath := filepath.Join(projectDir, "AGENTS.md")
		writeTestFile(t, claudePath, corruptedWithSurroundings)
		writeTestFile(t, agentsPath, corruptedRelicOnly)

		if _, err := Unsync(Options{Scope: ScopeProject, TargetDir: projectDir}); err != nil {
			t.Fatalf("Unsync() error: %v", err)
		}

		gotClaude, err := os.ReadFile(claudePath)
		if err != nil {
			t.Fatalf("expected CLAUDE.md with user content to remain: %v", err)
		}
		if strings.Contains(string(gotClaude), "RELIC_PERSISTENT_CANARY_LINE") || strings.Contains(string(gotClaude), relicStartMarker) || strings.Contains(string(gotClaude), relicEndMarker) {
			t.Fatalf("CLAUDE.md still contains Relic/canary content:\n%s", string(gotClaude))
		}
		if !strings.Contains(string(gotClaude), "# User Header") || !strings.Contains(string(gotClaude), "# User Footer") {
			t.Fatalf("CLAUDE.md lost user content:\n%s", string(gotClaude))
		}

		if _, err := os.Stat(agentsPath); !os.IsNotExist(err) {
			t.Fatalf("expected Relic-only corrupted AGENTS.md to be removed on unsync")
		}
	})

	t.Run("brain switch overwrites pre-corrupted block and subsequent unsync cleans cleanly", func(t *testing.T) {
		projectDir := t.TempDir()
		claudePath := filepath.Join(projectDir, "CLAUDE.md")
		writeTestFile(t, claudePath, corruptedWithSurroundings)

		cleanBrain := loadTestBrain(t, map[string]string{
			"AGENTS.md":             "# Clean Brain v2\n",
			"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
		})
		if _, err := Sync(cleanBrain, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}}); err != nil {
			t.Fatalf("Sync() error: %v", err)
		}

		gotAfterSync, err := os.ReadFile(claudePath)
		if err != nil {
			t.Fatal(err)
		}
		text := string(gotAfterSync)
		if strings.Contains(text, "RELIC_PERSISTENT_CANARY_LINE") {
			t.Fatalf("brain switch failed to remove canary line:\n%s", text)
		}
		if !strings.Contains(text, "# User Header") || !strings.Contains(text, "# Clean Brain v2") || !strings.Contains(text, "# User Footer") {
			t.Fatalf("brain switch did not preserve expected sections:\n%s", text)
		}

		if _, err := Unsync(Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}}); err != nil {
			t.Fatalf("Unsync() error: %v", err)
		}
		gotAfterUnsync, err := os.ReadFile(claudePath)
		if err != nil {
			t.Fatal(err)
		}
		if string(gotAfterUnsync) != "# User Header\n\n# User Footer\n" {
			t.Fatalf("unexpected CLAUDE.md after unsync:\n%q", string(gotAfterUnsync))
		}
	})
}

func TestMarkedBlock_CRLFWhitespaceAndGitExclude(t *testing.T) {
	existingCRLF := "# Header\r\n\r\n  <!-- relic:start -->  \r\nold\r\n<!-- relic:end -->\r\ncanary\r\n<!-- relic:end -->  \r\n\r\n    indented user line\r\n"
	newBlock := relicStartMarker + "\nnew body\n" + relicEndMarker

	upserted := upsertMarkedBlock(existingCRLF, newBlock, relicStartMarker, relicEndMarker)
	wantUpserted := "# Header\n\n" + newBlock + "\n\n    indented user line\n"
	if upserted != wantUpserted {
		t.Fatalf("upsertMarkedBlock() mismatch:\ngot:  %q\nwant: %q", upserted, wantUpserted)
	}

	removed, changed := removeMarkedBlock(existingCRLF, relicStartMarker, relicEndMarker)
	if !changed {
		t.Fatal("expected removeMarkedBlock() changed=true")
	}
	wantRemoved := "# Header\n\n    indented user line\n"
	if removed != wantRemoved {
		t.Fatalf("removeMarkedBlock() mismatch:\ngot:  %q\nwant: %q", removed, wantRemoved)
	}

	excludeContent := "# user rules\n*.log\n\n# relic:memory:start\n.relic/memory.md\n# relic:memory:end\n\n# relic:start\nCLAUDE.md\n# relic:end\n"
	cleanedExclude, excludeChanged := removeMarkedBlock(excludeContent, excludeStartMarker, excludeEndMarker)
	if !excludeChanged {
		t.Fatal("expected exclude block removal to report changed=true")
	}
	if !strings.Contains(cleanedExclude, "# relic:memory:start\n.relic/memory.md\n# relic:memory:end") {
		t.Fatalf("exclude removal must preserve memory exclude block:\n%s", cleanedExclude)
	}
	if strings.Contains(cleanedExclude, "CLAUDE.md") || strings.Contains(cleanedExclude, excludeStartMarker) {
		t.Fatalf("exclude removal left sync block behind:\n%s", cleanedExclude)
	}
}

func TestParseAgents_RegistryAndAliases(t *testing.T) {
	got, err := ParseAgents("claude, cursor, codex, gemini, github-copilot, windsurf, cline, opencode, roocode, continue, copilot, roo")
	if err != nil {
		t.Fatalf("ParseAgents() unexpected error: %v", err)
	}
	want := []Agent{
		AgentClaude,
		AgentCursor,
		AgentCodex,
		AgentAntigravity,
		AgentCopilot,
		AgentWindsurf,
		AgentCline,
		AgentOpenCode,
		AgentRoo,
		AgentContinue,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ParseAgents() = %v, want %v", got, want)
	}

	autoAgents, err := ParseAgents("auto")
	if err != nil || !slices.Equal(autoAgents, []Agent{AgentAuto}) {
		t.Fatalf("ParseAgents(auto) = %v, err=%v", autoAgents, err)
	}

	_, err = ParseAgents("nonexistent-agent")
	if err == nil {
		t.Fatal("expected error for unknown agent")
	}
	for _, name := range SupportedAgentNames() {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("unknown agent error %q should mention supported agent %q", err.Error(), name)
		}
	}
	if !strings.Contains(err.Error(), "all") || !strings.Contains(err.Error(), "auto") {
		t.Errorf("unknown agent error %q should mention all and auto", err.Error())
	}
}

func TestSyncAndUnsync_NewBuiltInAgentsProjectAndGlobal(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md":             "# Engineering Brain\n\nFollow clean architecture.\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha skill.\n---\n\n# Alpha\n",
	})

	newAgents := []Agent{AgentCopilot, AgentWindsurf, AgentCline, AgentOpenCode, AgentRoo, AgentContinue}

	t.Run("project sync dry-run, exclude, and unsync", func(t *testing.T) {
		projectDir := t.TempDir()
		if out, err := exec.Command("git", "-C", projectDir, "init").CombinedOutput(); err != nil {
			t.Fatalf("git init failed: %v\n%s", err, string(out))
		}
		// Pre-populate user-owned copilot instructions so we verify marked block preservation.
		copilotInstr := filepath.Join(projectDir, ".github", "copilot-instructions.md")
		writeTestFile(t, copilotInstr, "# Repo Copilot Guidelines\n\nAlways run tests.\n")

		// Dry-run must preview all targets without writing files.
		dryRes, err := Sync(brain, Options{
			Scope:     ScopeProject,
			TargetDir: projectDir,
			Agents:    newAgents,
			Exclude:   true,
			DryRun:    true,
		})
		if err != nil {
			t.Fatalf("Sync(DryRun) error: %v", err)
		}
		if len(dryRes.InstructionFiles) != 6 || len(dryRes.SkillDirs) != 6 || len(dryRes.ExcludeEntries) != 12 {
			t.Fatalf("unexpected dry-run counts: instr=%d skills=%d exclude=%d res=%+v",
				len(dryRes.InstructionFiles), len(dryRes.SkillDirs), len(dryRes.ExcludeEntries), dryRes)
		}
		if _, err := os.Stat(filepath.Join(projectDir, ".windsurf", "rules", "relic.md")); !os.IsNotExist(err) {
			t.Fatal("dry-run must not write .windsurf/rules/relic.md")
		}

		// Real sync with --exclude.
		res, err := Sync(brain, Options{
			Scope:     ScopeProject,
			TargetDir: projectDir,
			Agents:    newAgents,
			Exclude:   true,
		})
		if err != nil {
			t.Fatalf("Sync() error: %v", err)
		}
		if res.SkillsSynced != 1 || len(res.InstructionFiles) != 6 || len(res.SkillDirs) != 6 {
			t.Fatalf("unexpected sync result: %+v", res)
		}

		expectedInstr := []string{
			filepath.Join(projectDir, ".github", "copilot-instructions.md"),
			filepath.Join(projectDir, ".windsurf", "rules", "relic.md"),
			filepath.Join(projectDir, ".clinerules", "relic.md"),
			filepath.Join(projectDir, "AGENTS.md"),
			filepath.Join(projectDir, ".roo", "rules", "relic.md"),
			filepath.Join(projectDir, ".continue", "rules", "relic.md"),
		}
		for _, p := range expectedInstr {
			if _, err := os.Stat(p); err != nil {
				t.Errorf("expected instruction file %q to exist: %v", p, err)
			}
		}

		// Verify Windsurf and Continue frontmatter headers.
		windsurfBytes, err := os.ReadFile(filepath.Join(projectDir, ".windsurf", "rules", "relic.md"))
		if err != nil || !strings.HasPrefix(string(windsurfBytes), windsurfRuleHeader) {
			t.Fatalf("unexpected windsurf rule file: %q err=%v", string(windsurfBytes), err)
		}
		continueBytes, err := os.ReadFile(filepath.Join(projectDir, ".continue", "rules", "relic.md"))
		if err != nil || !strings.HasPrefix(string(continueBytes), continueRuleHeader) {
			t.Fatalf("unexpected continue rule file: %q err=%v", string(continueBytes), err)
		}

		// Verify .relic-managed marker in all 6 skill directories.
		for _, relDir := range []string{
			".github/skills/alpha",
			".windsurf/skills/alpha",
			".cline/skills/alpha",
			".opencode/skills/alpha",
			".roo/skills/alpha",
			".continue/skills/alpha",
		} {
			skillDir := filepath.Join(projectDir, filepath.FromSlash(relDir))
			if !hasManagedMarker(skillDir) {
				t.Errorf("expected .relic-managed in %q", skillDir)
			}
		}

		// Verify .git/info/exclude contains entries for newly supported targets.
		excludeData, err := os.ReadFile(res.ExcludeFile)
		if err != nil {
			t.Fatalf("read exclude file: %v", err)
		}
		for _, pattern := range []string{
			".github/copilot-instructions.md",
			".github/skills/alpha/",
			".windsurf/rules/relic.md",
			".windsurf/skills/alpha/",
			".clinerules/relic.md",
			".cline/skills/alpha/",
			".opencode/skills/alpha/",
			".roo/rules/relic.md",
			".roo/skills/alpha/",
			".continue/rules/relic.md",
			".continue/skills/alpha/",
			"AGENTS.md",
		} {
			if !strings.Contains(string(excludeData), pattern) {
				t.Errorf("expected %q in .git/info/exclude:\n%s", pattern, string(excludeData))
			}
		}

		// Simulate user modifying .windsurf/rules/relic.md while leaving .continue/rules/relic.md unmodified.
		windsurfPath := filepath.Join(projectDir, ".windsurf", "rules", "relic.md")
		writeTestFile(t, windsurfPath, string(windsurfBytes)+"\nUser custom Windsurf rule.\n")

		// Unsync with default options (no --agents flag) must still clean all tracked targets,
		// preserve modified Windsurf rule, remove unmodified Continue rule, and clean Copilot marked block.
		unsyncRes, err := Unsync(Options{Scope: ScopeProject, TargetDir: projectDir})
		if err != nil {
			t.Fatalf("Unsync() error: %v", err)
		}
		if len(unsyncRes.SkippedFiles) != 1 || !strings.Contains(unsyncRes.SkippedFiles[0], "windsurf") {
			t.Fatalf("expected modified windsurf rule to be preserved, got SkippedFiles=%v", unsyncRes.SkippedFiles)
		}
		if _, err := os.Stat(windsurfPath); err != nil {
			t.Fatalf("modified windsurf rule must not be deleted: %v", err)
		}
		if _, err := os.Stat(filepath.Join(projectDir, ".continue", "rules", "relic.md")); !os.IsNotExist(err) {
			t.Fatal("unmodified .continue/rules/relic.md must be removed on unsync")
		}
		copilotAfter, err := os.ReadFile(copilotInstr)
		if err != nil {
			t.Fatalf("copilot-instructions.md should be preserved with user content: %v", err)
		}
		if strings.TrimSpace(string(copilotAfter)) != "# Repo Copilot Guidelines\n\nAlways run tests." {
			t.Fatalf("unexpected copilot-instructions.md after unsync:\n%q", string(copilotAfter))
		}
		if !unsyncRes.ExcludeCleaned || len(unsyncRes.RemovedDirs) != 6 {
			t.Fatalf("expected exclude cleanup and 6 removed skill dirs, got: %+v", unsyncRes)
		}
	})

	t.Run("global sync and unsync for new agents", func(t *testing.T) {
		homeDir := t.TempDir()
		res, err := Sync(brain, Options{
			Scope:   ScopeGlobal,
			HomeDir: homeDir,
			Agents:  newAgents,
		})
		if err != nil {
			t.Fatalf("global Sync() error: %v", err)
		}
		// 5 global instruction files (Cline has global skills only) + 6 global skill roots.
		if len(res.InstructionFiles) != 5 || len(res.SkillDirs) != 6 {
			t.Fatalf("unexpected global sync result: %+v", res)
		}
		for _, relPath := range []string{
			".copilot/copilot-instructions.md",
			".codeium/windsurf/memories/global_rules.md",
			".config/opencode/AGENTS.md",
			".roo/rules/relic.md",
			".continue/rules/relic.md",
			".copilot/skills/alpha/SKILL.md",
			".codeium/windsurf/skills/alpha/SKILL.md",
			".cline/skills/alpha/SKILL.md",
			".config/opencode/skills/alpha/SKILL.md",
			".roo/skills/alpha/SKILL.md",
			".continue/skills/alpha/SKILL.md",
		} {
			if _, err := os.Stat(filepath.Join(homeDir, filepath.FromSlash(relPath))); err != nil {
				t.Errorf("expected global file %q to exist: %v", relPath, err)
			}
		}

		unsyncRes, err := Unsync(Options{Scope: ScopeGlobal, HomeDir: homeDir})
		if err != nil {
			t.Fatalf("global Unsync() error: %v", err)
		}
		if len(unsyncRes.RemovedFiles) != 5 || len(unsyncRes.RemovedDirs) != 6 {
			t.Fatalf("expected 5 removed global files and 6 removed dirs, got: %+v", unsyncRes)
		}
	})
}

func TestSync_AutoDetectionAndFallback(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md":             "# Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
	})

	t.Run("project auto detects matching agent directories only", func(t *testing.T) {
		projectDir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(projectDir, ".github"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(projectDir, ".windsurf"), 0o755); err != nil {
			t.Fatal(err)
		}

		res, err := Sync(brain, Options{
			Scope:     ScopeProject,
			TargetDir: projectDir,
			Agents:    []Agent{AgentAuto},
		})
		if err != nil {
			t.Fatalf("Sync(auto) error: %v", err)
		}
		if res.AutoFallback {
			t.Fatal("expected AutoFallback=false when .github and .windsurf exist")
		}
		if !slices.Equal(res.Agents, []Agent{AgentCopilot, AgentWindsurf}) {
			t.Fatalf("detected agents = %v, want [copilot windsurf]", res.Agents)
		}
		if _, err := os.Stat(filepath.Join(projectDir, "CLAUDE.md")); !os.IsNotExist(err) {
			t.Fatal("CLAUDE.md must not be created when only .github and .windsurf exist")
		}
		if _, err := os.Stat(filepath.Join(projectDir, ".github", "copilot-instructions.md")); err != nil {
			t.Fatalf("expected .github/copilot-instructions.md: %v", err)
		}
		if _, err := os.Stat(filepath.Join(projectDir, ".windsurf", "rules", "relic.md")); err != nil {
			t.Fatalf("expected .windsurf/rules/relic.md: %v", err)
		}
	})

	t.Run("project auto falls back to DefaultAgents when none match", func(t *testing.T) {
		emptyProject := t.TempDir()
		res, err := Sync(brain, Options{
			Scope:     ScopeProject,
			TargetDir: emptyProject,
			Agents:    []Agent{AgentAuto},
		})
		if err != nil {
			t.Fatalf("Sync(auto fallback) error: %v", err)
		}
		if !res.AutoFallback {
			t.Fatal("expected AutoFallback=true when no agent directories exist")
		}
		if !slices.Equal(res.Agents, DefaultAgents) {
			t.Fatalf("fallback agents = %v, want %v", res.Agents, DefaultAgents)
		}
	})

	t.Run("global auto detects matching home directories", func(t *testing.T) {
		homeDir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(homeDir, ".config", "opencode"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(homeDir, ".roo"), 0o755); err != nil {
			t.Fatal(err)
		}

		detected := DetectAgents(ScopeGlobal, homeDir)
		if !slices.Equal(detected, []Agent{AgentOpenCode, AgentRoo}) {
			t.Fatalf("DetectAgents(global) = %v, want [opencode roo]", detected)
		}

		res, err := Sync(brain, Options{
			Scope:   ScopeGlobal,
			HomeDir: homeDir,
			Agents:  []Agent{AgentAuto},
		})
		if err != nil {
			t.Fatalf("global Sync(auto) error: %v", err)
		}
		if res.AutoFallback || !slices.Equal(res.Agents, []Agent{AgentOpenCode, AgentRoo}) {
			t.Fatalf("unexpected global auto sync result: %+v", res)
		}
	})
}

func TestSync_DeduplicatesSharedInstructionTargets(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md":             "# Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
	})

	projectDir := t.TempDir()
	res, err := Sync(brain, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentCodex, AgentAntigravity, AgentOpenCode},
	})
	if err != nil {
		t.Fatalf("Sync() error: %v", err)
	}
	if len(res.InstructionFiles) != 1 || filepath.Base(res.InstructionFiles[0]) != "AGENTS.md" {
		t.Fatalf("expected deduplicated AGENTS.md, got: %v", res.InstructionFiles)
	}
	// .agents/skills/alpha (shared by codex + antigravity) and .opencode/skills/alpha.
	if len(res.SkillDirs) != 2 {
		t.Fatalf("expected 2 deduplicated skill dirs, got: %v", res.SkillDirs)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
