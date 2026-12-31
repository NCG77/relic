package syncer

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

func TestCopyFileIfAllowed_EdgeCases(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()

	allowedCases := []struct {
		name    string
		file    string
		content []byte
	}{
		{name: "empty file", file: "empty.txt", content: nil},
		{name: "under 512 bytes", file: "small.md", content: []byte("# Small\nHello world.\n")},
		{name: "exact 512 bytes", file: "exact512.md", content: bytes.Repeat([]byte("a"), 512)},
		{name: "over 512 bytes", file: "large.md", content: bytes.Repeat([]byte("0123456789abcdef"), 100)},
		{name: "allowed filename LICENSE", file: "LICENSE", content: []byte("MIT License\n")},
	}

	for _, tc := range allowedCases {
		t.Run(tc.name, func(t *testing.T) {
			src := filepath.Join(srcDir, tc.file)
			dst := filepath.Join(dstDir, tc.file)
			if err := os.WriteFile(src, tc.content, 0o644); err != nil {
				t.Fatal(err)
			}
			blocked, err := copyFileIfAllowed(src, dst, 0o644)
			if err != nil {
				t.Fatalf("copyFileIfAllowed() error: %v", err)
			}
			if blocked {
				t.Fatalf("expected %q to be allowed, got blocked=true", tc.file)
			}
			got, err := os.ReadFile(dst)
			if err != nil {
				t.Fatalf("read copied file %q: %v", dst, err)
			}
			if !bytes.Equal(got, tc.content) {
				t.Fatalf("copied bytes mismatch for %q: got %d bytes, want %d bytes", tc.file, len(got), len(tc.content))
			}
		})
	}

	blockedCases := []struct {
		name    string
		file    string
		mode    os.FileMode
		content []byte
	}{
		{name: "BOM-prefixed shebang", file: "bom-shebang.txt", mode: 0o644, content: []byte("\xef\xbb\xbf#!/bin/sh\necho hi\n")},
		{name: "shebang header", file: "shebang.md", mode: 0o644, content: []byte("#!/usr/bin/env bash\necho hi\n")},
		{name: "ELF header", file: "elf.txt", mode: 0o644, content: []byte("\x7fELF\x02\x01\x01\x00")},
		{name: "PE header", file: "pe.txt", mode: 0o644, content: []byte("MZ\x90\x00\x03\x00")},
		{name: "Mach-O header", file: "macho.txt", mode: 0o644, content: []byte("\xcf\xfa\xed\xfe\x07\x00\x00\x01")},
		{name: "ZIP header", file: "zip.txt", mode: 0o644, content: []byte("PK\x03\x04zip-bytes")},
		{name: "executable bit on md", file: "exec.md", mode: 0o755, content: []byte("# Safe looking markdown\n")},
		{name: "disallowed extension", file: "helper.py", mode: 0o644, content: []byte("print('hi')\n")},
	}

	for _, tc := range blockedCases {
		t.Run(tc.name, func(t *testing.T) {
			src := filepath.Join(srcDir, tc.file)
			dst := filepath.Join(dstDir, "blocked", tc.file)
			if err := os.WriteFile(src, tc.content, 0o644); err != nil {
				t.Fatal(err)
			}
			blocked, err := copyFileIfAllowed(src, dst, tc.mode)
			if err != nil {
				t.Fatalf("copyFileIfAllowed() error: %v", err)
			}
			if !blocked {
				t.Fatalf("expected %q to be blocked, got blocked=false", tc.file)
			}
			if _, err := os.Stat(dst); !os.IsNotExist(err) {
				t.Fatalf("blocked file %q must not create destination %q", tc.file, dst)
			}
		})
	}

	t.Run("missing allowlisted file returns error", func(t *testing.T) {
		missing := filepath.Join(srcDir, "missing.txt")
		dst := filepath.Join(dstDir, "missing.txt")
		if _, err := copyFileIfAllowed(missing, dst, 0o644); err == nil {
			t.Fatal("expected error for missing allowlisted file")
		}
		if _, err := os.Stat(dst); !os.IsNotExist(err) {
			t.Fatal("destination must not be created on read failure")
		}
	})
}

func TestSync_MultiRootManifestReuseAndEdgeCases(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	largeContent := strings.Repeat("0123456789abcdef\n", 64)
	exact512Content := strings.Repeat("x", 512)
	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md":                             "# Brain\n",
		"skills/audit/SKILL.md":                 "---\nname: audit\ndescription: Audit skill.\n---\n\n# Audit\n",
		"skills/audit/notes/empty.txt":          "",
		"skills/audit/notes/small.md":           "# Small note\n",
		"skills/audit/notes/exact512.md":        exact512Content,
		"skills/audit/notes/large.md":           largeContent,
		"skills/audit/notes/bom-shebang.txt":    "\xef\xbb\xbf#!/bin/sh\necho bom\n",
		"skills/audit/notes/elf.txt":            "\x7fELF\x02\x01\x01\x00",
		"skills/audit/helper.py":                "print('blocked')\n",
		"skills/audit/scripts/run.sh":           "#!/bin/sh\necho hi\n",
	})
	emptySubDir := filepath.Join(filepath.Dir(brain.Skills[0].FilePath), "empty-subdir")
	if err := os.MkdirAll(emptySubDir, 0o755); err != nil {
		t.Fatal(err)
	}

	projectDir := t.TempDir()
	dryRes, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir, DryRun: true})
	if err != nil {
		t.Fatalf("Sync(DryRun) error: %v", err)
	}
	res, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir})
	if err != nil {
		t.Fatalf("Sync() error: %v", err)
	}
	if !slices.Equal(dryRes.SkippedScripts, res.SkippedScripts) {
		t.Fatalf("multi-root dry-run SkippedScripts %v != real sync SkippedScripts %v", dryRes.SkippedScripts, res.SkippedScripts)
	}

	expectedSkipped := []string{
		"audit/helper.py",
		"audit/notes/bom-shebang.txt",
		"audit/notes/elf.txt",
		"audit/scripts/",
	}
	if !slices.Equal(res.SkippedScripts, expectedSkipped) {
		t.Fatalf("SkippedScripts = %v, want %v", res.SkippedScripts, expectedSkipped)
	}
	if len(res.SkillDirs) != 3 {
		t.Fatalf("expected 3 project skill roots, got %d (%v)", len(res.SkillDirs), res.SkillDirs)
	}

	roots := []string{
		filepath.Join(projectDir, ".claude", "skills", "audit"),
		filepath.Join(projectDir, ".cursor", "skills", "audit"),
		filepath.Join(projectDir, ".agents", "skills", "audit"),
	}
	expectedFiles := map[string]string{
		"notes/empty.txt":   "",
		"notes/small.md":    "# Small note\n",
		"notes/exact512.md": exact512Content,
		"notes/large.md":    largeContent,
	}
	for _, root := range roots {
		if !hasManagedMarker(root) {
			t.Errorf("expected .relic-managed in %q", root)
		}
		if info, err := os.Stat(filepath.Join(root, "empty-subdir")); err != nil || !info.IsDir() {
			t.Errorf("expected empty-subdir to be preserved in %q (err=%v)", root, err)
		}
		for rel, want := range expectedFiles {
			got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			if err != nil {
				t.Errorf("read %q in %q: %v", rel, root, err)
				continue
			}
			if string(got) != want {
				t.Errorf("content mismatch for %q in %q: got %d bytes, want %d bytes", rel, root, len(got), len(want))
			}
		}
		for _, blocked := range []string{"helper.py", "notes/bom-shebang.txt", "notes/elf.txt", "scripts/run.sh"} {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(blocked))); !os.IsNotExist(err) {
				t.Errorf("blocked file %q must not exist in %q", blocked, root)
			}
		}
	}

	t.Run("lazy scan populates manifest when first root is unmanaged and skipped", func(t *testing.T) {
		partialProj := t.TempDir()
		unmanagedClaude := filepath.Join(partialProj, ".claude", "skills", "audit", "SKILL.md")
		writeTestFile(t, unmanagedClaude, "# User Owned\n")

		partialDry, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: partialProj, DryRun: true})
		if err != nil {
			t.Fatalf("partial dry-run Sync() error: %v", err)
		}
		partialRes, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: partialProj})
		if err != nil {
			t.Fatalf("partial Sync() error: %v", err)
		}
		if len(partialRes.SkippedSkills) != 1 || len(partialRes.SkillDirs) != 2 {
			t.Fatalf("expected 1 skipped skill and 2 synced roots, got skipped=%v synced=%v", partialRes.SkippedSkills, partialRes.SkillDirs)
		}
		if !slices.Equal(partialDry.SkippedScripts, expectedSkipped) || !slices.Equal(partialRes.SkippedScripts, expectedSkipped) {
			t.Fatalf("partial SkippedScripts mismatch: dry=%v real=%v want=%v", partialDry.SkippedScripts, partialRes.SkippedScripts, expectedSkipped)
		}
		gotUser, err := os.ReadFile(unmanagedClaude)
		if err != nil || string(gotUser) != "# User Owned\n" {
			t.Fatalf("unmanaged skill in first root was overwritten: %q err=%v", string(gotUser), err)
		}
		for _, syncedRoot := range []string{
			filepath.Join(partialProj, ".cursor", "skills", "audit", "notes", "large.md"),
			filepath.Join(partialProj, ".agents", "skills", "audit", "notes", "large.md"),
		} {
			got, err := os.ReadFile(syncedRoot)
			if err != nil || string(got) != largeContent {
				t.Errorf("expected synced file %q to match largeContent (err=%v)", syncedRoot, err)
			}
		}
	})

	t.Run("skill skipped in every root is never scanned", func(t *testing.T) {
		symlinkBrain := loadTestBrain(t, map[string]string{
			"AGENTS.md":             "# Brain\n",
			"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
		})
		srcSkillDir := filepath.Dir(symlinkBrain.Skills[0].FilePath)
		secret := filepath.Join(t.TempDir(), "secret.txt")
		writeTestFile(t, secret, "SECRET")
		if err := os.Symlink(secret, filepath.Join(srcSkillDir, "leak.txt")); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}

		skipProj := t.TempDir()
		for _, root := range []string{".claude", ".cursor", ".agents"} {
			writeTestFile(t, filepath.Join(skipProj, root, "skills", "alpha", "SKILL.md"), "# Unmanaged\n")
		}
		if _, err := Sync(symlinkBrain, Options{Scope: ScopeProject, TargetDir: skipProj, DryRun: true}); err != nil {
			t.Fatalf("dry-run Sync() should not scan skill skipped in every root: %v", err)
		}
		if _, err := Sync(symlinkBrain, Options{Scope: ScopeProject, TargetDir: skipProj}); err != nil {
			t.Fatalf("Sync() should not scan skill skipped in every root: %v", err)
		}
	})
}

func TestSync_AtomicStagePreservesExistingOnUnreadableFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("chmod 0000 permission test requires non-root Unix")
	}
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md":             "# Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha v1\n",
	})
	projectDir := t.TempDir()
	if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir}); err != nil {
		t.Fatal(err)
	}

	unreadablePath := filepath.Join(filepath.Dir(brain.Skills[0].FilePath), "unreadable.md")
	writeTestFile(t, unreadablePath, "# Secret\n")
	if err := os.Chmod(unreadablePath, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(unreadablePath, 0o644) })

	if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projectDir}); err == nil {
		t.Fatal("expected Sync() to fail on unreadable allowlisted file")
	}
	for _, root := range []string{".claude", ".cursor", ".agents"} {
		dstSkill := filepath.Join(projectDir, root, "skills", "alpha", "SKILL.md")
		data, err := os.ReadFile(dstSkill)
		if err != nil || !strings.Contains(string(data), "# Alpha v1") {
			t.Fatalf("existing skill in %s was corrupted on unreadable-file failure: data=%q err=%v", root, string(data), err)
		}
	}
}

func BenchmarkSync_MultiSkillMultiRoot(b *testing.B) {
	b.Setenv("RELIC_HOME", b.TempDir())
	brainDir := b.TempDir()
	if err := os.WriteFile(filepath.Join(brainDir, "AGENTS.md"), []byte("# Benchmark Brain\n"), 0o644); err != nil {
		b.Fatal(err)
	}
	body := strings.Repeat("Reference documentation line.\n", 25)
	for i := range 50 {
		skillName := fmt.Sprintf("skill-%02d", i)
		refDir := filepath.Join(brainDir, "skills", skillName, "references")
		if err := os.MkdirAll(refDir, 0o755); err != nil {
			b.Fatal(err)
		}
		skillMD := fmt.Sprintf("---\nname: %s\ndescription: Skill %d.\n---\n\n# %s\n\n%s", skillName, i, skillName, body)
		if err := os.WriteFile(filepath.Join(brainDir, "skills", skillName, "SKILL.md"), []byte(skillMD), 0o644); err != nil {
			b.Fatal(err)
		}
		for j := range 4 {
			if err := os.WriteFile(filepath.Join(refDir, fmt.Sprintf("doc-%d.md", j)), []byte(body), 0o644); err != nil {
				b.Fatal(err)
			}
		}
	}
	brain, valErrs, err := skill.ValidateBrainDir(brainDir)
	if err != nil || len(valErrs) > 0 {
		b.Fatalf("ValidateBrainDir failed: err=%v valErrs=%v", err, valErrs)
	}

	b.Run("dry-run", func(b *testing.B) {
		projDir := b.TempDir()
		b.ResetTimer()
		for b.Loop() {
			if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projDir, DryRun: true}); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("cold-sync", func(b *testing.B) {
		for b.Loop() {
			b.StopTimer()
			projDir := b.TempDir()
			b.StartTimer()
			if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: projDir}); err != nil {
				b.Fatal(err)
			}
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
