package syncer

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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

func TestSync_PrunesDeletedDisabledAndOutOfProfileSkills(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	t.Run("deleted and disabled skills are pruned and dropped from sync-state", func(t *testing.T) {
		projectDir := t.TempDir()
		brainV1 := loadTestBrain(t, map[string]string{
			"AGENTS.md":                "# Brain\n",
			"skills/keep/SKILL.md":     "---\nname: keep\ndescription: Keep.\n---\n\n# Keep\n",
			"skills/removed/SKILL.md":  "---\nname: removed\ndescription: Removed.\n---\n\n# Removed\n",
			"skills/disabled/SKILL.md": "---\nname: disabled\ndescription: Disabled.\n---\n\n# Disabled\n",
		})
		if _, err := Sync(brainV1, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}}); err != nil {
			t.Fatalf("initial Sync() error: %v", err)
		}

		brainV2 := loadTestBrain(t, map[string]string{
			"AGENTS.md":                "# Brain\n",
			"skills/keep/SKILL.md":     "---\nname: keep\ndescription: Keep.\n---\n\n# Keep\n",
			"skills/disabled/SKILL.md": "---\nname: disabled\ndescription: Disabled.\ndisable-model-invocation: true\n---\n\n# Disabled\n",
		})

		res, err := Sync(brainV2, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}})
		if err != nil {
			t.Fatalf("second Sync() error: %v", err)
		}

		removedDir := filepath.Join(projectDir, ".claude", "skills", "removed")
		disabledDir := filepath.Join(projectDir, ".claude", "skills", "disabled")
		keepDir := filepath.Join(projectDir, ".claude", "skills", "keep")
		wantPruned := []string{disabledDir, removedDir}
		if !slices.Equal(res.PrunedDirs, wantPruned) {
			t.Fatalf("PrunedDirs = %v, want %v", res.PrunedDirs, wantPruned)
		}
		for _, gone := range wantPruned {
			if _, err := os.Stat(gone); !os.IsNotExist(err) {
				t.Fatalf("expected stale skill %q to be deleted, stat err=%v", gone, err)
			}
		}
		if _, err := os.Stat(filepath.Join(keepDir, "SKILL.md")); err != nil {
			t.Fatalf("expected active skill %q to remain: %v", keepDir, err)
		}

		state, err := config.LoadSyncState()
		if err != nil {
			t.Fatalf("LoadSyncState() error: %v", err)
		}
		rec := state.Targets["project:"+filepath.Clean(projectDir)]
		if !slices.Equal(rec.SkillDirs, []string{keepDir}) {
			t.Fatalf("sync-state SkillDirs = %v, want [%s]", rec.SkillDirs, keepDir)
		}
	})

	t.Run("switching profile prunes prior profile skills and updates git exclude", func(t *testing.T) {
		projectDir := t.TempDir()
		if out, err := exec.Command("git", "-C", projectDir, "init").CombinedOutput(); err != nil {
			t.Fatalf("git init failed: %v\n%s", err, string(out))
		}

		brain := loadTestBrain(t, map[string]string{
			"AGENTS.md":               "# Brain\n",
			"skills/ui-kit/SKILL.md":  "---\nname: ui-kit\ndescription: UI.\nprofiles: [ui]\n---\n\n# UI\n",
			"skills/sec-ops/SKILL.md": "---\nname: sec-ops\ndescription: Security.\nprofiles: [security]\n---\n\n# Security\n",
		})

		if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Profile: "ui", Exclude: true}); err != nil {
			t.Fatalf("Sync(ui) error: %v", err)
		}

		res, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Profile: "security", Exclude: true})
		if err != nil {
			t.Fatalf("Sync(security) error: %v", err)
		}
		if len(res.PrunedDirs) != 3 {
			t.Fatalf("expected 3 pruned ui-kit dirs (agents/claude/cursor), got %v", res.PrunedDirs)
		}
		for _, root := range []string{".agents", ".claude", ".cursor"} {
			if _, err := os.Stat(filepath.Join(projectDir, root, "skills", "ui-kit")); !os.IsNotExist(err) {
				t.Errorf("expected %s/skills/ui-kit to be pruned", root)
			}
			if _, err := os.Stat(filepath.Join(projectDir, root, "skills", "sec-ops", "SKILL.md")); err != nil {
				t.Errorf("expected %s/skills/sec-ops to exist: %v", root, err)
			}
		}

		excludeData, err := os.ReadFile(res.ExcludeFile)
		if err != nil {
			t.Fatalf("read exclude file: %v", err)
		}
		excludeText := string(excludeData)
		if strings.Contains(excludeText, "ui-kit") {
			t.Fatalf("pruned ui-kit skill must be removed from .git/info/exclude:\n%s", excludeText)
		}
		if !strings.Contains(excludeText, ".claude/skills/sec-ops/") {
			t.Fatalf("active sec-ops skill must be present in .git/info/exclude:\n%s", excludeText)
		}
	})

	t.Run("NoPrune preserves previously synced skills and sync-state entries", func(t *testing.T) {
		projectDir := t.TempDir()
		brain := loadTestBrain(t, map[string]string{
			"AGENTS.md":               "# Brain\n",
			"skills/ui-kit/SKILL.md":  "---\nname: ui-kit\ndescription: UI.\nprofiles: [ui]\n---\n\n# UI\n",
			"skills/sec-ops/SKILL.md": "---\nname: sec-ops\ndescription: Security.\nprofiles: [security]\n---\n\n# Security\n",
		})

		if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}, Profile: "ui"}); err != nil {
			t.Fatalf("Sync(ui) error: %v", err)
		}
		res, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}, Profile: "security", NoPrune: true})
		if err != nil {
			t.Fatalf("Sync(security, NoPrune) error: %v", err)
		}
		if len(res.PrunedDirs) != 0 {
			t.Fatalf("expected no pruned dirs with NoPrune=true, got %v", res.PrunedDirs)
		}
		uiDir := filepath.Join(projectDir, ".claude", "skills", "ui-kit")
		secDir := filepath.Join(projectDir, ".claude", "skills", "sec-ops")
		if _, err := os.Stat(filepath.Join(uiDir, "SKILL.md")); err != nil {
			t.Fatalf("expected ui-kit to remain with NoPrune=true: %v", err)
		}
		state, err := config.LoadSyncState()
		if err != nil {
			t.Fatalf("LoadSyncState() error: %v", err)
		}
		rec := state.Targets["project:"+filepath.Clean(projectDir)]
		if !slices.Contains(rec.SkillDirs, uiDir) || !slices.Contains(rec.SkillDirs, secDir) {
			t.Fatalf("expected both ui-kit and sec-ops in sync-state, got %v", rec.SkillDirs)
		}
	})

	t.Run("partial --agents prunes only targeted agent roots and preserves others", func(t *testing.T) {
		projectDir := t.TempDir()
		brainV1 := loadTestBrain(t, map[string]string{
			"AGENTS.md":            "# Brain\n",
			"skills/keep/SKILL.md": "---\nname: keep\ndescription: Keep.\n---\n\n# Keep\n",
			"skills/old/SKILL.md":  "---\nname: old\ndescription: Old.\n---\n\n# Old\n",
		})
		if _, err := Sync(brainV1, Options{Scope: ScopeProject, TargetDir: projectDir}); err != nil {
			t.Fatalf("initial Sync() error: %v", err)
		}

		brainV2 := loadTestBrain(t, map[string]string{
			"AGENTS.md":            "# Brain\n",
			"skills/keep/SKILL.md": "---\nname: keep\ndescription: Keep.\n---\n\n# Keep\n",
		})
		res, err := Sync(brainV2, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}})
		if err != nil {
			t.Fatalf("partial Sync(claude) error: %v", err)
		}

		claudeOld := filepath.Join(projectDir, ".claude", "skills", "old")
		cursorOld := filepath.Join(projectDir, ".cursor", "skills", "old")
		agentsOld := filepath.Join(projectDir, ".agents", "skills", "old")
		if !slices.Equal(res.PrunedDirs, []string{claudeOld}) {
			t.Fatalf("PrunedDirs = %v, want [%s]", res.PrunedDirs, claudeOld)
		}
		if _, err := os.Stat(claudeOld); !os.IsNotExist(err) {
			t.Fatalf("expected %q to be pruned", claudeOld)
		}
		if _, err := os.Stat(filepath.Join(cursorOld, "SKILL.md")); err != nil {
			t.Fatalf("expected cursor skill %q to remain intact: %v", cursorOld, err)
		}
		if _, err := os.Stat(filepath.Join(agentsOld, "SKILL.md")); err != nil {
			t.Fatalf("expected agents skill %q to remain intact: %v", agentsOld, err)
		}

		state, err := config.LoadSyncState()
		if err != nil {
			t.Fatalf("LoadSyncState() error: %v", err)
		}
		rec := state.Targets["project:"+filepath.Clean(projectDir)]
		if slices.Contains(rec.SkillDirs, claudeOld) {
			t.Fatalf("pruned claude skill must not remain in sync-state: %v", rec.SkillDirs)
		}
		if !slices.Contains(rec.SkillDirs, cursorOld) || !slices.Contains(rec.SkillDirs, agentsOld) {
			t.Fatalf("unrequested agent skills must remain tracked in sync-state: %v", rec.SkillDirs)
		}
	})

	t.Run("unmanaged stale dir and symlink are skipped with warning even with Force", func(t *testing.T) {
		projectDir := t.TempDir()
		brainV1 := loadTestBrain(t, map[string]string{
			"AGENTS.md":               "# Brain\n",
			"skills/keep/SKILL.md":    "---\nname: keep\ndescription: Keep.\n---\n\n# Keep\n",
			"skills/unmarked/SKILL.md": "---\nname: unmarked\ndescription: Unmarked.\n---\n\n# Unmarked\n",
			"skills/linked/SKILL.md":  "---\nname: linked\ndescription: Linked.\n---\n\n# Linked\n",
		})
		if _, err := Sync(brainV1, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}}); err != nil {
			t.Fatalf("initial Sync() error: %v", err)
		}

		unmarkedDir := filepath.Join(projectDir, ".claude", "skills", "unmarked")
		if err := os.Remove(filepath.Join(unmarkedDir, ManagedMarkerFile)); err != nil {
			t.Fatal(err)
		}

		linkedDir := filepath.Join(projectDir, ".claude", "skills", "linked")
		externalDir := t.TempDir()
		writeTestFile(t, filepath.Join(externalDir, ManagedMarkerFile), managedMarkerContent)
		writeTestFile(t, filepath.Join(externalDir, "keep.txt"), "external")
		if err := os.RemoveAll(linkedDir); err != nil {
			t.Fatal(err)
		}
		symlinkCreated := true
		if err := os.Symlink(externalDir, linkedDir); err != nil {
			symlinkCreated = false
		}

		brainV2 := loadTestBrain(t, map[string]string{
			"AGENTS.md":            "# Brain\n",
			"skills/keep/SKILL.md": "---\nname: keep\ndescription: Keep.\n---\n\n# Keep\n",
		})
		res, err := Sync(brainV2, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}, Force: true})
		if err != nil {
			t.Fatalf("Sync(Force) error: %v", err)
		}
		if len(res.PrunedDirs) != 0 {
			t.Fatalf("expected no pruned dirs for unmarked/symlink targets, got %v", res.PrunedDirs)
		}
		if _, err := os.Stat(filepath.Join(unmarkedDir, "SKILL.md")); err != nil {
			t.Fatalf("unmarked stale dir must never be deleted even with Force: %v", err)
		}
		foundUnmarkedWarn := false
		foundSymlinkWarn := false
		for _, w := range res.SkippedPruneDirs {
			if strings.Contains(w, unmarkedDir) && strings.Contains(w, ManagedMarkerFile) {
				foundUnmarkedWarn = true
			}
			if strings.Contains(w, linkedDir) && strings.Contains(w, "symlink") {
				foundSymlinkWarn = true
			}
		}
		if !foundUnmarkedWarn {
			t.Fatalf("expected SkippedPruneDirs warning for unmarked dir, got %v", res.SkippedPruneDirs)
		}
		if symlinkCreated {
			if !foundSymlinkWarn {
				t.Fatalf("expected SkippedPruneDirs warning for symlink, got %v", res.SkippedPruneDirs)
			}
			if _, err := os.Stat(filepath.Join(externalDir, "keep.txt")); err != nil {
				t.Fatalf("symlink target contents must never be deleted: %v", err)
			}
		}
	})

	t.Run("dry-run reports exact prune candidates without modifying disk, exclude, or sync-state", func(t *testing.T) {
		projectDir := t.TempDir()
		if out, err := exec.Command("git", "-C", projectDir, "init").CombinedOutput(); err != nil {
			t.Fatalf("git init failed: %v\n%s", err, string(out))
		}
		brainV1 := loadTestBrain(t, map[string]string{
			"AGENTS.md":            "# Brain\n",
			"skills/keep/SKILL.md": "---\nname: keep\ndescription: Keep.\n---\n\n# Keep\n",
			"skills/old/SKILL.md":  "---\nname: old\ndescription: Old.\n---\n\n# Old\n",
		})
		initRes, err := Sync(brainV1, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}, Exclude: true})
		if err != nil {
			t.Fatalf("initial Sync() error: %v", err)
		}

		statePath, err := config.SyncStatePath()
		if err != nil {
			t.Fatal(err)
		}
		stateBefore, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatal(err)
		}
		excludeBefore, err := os.ReadFile(initRes.ExcludeFile)
		if err != nil {
			t.Fatal(err)
		}

		brainV2 := loadTestBrain(t, map[string]string{
			"AGENTS.md":            "# Brain\n",
			"skills/keep/SKILL.md": "---\nname: keep\ndescription: Keep.\n---\n\n# Keep\n",
		})
		dryRes, err := Sync(brainV2, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}, Exclude: true, DryRun: true})
		if err != nil {
			t.Fatalf("Sync(DryRun) error: %v", err)
		}

		oldDir := filepath.Join(projectDir, ".claude", "skills", "old")
		if !slices.Equal(dryRes.PrunedDirs, []string{oldDir}) {
			t.Fatalf("dry-run PrunedDirs = %v, want [%s]", dryRes.PrunedDirs, oldDir)
		}
		if slices.Contains(dryRes.ExcludeEntries, ".claude/skills/old/") {
			t.Fatalf("dry-run ExcludeEntries should omit pruned skill, got %v", dryRes.ExcludeEntries)
		}
		if _, err := os.Stat(filepath.Join(oldDir, "SKILL.md")); err != nil {
			t.Fatalf("dry-run must not delete %q: %v", oldDir, err)
		}
		stateAfter, err := os.ReadFile(statePath)
		if err != nil {
			t.Fatal(err)
		}
		if string(stateAfter) != string(stateBefore) {
			t.Fatalf("dry-run modified sync-state.json:\nbefore:\n%s\nafter:\n%s", stateBefore, stateAfter)
		}
		excludeAfter, err := os.ReadFile(initRes.ExcludeFile)
		if err != nil {
			t.Fatal(err)
		}
		if string(excludeAfter) != string(excludeBefore) {
			t.Fatalf("dry-run modified .git/info/exclude:\nbefore:\n%s\nafter:\n%s", excludeBefore, excludeAfter)
		}
	})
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
