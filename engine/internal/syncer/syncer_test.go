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

func TestSyncAndUnsync_GitExcludeSecurityAndWorktree(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md":             "# Brain Rules\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
	})

	runGit := func(t *testing.T, dir string, args ...string) {
		t.Helper()
		cmdArgs := append([]string{"-C", dir}, args...)
		if out, err := exec.Command("git", cmdArgs...).CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	t.Run("rejects symlinked .git", func(t *testing.T) {
		proj := t.TempDir()
		runGit(t, proj, "init")
		outsideGit := filepath.Join(t.TempDir(), "real.git")
		if err := os.Rename(filepath.Join(proj, ".git"), outsideGit); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideGit, filepath.Join(proj, ".git")); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: proj, Agents: []Agent{AgentClaude}, Exclude: true}); err == nil {
			t.Fatal("expected Sync --exclude to reject symlinked .git")
		}
		if _, err := Unsync(Options{Scope: ScopeProject, TargetDir: proj, Agents: []Agent{AgentClaude}}); err == nil {
			t.Fatal("expected Unsync to reject symlinked .git")
		}
	})

	t.Run("rejects symlinked .git/info", func(t *testing.T) {
		proj := t.TempDir()
		runGit(t, proj, "init")
		outside := t.TempDir()
		infoDir := filepath.Join(proj, ".git", "info")
		if err := os.RemoveAll(infoDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, infoDir); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: proj, Agents: []Agent{AgentClaude}, Exclude: true}); err == nil {
			t.Fatal("expected Sync --exclude to reject symlinked .git/info")
		}
		if _, err := os.Stat(filepath.Join(outside, "exclude")); !os.IsNotExist(err) {
			t.Fatalf("outside exclude must not be created: err=%v", err)
		}
		if _, err := Unsync(Options{Scope: ScopeProject, TargetDir: proj, Agents: []Agent{AgentClaude}}); err == nil {
			t.Fatal("expected Unsync to reject symlinked .git/info")
		}
	})

	t.Run("rejects symlinked .git/info/exclude on sync and unsync", func(t *testing.T) {
		proj := t.TempDir()
		runGit(t, proj, "init")
		outsideTarget := filepath.Join(t.TempDir(), "target.txt")
		origContent := "# relic:start\nCLAUDE.md\n# relic:end\n"
		writeTestFile(t, outsideTarget, origContent)
		excludePath := filepath.Join(proj, ".git", "info", "exclude")
		_ = os.Remove(excludePath)
		if err := os.Symlink(outsideTarget, excludePath); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}

		if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: proj, Agents: []Agent{AgentClaude}, Exclude: true}); err == nil {
			t.Fatal("expected Sync --exclude to reject symlinked .git/info/exclude")
		}
		if _, err := Unsync(Options{Scope: ScopeProject, TargetDir: proj, Agents: []Agent{AgentClaude}}); err == nil {
			t.Fatal("expected Unsync to reject symlinked .git/info/exclude")
		}
		got, err := os.ReadFile(outsideTarget)
		if err != nil || string(got) != origContent {
			t.Fatalf("outside target file was modified: data=%q err=%v", string(got), err)
		}
	})

	t.Run("rejects unverified external gitfile", func(t *testing.T) {
		proj := t.TempDir()
		runGit(t, proj, "init")
		outsideGit := filepath.Join(t.TempDir(), "external-gitdir")
		if err := os.Rename(filepath.Join(proj, ".git"), outsideGit); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(outsideGit, "info", "exclude"))
		writeTestFile(t, filepath.Join(proj, ".git"), "gitdir: "+outsideGit+"\n")

		if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: proj, Agents: []Agent{AgentClaude}, Exclude: true}); err == nil {
			t.Fatal("expected Sync --exclude to reject unverified external gitfile")
		}
		if _, err := os.Stat(filepath.Join(outsideGit, "info", "exclude")); !os.IsNotExist(err) {
			t.Fatalf("external gitdir info/exclude must not be created: err=%v", err)
		}
		if _, err := Unsync(Options{Scope: ScopeProject, TargetDir: proj, Agents: []Agent{AgentClaude}}); err == nil {
			t.Fatal("expected Unsync to reject unverified external gitfile")
		}
	})

	t.Run("allows legitimate git worktree sync --exclude and unsync", func(t *testing.T) {
		mainRepo := t.TempDir()
		runGit(t, mainRepo, "init")
		runGit(t, mainRepo, "config", "user.email", "test@example.com")
		runGit(t, mainRepo, "config", "user.name", "Test User")
		writeTestFile(t, filepath.Join(mainRepo, "README.md"), "# Main\n")
		runGit(t, mainRepo, "add", "README.md")
		runGit(t, mainRepo, "commit", "-m", "initial")

		wtDir := filepath.Join(t.TempDir(), "wt")
		runGit(t, mainRepo, "worktree", "add", wtDir, "-b", "wt-sync")

		res, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: wtDir, Agents: []Agent{AgentClaude}, Exclude: true})
		if err != nil {
			t.Fatalf("Sync --exclude on worktree failed: %v", err)
		}
		if len(res.ExcludeEntries) == 0 {
			t.Fatal("expected exclude entries for worktree sync")
		}
		excludeData, err := os.ReadFile(filepath.Join(mainRepo, ".git", "info", "exclude"))
		if err != nil || !strings.Contains(string(excludeData), "CLAUDE.md") {
			t.Fatalf("expected CLAUDE.md in common info/exclude, got %q err=%v", string(excludeData), err)
		}

		unsyncRes, err := Unsync(Options{Scope: ScopeProject, TargetDir: wtDir, Agents: []Agent{AgentClaude}})
		if err != nil {
			t.Fatalf("Unsync on worktree failed: %v", err)
		}
		if !unsyncRes.ExcludeCleaned {
			t.Fatal("expected ExcludeCleaned=true on worktree unsync")
		}
	})
}

func TestSync_PrunesStaleSkillsOnDeletionProfileAndBrainSwitch(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainV1 := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Brain v1\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\nprofiles: [coding]\n---\n\n# Alpha\n",
		"skills/beta/SKILL.md":  "---\nname: beta\ndescription: Beta.\nprofiles: [review]\n---\n\n# Beta\n",
		"skills/gamma/SKILL.md": "---\nname: gamma\ndescription: Gamma.\nprofiles: [coding, review]\n---\n\n# Gamma\n",
	})

	projectDir := t.TempDir()
	if out, err := exec.Command("git", "-C", projectDir, "init").CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, string(out))
	}

	// Initial sync with all skills and --exclude.
	if _, err := Sync(brainV1, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude, AgentCursor},
		Exclude:   true,
	}); err != nil {
		t.Fatalf("initial Sync() error: %v", err)
	}

	excludePath := filepath.Join(projectDir, ".git", "info", "exclude")
	stateKey := "project:" + filepath.Clean(projectDir)

	// 1. Switch profile to "review" -> alpha is pruned from disk, sync-state.json, and .git/info/exclude.
	profileRes, err := Sync(brainV1, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude, AgentCursor},
		Profile:   "review",
		Exclude:   true,
	})
	if err != nil {
		t.Fatalf("profile switch Sync() error: %v", err)
	}
	wantPruned := []string{
		filepath.Join(projectDir, ".claude", "skills", "alpha"),
		filepath.Join(projectDir, ".cursor", "skills", "alpha"),
	}
	if !slices.Equal(profileRes.PrunedSkillDirs, wantPruned) {
		t.Fatalf("PrunedSkillDirs = %v, want %v", profileRes.PrunedSkillDirs, wantPruned)
	}
	for _, p := range wantPruned {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("expected pruned skill dir %q to be deleted", p)
		}
	}
	st, err := config.LoadSyncState()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range wantPruned {
		if slices.Contains(st.Targets[stateKey].SkillDirs, p) {
			t.Fatalf("pruned skill %q must not remain in sync-state.json: %v", p, st.Targets[stateKey].SkillDirs)
		}
	}
	excludeData, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(excludeData), "alpha/") {
		t.Fatalf("pruned skill alpha/ must not remain in .git/info/exclude:\n%s", string(excludeData))
	}
	if !strings.Contains(string(excludeData), ".claude/skills/beta/") || !strings.Contains(string(excludeData), ".claude/skills/gamma/") {
		t.Fatalf("active skills must remain in .git/info/exclude:\n%s", string(excludeData))
	}

	// 2. Remove skill "beta" from brain and re-sync without --exclude (prev.Excluded still updates exclude).
	brainV2 := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Brain v1\n",
		"skills/gamma/SKILL.md": "---\nname: gamma\ndescription: Gamma.\nprofiles: [review]\n---\n\n# Gamma\n",
	})
	deleteRes, err := Sync(brainV2, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude, AgentCursor},
		Profile:   "review",
	})
	if err != nil {
		t.Fatalf("skill deletion Sync() error: %v", err)
	}
	wantDeleted := []string{
		filepath.Join(projectDir, ".claude", "skills", "beta"),
		filepath.Join(projectDir, ".cursor", "skills", "beta"),
	}
	if !slices.Equal(deleteRes.PrunedSkillDirs, wantDeleted) {
		t.Fatalf("PrunedSkillDirs after deletion = %v, want %v", deleteRes.PrunedSkillDirs, wantDeleted)
	}
	for _, p := range wantDeleted {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("expected deleted skill %q to be removed", p)
		}
	}
	excludeData, err = os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(excludeData), "beta/") {
		t.Fatalf("deleted skill beta/ must be removed from .git/info/exclude:\n%s", string(excludeData))
	}

	// 3. Switch to a completely different brain with skill "delta" -> gamma is pruned, delta is synced.
	brainOther := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Other Brain\n",
		"skills/delta/SKILL.md": "---\nname: delta\ndescription: Delta.\n---\n\n# Delta\n",
	})
	switchRes, err := Sync(brainOther, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude, AgentCursor},
		Exclude:   true,
	})
	if err != nil {
		t.Fatalf("brain switch Sync() error: %v", err)
	}
	wantSwitched := []string{
		filepath.Join(projectDir, ".claude", "skills", "gamma"),
		filepath.Join(projectDir, ".cursor", "skills", "gamma"),
	}
	if !slices.Equal(switchRes.PrunedSkillDirs, wantSwitched) {
		t.Fatalf("PrunedSkillDirs after brain switch = %v, want %v", switchRes.PrunedSkillDirs, wantSwitched)
	}
	for _, p := range wantSwitched {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("expected old brain skill %q to be pruned", p)
		}
	}
	if _, err := os.Stat(filepath.Join(projectDir, ".claude", "skills", "delta", "SKILL.md")); err != nil {
		t.Fatalf("expected new brain skill delta to exist: %v", err)
	}
	st, err = config.LoadSyncState()
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(st.Targets[stateKey].SkillDirs, filepath.Join(projectDir, ".claude", "skills", "gamma")) {
		t.Fatalf("gamma must not remain in sync-state.json: %v", st.Targets[stateKey].SkillDirs)
	}
	excludeData, err = os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(excludeData), "gamma/") || !strings.Contains(string(excludeData), ".claude/skills/delta/") {
		t.Fatalf("unexpected .git/info/exclude after brain switch:\n%s", string(excludeData))
	}
}

func TestSync_PreservesUnmarkedStaleSkillsAndUntargetedAgentRoots(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainV1 := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
		"skills/beta/SKILL.md":  "---\nname: beta\ndescription: Beta.\n---\n\n# Beta\n",
	})
	projectDir := t.TempDir()
	if _, err := Sync(brainV1, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude, AgentCursor},
	}); err != nil {
		t.Fatal(err)
	}

	// Remove .relic-managed from claude's beta skill so it becomes user-owned.
	claudeBeta := filepath.Join(projectDir, ".claude", "skills", "beta")
	if err := os.Remove(filepath.Join(claudeBeta, ManagedMarkerFile)); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(claudeBeta, "SKILL.md"), "# User Taken Over Beta\n")

	// Re-sync ONLY AgentClaude with brainV2 (beta removed) and Force: true.
	brainV2 := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
	})
	res, err := Sync(brainV2, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude},
		Force:     true,
	})
	if err != nil {
		t.Fatalf("Sync() error: %v", err)
	}
	if len(res.PrunedSkillDirs) != 0 {
		t.Fatalf("expected no pruned dirs (claude beta unmarked, cursor untargeted), got: %v", res.PrunedSkillDirs)
	}
	if len(res.SkippedSkills) != 1 || !strings.Contains(res.SkippedSkills[0], claudeBeta) {
		t.Fatalf("expected unmarked stale claude beta in SkippedSkills, got: %v", res.SkippedSkills)
	}

	// Unmarked stale claude beta must remain untouched on disk, even with Force: true.
	got, err := os.ReadFile(filepath.Join(claudeBeta, "SKILL.md"))
	if err != nil || string(got) != "# User Taken Over Beta\n" {
		t.Fatalf("unmarked stale skill was modified or deleted: %q err=%v", string(got), err)
	}
	// Untargeted cursor beta must remain untouched on disk and in sync-state.json.
	cursorBeta := filepath.Join(projectDir, ".cursor", "skills", "beta")
	if _, err := os.Stat(filepath.Join(cursorBeta, "SKILL.md")); err != nil {
		t.Fatalf("untargeted agent skill must remain on disk: %v", err)
	}

	st, err := config.LoadSyncState()
	if err != nil {
		t.Fatal(err)
	}
	stateKey := "project:" + filepath.Clean(projectDir)
	if slices.Contains(st.Targets[stateKey].SkillDirs, claudeBeta) {
		t.Fatalf("unmarked stale skill %q must be removed from sync-state.json", claudeBeta)
	}
	if !slices.Contains(st.Targets[stateKey].SkillDirs, cursorBeta) {
		t.Fatalf("untargeted agent skill %q must remain in sync-state.json: %v", cursorBeta, st.Targets[stateKey].SkillDirs)
	}
}

func TestSync_DryRunReportsPrunedSkillsAndSkippedFilesWithoutMutating(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainV1 := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Brain v1\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
		"skills/beta/SKILL.md":  "---\nname: beta\ndescription: Beta.\n---\n\n# Beta\n",
	})
	projectDir := t.TempDir()
	if out, err := exec.Command("git", "-C", projectDir, "init").CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, string(out))
	}
	if _, err := Sync(brainV1, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentCursor},
		Exclude:   true,
	}); err != nil {
		t.Fatal(err)
	}

	// Replace relic.mdc with a modified unmarked file.
	mdcPath := filepath.Join(projectDir, ".cursor", "rules", "relic.mdc")
	customUnmarked := "---\ndescription: Custom\nalwaysApply: true\n---\n\n# Local custom cursor rule\n"
	writeTestFile(t, mdcPath, customUnmarked)

	stateBefore, err := config.LoadSyncState()
	if err != nil {
		t.Fatal(err)
	}
	excludePath := filepath.Join(projectDir, ".git", "info", "exclude")
	excludeBefore, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatal(err)
	}

	brainV2 := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Brain v2\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
	})
	dryRes, err := Sync(brainV2, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentCursor},
		Exclude:   true,
		DryRun:    true,
	})
	if err != nil {
		t.Fatalf("Sync(DryRun) error: %v", err)
	}
	wantPruned := filepath.Join(projectDir, ".cursor", "skills", "beta")
	if !slices.Equal(dryRes.PrunedSkillDirs, []string{wantPruned}) {
		t.Fatalf("dry-run PrunedSkillDirs = %v, want [%s]", dryRes.PrunedSkillDirs, wantPruned)
	}
	if len(dryRes.SkippedFiles) != 1 || !strings.Contains(dryRes.SkippedFiles[0], mdcPath) || !strings.Contains(dryRes.SkippedFiles[0], "--force") {
		t.Fatalf("dry-run SkippedFiles = %v, want warning for %s", dryRes.SkippedFiles, mdcPath)
	}
	if slices.Contains(dryRes.ExcludeEntries, ".cursor/skills/beta/") {
		t.Fatalf("dry-run ExcludeEntries should omit pruned skill: %v", dryRes.ExcludeEntries)
	}

	// Verify disk, sync-state.json, and .git/info/exclude are completely untouched.
	if _, err := os.Stat(filepath.Join(wantPruned, "SKILL.md")); err != nil {
		t.Fatalf("dry-run must not delete stale skill dir: %v", err)
	}
	gotMDC, err := os.ReadFile(mdcPath)
	if err != nil || string(gotMDC) != customUnmarked {
		t.Fatalf("dry-run must not modify relic.mdc: %q err=%v", string(gotMDC), err)
	}
	excludeAfter, err := os.ReadFile(excludePath)
	if err != nil || string(excludeAfter) != string(excludeBefore) {
		t.Fatalf("dry-run must not modify .git/info/exclude")
	}
	stateAfter, err := config.LoadSyncState()
	if err != nil {
		t.Fatal(err)
	}
	stateKey := "project:" + filepath.Clean(projectDir)
	if !slices.Equal(stateBefore.Targets[stateKey].SkillDirs, stateAfter.Targets[stateKey].SkillDirs) {
		t.Fatalf("dry-run must not modify sync-state.json")
	}
}

func TestSyncAndUnsync_CursorRuleMarkerBlocksPreserveCustomContent(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainV1 := loadTestBrain(t, map[string]string{
		"AGENTS.md":             "# Brain v1\n\nRule 1.\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
	})
	projectDir := t.TempDir()
	if _, err := Sync(brainV1, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentCursor},
	}); err != nil {
		t.Fatalf("initial Sync() error: %v", err)
	}

	mdcPath := filepath.Join(projectDir, ".cursor", "rules", "relic.mdc")
	initial, err := os.ReadFile(mdcPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(initial), cursorRuleHeader+"\n\n"+relicStartMarker+"\n") || !strings.Contains(string(initial), relicEndMarker) {
		t.Fatalf("unexpected initial relic.mdc format:\n%s", string(initial))
	}

	// Add custom frontmatter note and custom rules above and below the Relic markers.
	customMDC := strings.Replace(string(initial),
		"description: Relic engineering standards and personal coding style",
		"description: Custom project cursor rules",
		1,
	)
	customMDC = strings.Replace(customMDC,
		relicStartMarker,
		"# Custom Header Rule\n\n"+relicStartMarker,
		1,
	)
	customMDC += "\n# Custom Footer Rule\n\nAlways use table-driven tests.\n"
	writeTestFile(t, mdcPath, customMDC)

	// Re-sync with updated brain and project memory -> only marked block updates.
	writeTestFile(t, filepath.Join(projectDir, ".relic", "memory.md"), "# Project Memory\n\nFinish cursor marker work.\n")
	brainV2 := loadTestBrain(t, map[string]string{
		"AGENTS.md":             "# Brain v2\n\nRule 2.\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
	})
	res, err := Sync(brainV2, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentCursor},
	})
	if err != nil {
		t.Fatalf("second Sync() error: %v", err)
	}
	if len(res.SkippedFiles) != 0 {
		t.Fatalf("expected marked relic.mdc to update cleanly, got SkippedFiles=%v", res.SkippedFiles)
	}

	afterSync, err := os.ReadFile(mdcPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(afterSync)
	for _, want := range []string{
		"description: Custom project cursor rules",
		"# Custom Header Rule",
		"# Brain v2",
		"Finish cursor marker work.",
		"# Custom Footer Rule",
		"Always use table-driven tests.",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected relic.mdc to contain %q, got:\n%s", want, text)
		}
	}
	if strings.Contains(text, "# Brain v1") {
		t.Fatalf("expected old brain content to be replaced:\n%s", text)
	}

	// Unsync removes only the marked block and preserves custom frontmatter and custom rules.
	unsyncRes, err := Unsync(Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentCursor},
	})
	if err != nil {
		t.Fatalf("Unsync() error: %v", err)
	}
	if !slices.Equal(unsyncRes.CleanedFiles, []string{mdcPath}) || len(unsyncRes.RemovedFiles) != 0 {
		t.Fatalf("expected relic.mdc in CleanedFiles, got: %+v", unsyncRes)
	}
	afterUnsync, err := os.ReadFile(mdcPath)
	if err != nil {
		t.Fatalf("expected customized relic.mdc to remain after Unsync: %v", err)
	}
	unsyncText := string(afterUnsync)
	if strings.Contains(unsyncText, relicStartMarker) || strings.Contains(unsyncText, "# Brain v2") {
		t.Fatalf("expected Relic marked block to be removed on Unsync:\n%s", unsyncText)
	}
	if !strings.Contains(unsyncText, "description: Custom project cursor rules") || !strings.Contains(unsyncText, "# Custom Footer Rule") {
		t.Fatalf("expected custom content to remain after Unsync:\n%s", unsyncText)
	}
}

func TestSync_LegacyUnmarkedCursorRuleMigrationAndHashProtection(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md":             "# Brain v2\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
	})

	t.Run("unmodified legacy unmarked relic.mdc migrates automatically", func(t *testing.T) {
		projectDir := t.TempDir()
		mdcPath := filepath.Join(projectDir, ".cursor", "rules", "relic.mdc")
		legacyContent := cursorRuleHeader + "\n\n# Legacy Brain v1\n"
		writeTestFile(t, mdcPath, legacyContent)

		stateKey := "project:" + filepath.Clean(projectDir)
		st := &config.SyncState{
			Targets: map[string]config.SyncRecord{
				stateKey: {
					InstructionFiles: []string{mdcPath},
					FileHashes:       map[string]string{filepath.Clean(mdcPath): sha256Hex([]byte(legacyContent))},
				},
			},
		}
		if err := config.SaveSyncState(st); err != nil {
			t.Fatal(err)
		}

		res, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentCursor}})
		if err != nil {
			t.Fatalf("Sync() error: %v", err)
		}
		if len(res.SkippedFiles) != 0 || !slices.Equal(res.InstructionFiles, []string{mdcPath}) {
			t.Fatalf("expected automatic migration, got res=%+v", res)
		}
		got, err := os.ReadFile(mdcPath)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(got), relicStartMarker) || !strings.Contains(string(got), "# Brain v2") {
			t.Fatalf("expected migrated marker-block relic.mdc, got:\n%s", string(got))
		}
	})

	t.Run("modified legacy unmarked relic.mdc is skipped and preserves hash record unless Force", func(t *testing.T) {
		projectDir := t.TempDir()
		mdcPath := filepath.Join(projectDir, ".cursor", "rules", "relic.mdc")
		origLegacy := cursorRuleHeader + "\n\n# Legacy Brain v1\n"
		origHash := sha256Hex([]byte(origLegacy))
		editedLegacy := origLegacy + "\n# User local edits\n"
		writeTestFile(t, mdcPath, editedLegacy)

		stateKey := "project:" + filepath.Clean(projectDir)
		st := &config.SyncState{
			Targets: map[string]config.SyncRecord{
				stateKey: {
					InstructionFiles: []string{mdcPath},
					FileHashes:       map[string]string{filepath.Clean(mdcPath): origHash},
				},
			},
		}
		if err := config.SaveSyncState(st); err != nil {
			t.Fatal(err)
		}

		res, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentCursor}})
		if err != nil {
			t.Fatalf("Sync() error: %v", err)
		}
		if len(res.SkippedFiles) != 1 || !strings.Contains(res.SkippedFiles[0], "--force") {
			t.Fatalf("expected skipped file warning with --force, got: %v", res.SkippedFiles)
		}
		if len(res.InstructionFiles) != 0 {
			t.Fatalf("skipped file must not be listed in InstructionFiles: %v", res.InstructionFiles)
		}
		got, err := os.ReadFile(mdcPath)
		if err != nil || string(got) != editedLegacy {
			t.Fatalf("edited legacy relic.mdc must be preserved: %q err=%v", string(got), err)
		}
		stAfter, err := config.LoadSyncState()
		if err != nil {
			t.Fatal(err)
		}
		if gotHash := stAfter.Targets[stateKey].FileHashes[filepath.Clean(mdcPath)]; gotHash != origHash {
			t.Fatalf("existing hash record must be preserved: got %q want %q", gotHash, origHash)
		}

		// With Force: true, migrates to marker-block format.
		forceRes, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentCursor}, Force: true})
		if err != nil {
			t.Fatalf("Sync(Force) error: %v", err)
		}
		if len(forceRes.SkippedFiles) != 0 || !slices.Equal(forceRes.InstructionFiles, []string{mdcPath}) {
			t.Fatalf("expected Force sync to migrate relic.mdc, got: %+v", forceRes)
		}
		forcedData, err := os.ReadFile(mdcPath)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(forcedData), relicStartMarker) || !strings.Contains(string(forcedData), "# Brain v2") {
			t.Fatalf("expected marker-block relic.mdc after --force, got:\n%s", string(forcedData))
		}
	})
}

func TestSync_RefusesSymlinkOnStaleSkillPruning(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainV1 := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Brain\n",
		"skills/beta/SKILL.md": "---\nname: beta\ndescription: Beta.\n---\n\n# Beta\n",
	})
	projectDir := t.TempDir()
	if _, err := Sync(brainV1, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}}); err != nil {
		t.Fatal(err)
	}

	// Replace stale skill dir with a symlink pointing outside the repo to a dir that even has .relic-managed.
	outsideTarget := t.TempDir()
	writeTestFile(t, filepath.Join(outsideTarget, ManagedMarkerFile), managedMarkerContent)
	writeTestFile(t, filepath.Join(outsideTarget, "keep.txt"), "precious")

	claudeBeta := filepath.Join(projectDir, ".claude", "skills", "beta")
	if err := os.RemoveAll(claudeBeta); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideTarget, claudeBeta); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}

	brainV2 := loadTestBrain(t, map[string]string{
		"AGENTS.md":             "# Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
	})
	res, err := Sync(brainV2, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentClaude}})
	if err != nil {
		t.Fatalf("Sync() error: %v", err)
	}
	if len(res.PrunedSkillDirs) != 0 {
		t.Fatalf("symlinked stale skill must not be pruned: %v", res.PrunedSkillDirs)
	}
	if len(res.SkippedSkills) != 1 || !strings.Contains(res.SkippedSkills[0], "symlink") {
		t.Fatalf("expected symlink warning in SkippedSkills, got: %v", res.SkippedSkills)
	}
	if _, err := os.Stat(filepath.Join(outsideTarget, "keep.txt")); err != nil {
		t.Fatalf("outside symlink target must not be deleted: %v", err)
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
