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

func TestSync_RejectsSymlinkedIntermediateDirectories(t *testing.T) {
	cases := []struct {
		name         string
		symlinkRel   string
		agents       []Agent
		expectAbsent string
	}{
		{
			name:         "cursor dir symlink",
			symlinkRel:   ".cursor",
			agents:       []Agent{AgentCursor},
			expectAbsent: filepath.Join("rules", "relic.mdc"),
		},
		{
			name:         "cursor rules dir symlink",
			symlinkRel:   filepath.Join(".cursor", "rules"),
			agents:       []Agent{AgentCursor},
			expectAbsent: "relic.mdc",
		},
		{
			name:         "claude dir symlink",
			symlinkRel:   ".claude",
			agents:       []Agent{AgentClaude},
			expectAbsent: filepath.Join("skills", "canary-skill"),
		},
		{
			name:         "claude skills dir symlink",
			symlinkRel:   filepath.Join(".claude", "skills"),
			agents:       []Agent{AgentClaude},
			expectAbsent: "canary-skill",
		},
		{
			name:         "agents dir symlink",
			symlinkRel:   ".agents",
			agents:       []Agent{AgentCodex},
			expectAbsent: filepath.Join("skills", "canary-skill"),
		},
		{
			name:         "agents skills dir symlink",
			symlinkRel:   filepath.Join(".agents", "skills"),
			agents:       []Agent{AgentCodex},
			expectAbsent: "canary-skill",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, mode := range []struct {
				label  string
				dryRun bool
				force  bool
			}{
				{label: "normal"},
				{label: "dry-run", dryRun: true},
				{label: "force", force: true},
			} {
				t.Run(mode.label, func(t *testing.T) {
					t.Setenv("RELIC_HOME", t.TempDir())
					brain := loadTestBrain(t, map[string]string{
						"AGENTS.md":                     "# Brain Rules\n",
						"skills/canary-skill/SKILL.md": "---\nname: canary-skill\ndescription: Canary skill.\n---\n\n# Canary\n",
					})

					outsideDir := t.TempDir()
					projectDir := t.TempDir()
					linkPath := filepath.Join(projectDir, tc.symlinkRel)
					if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(outsideDir, linkPath); err != nil {
						t.Skipf("symlink creation unavailable: %v", err)
					}

					_, err := Sync(brain, Options{
						Scope:     ScopeProject,
						TargetDir: projectDir,
						Agents:    tc.agents,
						DryRun:    mode.dryRun,
						Force:     mode.force,
					})
					if err == nil {
						t.Fatalf("expected Sync(%s) to reject symlink at %q", mode.label, linkPath)
					}
					if !strings.Contains(err.Error(), "symlink") || !strings.Contains(err.Error(), filepath.Base(tc.symlinkRel)) {
						t.Fatalf("expected error naming symlink %q, got: %v", tc.symlinkRel, err)
					}
					if _, statErr := os.Stat(filepath.Join(outsideDir, tc.expectAbsent)); !os.IsNotExist(statErr) {
						t.Fatalf("Sync(%s) wrote outside target root at %q", mode.label, filepath.Join(outsideDir, tc.expectAbsent))
					}
				})
			}
		})
	}
}

func TestSync_RejectsSymlinkedGlobalIntermediateDirAndGitExclude(t *testing.T) {
	t.Run("global scope rejects symlinked intermediate skill dir", func(t *testing.T) {
		t.Setenv("RELIC_HOME", t.TempDir())
		brain := loadTestBrain(t, map[string]string{
			"AGENTS.md":                     "# Brain Rules\n",
			"skills/canary-skill/SKILL.md": "---\nname: canary-skill\ndescription: Canary skill.\n---\n\n# Canary\n",
		})
		outsideDir := t.TempDir()
		homeDir := t.TempDir()
		linkPath := filepath.Join(homeDir, ".claude", "skills")
		if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideDir, linkPath); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}

		if _, err := Sync(brain, Options{Scope: ScopeGlobal, HomeDir: homeDir, Agents: []Agent{AgentClaude}}); err == nil {
			t.Fatal("expected global Sync() to reject symlinked ~/.claude/skills")
		}
		if _, err := os.Stat(filepath.Join(outsideDir, "canary-skill")); !os.IsNotExist(err) {
			t.Fatal("global Sync() must not write outside homeDir")
		}
	})

	t.Run("project --exclude rejects symlinked .git/info directory", func(t *testing.T) {
		t.Setenv("RELIC_HOME", t.TempDir())
		brain := loadTestBrain(t, map[string]string{
			"AGENTS.md":                     "# Brain Rules\n",
			"skills/canary-skill/SKILL.md": "---\nname: canary-skill\ndescription: Canary skill.\n---\n\n# Canary\n",
		})
		outsideDir := t.TempDir()
		projectDir := t.TempDir()
		if out, err := exec.Command("git", "-C", projectDir, "init").CombinedOutput(); err != nil {
			t.Fatalf("git init failed: %v\n%s", err, string(out))
		}
		infoDir := filepath.Join(projectDir, ".git", "info")
		if err := os.RemoveAll(infoDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideDir, infoDir); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}

		if _, err := Sync(brain, Options{
			Scope:     ScopeProject,
			TargetDir: projectDir,
			Agents:    []Agent{AgentClaude},
			Exclude:   true,
		}); err == nil {
			t.Fatal("expected Sync(--exclude) to reject symlinked .git/info")
		}
		if _, err := os.Stat(filepath.Join(outsideDir, "exclude")); !os.IsNotExist(err) {
			t.Fatal("Sync(--exclude) must not write outside repo root")
		}
	})

	t.Run("symlinked TargetDir is allowed while child symlink inside it is rejected", func(t *testing.T) {
		t.Setenv("RELIC_HOME", t.TempDir())
		brain := loadTestBrain(t, map[string]string{
			"AGENTS.md":                     "# Brain Rules\n",
			"skills/canary-skill/SKILL.md": "---\nname: canary-skill\ndescription: Canary skill.\n---\n\n# Canary\n",
		})
		realProject := t.TempDir()
		linkProject := filepath.Join(t.TempDir(), "project-link")
		if err := os.Symlink(realProject, linkProject); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		outsideDir := t.TempDir()
		rulesLink := filepath.Join(realProject, ".cursor", "rules")
		if err := os.MkdirAll(filepath.Dir(rulesLink), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideDir, rulesLink); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}

		if _, err := Sync(brain, Options{
			Scope:     ScopeProject,
			TargetDir: linkProject,
			Agents:    []Agent{AgentCursor},
		}); err == nil {
			t.Fatal("expected Sync() through symlinked TargetDir to still reject child symlink .cursor/rules")
		}
		if _, err := os.Stat(filepath.Join(outsideDir, "relic.mdc")); !os.IsNotExist(err) {
			t.Fatal("Sync() wrote outside target root via child symlink")
		}
	})
}

func TestUnsync_RejectsSymlinkedIntermediateDirectories(t *testing.T) {
	t.Run("symlinked .cursor/rules does not delete outside relic.mdc", func(t *testing.T) {
		t.Setenv("RELIC_HOME", t.TempDir())
		brain := loadTestBrain(t, map[string]string{
			"AGENTS.md":                     "# Brain Rules\n",
			"skills/canary-skill/SKILL.md": "---\nname: canary-skill\ndescription: Canary skill.\n---\n\n# Canary\n",
		})
		projectDir := t.TempDir()
		if _, err := Sync(brain, Options{
			Scope:     ScopeProject,
			TargetDir: projectDir,
			Agents:    []Agent{AgentCursor},
		}); err != nil {
			t.Fatalf("initial Sync() error: %v", err)
		}

		// Move .cursor/rules outside the project and replace it with a symlink.
		outsideRules := t.TempDir()
		origMDC := filepath.Join(projectDir, ".cursor", "rules", "relic.mdc")
		mdcBytes, err := os.ReadFile(origMDC)
		if err != nil {
			t.Fatal(err)
		}
		outsideMDC := filepath.Join(outsideRules, "relic.mdc")
		writeTestFile(t, outsideMDC, string(mdcBytes))

		rulesDir := filepath.Join(projectDir, ".cursor", "rules")
		if err := os.RemoveAll(rulesDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideRules, rulesDir); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}

		if _, err := Unsync(Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentCursor}}); err == nil {
			t.Fatal("expected Unsync() to reject symlinked .cursor/rules")
		}
		if _, err := os.Stat(outsideMDC); err != nil {
			t.Fatalf("Unsync() deleted outside file %q: %v", outsideMDC, err)
		}
	})

	t.Run("symlinked .claude/skills and .agents/skills do not delete outside skill dirs", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			agent     Agent
			skillsRel string
		}{
			{name: "claude", agent: AgentClaude, skillsRel: filepath.Join(".claude", "skills")},
			{name: "codex", agent: AgentCodex, skillsRel: filepath.Join(".agents", "skills")},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Setenv("RELIC_HOME", t.TempDir())
				brain := loadTestBrain(t, map[string]string{
					"AGENTS.md":                     "# Brain Rules\n",
					"skills/canary-skill/SKILL.md": "---\nname: canary-skill\ndescription: Canary skill.\n---\n\n# Canary\n",
				})
				projectDir := t.TempDir()
				if _, err := Sync(brain, Options{
					Scope:     ScopeProject,
					TargetDir: projectDir,
					Agents:    []Agent{tc.agent},
				}); err != nil {
					t.Fatalf("initial Sync() error: %v", err)
				}

				outsideSkills := t.TempDir()
				outsideSkillFile := filepath.Join(outsideSkills, "canary-skill", "SKILL.md")
				writeTestFile(t, outsideSkillFile, "# Outside Canary\n")
				writeTestFile(t, filepath.Join(outsideSkills, "canary-skill", ManagedMarkerFile), managedMarkerContent)

				skillsDir := filepath.Join(projectDir, tc.skillsRel)
				if err := os.RemoveAll(skillsDir); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outsideSkills, skillsDir); err != nil {
					t.Skipf("symlink creation unavailable: %v", err)
				}

				if _, err := Unsync(Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{tc.agent}}); err == nil {
					t.Fatalf("expected Unsync() to reject symlinked %q", tc.skillsRel)
				}
				if _, err := os.Stat(outsideSkillFile); err != nil {
					t.Fatalf("Unsync() deleted outside skill file %q: %v", outsideSkillFile, err)
				}
			})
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
