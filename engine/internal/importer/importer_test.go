package importer

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/skill"
	"github.com/NCG77/relic/engine/internal/syncer"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestParseAgents(t *testing.T) {
	agents, copilot, err := ParseAgents("")
	if err != nil {
		t.Fatalf("ParseAgents empty: %v", err)
	}
	if len(agents) != len(syncer.DefaultAgents) || !copilot {
		t.Fatalf("expected all default agents + copilot, got agents=%v copilot=%v", agents, copilot)
	}

	agents, copilot, err = ParseAgents("copilot")
	if err != nil {
		t.Fatalf("ParseAgents copilot: %v", err)
	}
	if len(agents) != 0 || !copilot {
		t.Fatalf("expected only copilot, got agents=%v copilot=%v", agents, copilot)
	}

	agents, copilot, err = ParseAgents("claude,gemini,copilot")
	if err != nil {
		t.Fatalf("ParseAgents claude,gemini,copilot: %v", err)
	}
	if len(agents) != 2 || !copilot {
		t.Fatalf("expected 2 agents + copilot, got agents=%v copilot=%v", agents, copilot)
	}

	if _, _, err := ParseAgents("claude,unknown"); err == nil {
		t.Fatalf("expected error for unknown agent")
	}
}

func TestImport_ProjectScopeAllSourcesAndValidation(t *testing.T) {
	projectDir := t.TempDir()
	targetBrain := filepath.Join(t.TempDir(), "imported-brain")

	claudeContent := "# Claude Project Rules\n\nAlways write table-driven tests.\n"
	agentsContent := "# Agents Rules\n\nKeep diffs minimal.\n"
	cursorRulesContent := "Prefer functional helpers.\n"
	cursorMDCContent := "---\ndescription: Custom Cursor rule\nalwaysApply: true\n---\n\n# Cursor Custom\n\nUse strict TypeScript.\n"
	copilotContent := "# Copilot Guidelines\n\nDocument exported symbols.\n"

	writeTestFile(t, filepath.Join(projectDir, "CLAUDE.md"), claudeContent)
	writeTestFile(t, filepath.Join(projectDir, "AGENTS.md"), agentsContent)
	writeTestFile(t, filepath.Join(projectDir, ".cursorrules"), cursorRulesContent)
	writeTestFile(t, filepath.Join(projectDir, ".cursor", "rules", "custom.mdc"), cursorMDCContent)
	writeTestFile(t, filepath.Join(projectDir, ".github", "copilot-instructions.md"), copilotContent)

	// Skill without frontmatter and uppercase/underscore dir name -> must normalize.
	writeTestFile(t, filepath.Join(projectDir, ".claude", "skills", "My_Custom_Skill", "SKILL.md"),
		"# My Custom Skill\n\nStep-by-step code review checklist.\n")
	writeTestFile(t, filepath.Join(projectDir, ".claude", "skills", "My_Custom_Skill", "references", "notes.md"),
		"Extra reference notes.\n")

	// Valid Cursor skill.
	writeTestFile(t, filepath.Join(projectDir, ".cursor", "skills", "cursor-helper", "SKILL.md"),
		"---\nname: cursor-helper\ndescription: Helps with Cursor tasks.\n---\n\n# Cursor Helper\n\nFollow repo conventions.\n")

	// Valid Agents skill.
	writeTestFile(t, filepath.Join(projectDir, ".agents", "skills", "agent-helper", "SKILL.md"),
		"---\nname: agent-helper\ndescription: Helps with agent tasks.\n---\n\n# Agent Helper\n\nBe concise.\n")

	res, err := Import(Options{
		Scope:          syncer.ScopeProject,
		SourceDir:      projectDir,
		TargetBrainDir: targetBrain,
		Agents:         syncer.DefaultAgents,
		IncludeCopilot: true,
	})
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}

	if !res.InitializedBrain {
		t.Fatalf("expected InitializedBrain=true")
	}
	if !res.Validated {
		t.Fatalf("expected Validated=true")
	}
	if len(res.ImportedInstructions) != 5 {
		t.Fatalf("expected 5 imported instructions, got %d: %+v", len(res.ImportedInstructions), res.ImportedInstructions)
	}
	if len(res.ImportedSkills) != 3 {
		t.Fatalf("expected 3 imported skills, got %d: %+v", len(res.ImportedSkills), res.ImportedSkills)
	}

	gotAgentsBytes, err := os.ReadFile(filepath.Join(targetBrain, "AGENTS.md"))
	if err != nil {
		t.Fatalf("read target AGENTS.md: %v", err)
	}
	gotAgents := string(gotAgentsBytes)
	for _, want := range []string{
		"## Imported from CLAUDE.md",
		"Always write table-driven tests.",
		"## Imported from AGENTS.md",
		"Keep diffs minimal.",
		"## Imported from .cursorrules",
		"Prefer functional helpers.",
		"## Imported from .cursor/rules/custom.mdc",
		"Use strict TypeScript.",
		"## Imported from .github/copilot-instructions.md",
		"Document exported symbols.",
	} {
		if !strings.Contains(gotAgents, want) {
			t.Errorf("target AGENTS.md missing %q:\n%s", want, gotAgents)
		}
	}
	if strings.Contains(gotAgents, "alwaysApply: true") {
		t.Errorf("expected .mdc YAML frontmatter to be stripped:\n%s", gotAgents)
	}

	// Verify normalized skill and supporting file.
	normSkillPath := filepath.Join(targetBrain, "skills", "my-custom-skill", "SKILL.md")
	parsed, err := skill.ParseFile(normSkillPath)
	if err != nil {
		t.Fatalf("parse normalized skill: %v", err)
	}
	if parsed.Name != "my-custom-skill" {
		t.Errorf("expected normalized slug my-custom-skill, got %q", parsed.Name)
	}
	if strings.TrimSpace(parsed.Description) == "" {
		t.Errorf("expected generated description for normalized skill")
	}
	if _, err := os.Stat(filepath.Join(targetBrain, "skills", "my-custom-skill", "references", "notes.md")); err != nil {
		t.Errorf("expected supporting reference file to be copied: %v", err)
	}

	// Verify full brain validation passes.
	brain, valErrs, err := skill.ValidateBrainDir(targetBrain)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("ValidateBrainDir failed: err=%v valErrs=%v", err, valErrs)
	}
	if len(brain.Skills) != 3 {
		t.Fatalf("expected 3 validated skills, got %d", len(brain.Skills))
	}

	// Verify original source files were not modified.
	origClaude, _ := os.ReadFile(filepath.Join(projectDir, "CLAUDE.md"))
	if string(origClaude) != claudeContent {
		t.Fatalf("source CLAUDE.md was modified")
	}
}

func TestImport_GlobalScopeAndAgentFilter(t *testing.T) {
	homeDir := t.TempDir()
	targetBrain := filepath.Join(t.TempDir(), "global-brain")

	writeTestFile(t, filepath.Join(homeDir, ".claude", "CLAUDE.md"), "# Global Claude\n\nUse Go 1.25.\n")
	writeTestFile(t, filepath.Join(homeDir, ".codex", "AGENTS.md"), "# Global Codex\n\nPrefer stdlib.\n")
	writeTestFile(t, filepath.Join(homeDir, ".gemini", "GEMINI.md"), "# Global Gemini\n\nVerify builds.\n")
	writeTestFile(t, filepath.Join(homeDir, ".gemini", "config", "skills", "gem-review", "SKILL.md"),
		"---\nname: gem-review\ndescription: Gemini review skill.\n---\n\n# Gem Review\n\nCheck edge cases.\n")
	writeTestFile(t, filepath.Join(homeDir, ".cursor", "skills", "cursor-only", "SKILL.md"),
		"---\nname: cursor-only\ndescription: Cursor only.\n---\n\n# Cursor Only\n\nShould be filtered out.\n")

	agents, includeCopilot, err := ParseAgents("claude,codex,antigravity")
	if err != nil {
		t.Fatalf("ParseAgents: %v", err)
	}

	res, err := Import(Options{
		Scope:          syncer.ScopeGlobal,
		HomeDir:        homeDir,
		TargetBrainDir: targetBrain,
		Agents:         agents,
		IncludeCopilot: includeCopilot,
	})
	if err != nil {
		t.Fatalf("Import global failed: %v", err)
	}

	if len(res.ImportedInstructions) != 3 {
		t.Fatalf("expected 3 global instructions, got %d: %+v", len(res.ImportedInstructions), res.ImportedInstructions)
	}
	if len(res.ImportedSkills) != 1 || res.ImportedSkills[0].Slug != "gem-review" {
		t.Fatalf("expected only gem-review skill, got %+v", res.ImportedSkills)
	}

	gotAgentsBytes, _ := os.ReadFile(filepath.Join(targetBrain, "AGENTS.md"))
	gotAgents := string(gotAgentsBytes)
	for _, want := range []string{
		"## Imported from ~/.claude/CLAUDE.md",
		"## Imported from ~/.codex/AGENTS.md",
		"## Imported from ~/.gemini/GEMINI.md",
	} {
		if !strings.Contains(gotAgents, want) {
			t.Errorf("global AGENTS.md missing %q:\n%s", want, gotAgents)
		}
	}
	if _, err := os.Stat(filepath.Join(targetBrain, "skills", "cursor-only")); !os.IsNotExist(err) {
		t.Fatalf("expected cursor-only skill to be excluded by agent filter")
	}
}

func TestImport_StripsRelicMarkersAndSkipsManagedSkills(t *testing.T) {
	projectDir := t.TempDir()
	targetBrain := filepath.Join(t.TempDir(), "clean-brain")

	writeTestFile(t, filepath.Join(projectDir, "CLAUDE.md"),
		"User instructions before.\n\n"+
			syncer.RelicStartMarker+"\nSynced Relic content that must be stripped.\n"+syncer.RelicEndMarker+
			"\n\nUser instructions after.\n")
	writeTestFile(t, filepath.Join(projectDir, "AGENTS.md"),
		syncer.RelicStartMarker+"\nOnly Relic content here.\n"+syncer.RelicEndMarker+"\n")
	writeTestFile(t, filepath.Join(projectDir, ".cursor", "rules", "relic.mdc"),
		syncer.CursorRuleHeader+"\n\nSynced cursor rules.\n")
	writeTestFile(t, filepath.Join(projectDir, ".claude", "skills", "managed-skill", "SKILL.md"),
		"---\nname: managed-skill\ndescription: Managed.\n---\n\n# Managed\n")
	writeTestFile(t, filepath.Join(projectDir, ".claude", "skills", "managed-skill", syncer.ManagedMarkerFile),
		"managed-by: relic\n")
	writeTestFile(t, filepath.Join(projectDir, ".claude", "skills", "local-skill", "SKILL.md"),
		"---\nname: local-skill\ndescription: Local.\n---\n\n# Local\n\nKeep me.\n")

	res, err := Import(Options{
		Scope:          syncer.ScopeProject,
		SourceDir:      projectDir,
		TargetBrainDir: targetBrain,
		Agents:         syncer.DefaultAgents,
		IncludeCopilot: true,
	})
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}

	if len(res.ImportedInstructions) != 1 || res.ImportedInstructions[0].Label != "CLAUDE.md" {
		t.Fatalf("expected only CLAUDE.md imported, got %+v", res.ImportedInstructions)
	}
	if len(res.ImportedSkills) != 1 || res.ImportedSkills[0].Slug != "local-skill" {
		t.Fatalf("expected only local-skill imported, got %+v", res.ImportedSkills)
	}
	if len(res.SkippedManaged) < 3 {
		t.Fatalf("expected AGENTS.md, relic.mdc, and managed-skill in SkippedManaged, got %v", res.SkippedManaged)
	}

	gotAgentsBytes, _ := os.ReadFile(filepath.Join(targetBrain, "AGENTS.md"))
	gotAgents := string(gotAgentsBytes)
	if strings.Contains(gotAgents, syncer.RelicStartMarker) || strings.Contains(gotAgents, syncer.RelicEndMarker) {
		t.Fatalf("Relic markers leaked into AGENTS.md:\n%s", gotAgents)
	}
	if strings.Contains(gotAgents, "Synced Relic content") {
		t.Fatalf("Synced Relic block leaked into AGENTS.md:\n%s", gotAgents)
	}
	if !strings.Contains(gotAgents, "User instructions before.") || !strings.Contains(gotAgents, "User instructions after.") {
		t.Fatalf("User instructions missing from AGENTS.md:\n%s", gotAgents)
	}
}

func TestImport_DryRunNoSideEffects(t *testing.T) {
	projectDir := t.TempDir()
	targetBrain := filepath.Join(t.TempDir(), "nonexistent-brain")

	writeTestFile(t, filepath.Join(projectDir, "CLAUDE.md"), "# Rules\n\nBe safe.\n")
	writeTestFile(t, filepath.Join(projectDir, ".claude", "skills", "audit", "SKILL.md"), "# Audit\n\nCheck security.\n")

	res, err := Import(Options{
		Scope:          syncer.ScopeProject,
		SourceDir:      projectDir,
		TargetBrainDir: targetBrain,
		Agents:         syncer.DefaultAgents,
		IncludeCopilot: true,
		DryRun:         true,
	})
	if err != nil {
		t.Fatalf("Dry-run Import failed: %v", err)
	}
	if !res.DryRun || !res.InitializedBrain {
		t.Fatalf("expected DryRun=true and InitializedBrain=true, got %+v", res)
	}
	if len(res.ImportedInstructions) != 1 || len(res.ImportedSkills) != 1 {
		t.Fatalf("expected 1 instruction and 1 skill planned, got %+v", res)
	}
	if _, err := os.Stat(targetBrain); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not create target brain directory %q", targetBrain)
	}
}

func TestImport_IdempotentConflictsAndForce(t *testing.T) {
	projectDir := t.TempDir()
	targetBrain := filepath.Join(t.TempDir(), "brain")

	writeTestFile(t, filepath.Join(projectDir, "CLAUDE.md"), "Version 1 rules.\n")
	writeTestFile(t, filepath.Join(projectDir, ".claude", "skills", "deploy", "SKILL.md"),
		"---\nname: deploy\ndescription: Deploy v1.\n---\n\n# Deploy v1\n")

	// First import.
	res1, err := Import(Options{
		Scope:          syncer.ScopeProject,
		SourceDir:      projectDir,
		TargetBrainDir: targetBrain,
		Agents:         []syncer.Agent{syncer.AgentClaude},
	})
	if err != nil {
		t.Fatalf("first import failed: %v", err)
	}
	if len(res1.ImportedInstructions) != 1 || len(res1.ImportedSkills) != 1 {
		t.Fatalf("unexpected first import result: %+v", res1)
	}

	// Update source files and run second import without --force.
	writeTestFile(t, filepath.Join(projectDir, "CLAUDE.md"), "Version 2 rules.\n")
	writeTestFile(t, filepath.Join(projectDir, ".claude", "skills", "deploy", "SKILL.md"),
		"---\nname: deploy\ndescription: Deploy v2.\n---\n\n# Deploy v2\n")

	res2, err := Import(Options{
		Scope:          syncer.ScopeProject,
		SourceDir:      projectDir,
		TargetBrainDir: targetBrain,
		Agents:         []syncer.Agent{syncer.AgentClaude},
		Force:          false,
	})
	if err != nil {
		t.Fatalf("second import failed: %v", err)
	}
	if len(res2.ImportedInstructions) != 0 || len(res2.ImportedSkills) != 0 {
		t.Fatalf("expected 0 imports on conflict without --force, got %+v", res2)
	}
	if len(res2.SkippedConflicts) != 2 {
		t.Fatalf("expected 2 skipped conflicts, got %v", res2.SkippedConflicts)
	}

	agentsBytes, _ := os.ReadFile(filepath.Join(targetBrain, "AGENTS.md"))
	if strings.Count(string(agentsBytes), "## Imported from CLAUDE.md") != 1 {
		t.Fatalf("expected no duplicate section heading:\n%s", string(agentsBytes))
	}
	if !strings.Contains(string(agentsBytes), "Version 1 rules.") || strings.Contains(string(agentsBytes), "Version 2 rules.") {
		t.Fatalf("existing AGENTS.md section was overwritten without --force:\n%s", string(agentsBytes))
	}
	skillBytes, _ := os.ReadFile(filepath.Join(targetBrain, "skills", "deploy", "SKILL.md"))
	if !strings.Contains(string(skillBytes), "Deploy v1") {
		t.Fatalf("existing skill was overwritten without --force:\n%s", string(skillBytes))
	}

	// Run third import WITH --force -> should replace cleanly without duplication.
	res3, err := Import(Options{
		Scope:          syncer.ScopeProject,
		SourceDir:      projectDir,
		TargetBrainDir: targetBrain,
		Agents:         []syncer.Agent{syncer.AgentClaude},
		Force:          true,
	})
	if err != nil {
		t.Fatalf("force import failed: %v", err)
	}
	if len(res3.ImportedInstructions) != 1 || !res3.ImportedInstructions[0].Replaced {
		t.Fatalf("expected replaced instruction, got %+v", res3.ImportedInstructions)
	}
	if len(res3.ImportedSkills) != 1 || !res3.ImportedSkills[0].Replaced {
		t.Fatalf("expected replaced skill, got %+v", res3.ImportedSkills)
	}

	agentsBytes, _ = os.ReadFile(filepath.Join(targetBrain, "AGENTS.md"))
	if strings.Count(string(agentsBytes), "## Imported from CLAUDE.md") != 1 {
		t.Fatalf("expected exactly 1 section heading after --force:\n%s", string(agentsBytes))
	}
	if !strings.Contains(string(agentsBytes), "Version 2 rules.") || strings.Contains(string(agentsBytes), "Version 1 rules.") {
		t.Fatalf("expected Version 2 rules after --force:\n%s", string(agentsBytes))
	}
	skillBytes, _ = os.ReadFile(filepath.Join(targetBrain, "skills", "deploy", "SKILL.md"))
	if !strings.Contains(string(skillBytes), "Deploy v2") {
		t.Fatalf("expected Deploy v2 after --force:\n%s", string(skillBytes))
	}
}

func TestImport_RefusesSymlinksAndSkipsScripts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}

	// 1. Symlinked instruction file is refused.
	projectDir := t.TempDir()
	outsideFile := filepath.Join(t.TempDir(), "secret.md")
	writeTestFile(t, outsideFile, "secret")
	if err := os.Symlink(outsideFile, filepath.Join(projectDir, "CLAUDE.md")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := Import(Options{
		Scope:          syncer.ScopeProject,
		SourceDir:      projectDir,
		TargetBrainDir: filepath.Join(t.TempDir(), "brain"),
		Agents:         []syncer.Agent{syncer.AgentClaude},
	}); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink error for CLAUDE.md, got: %v", err)
	}

	// 2. Symlinked file inside skill directory is refused.
	projectDir2 := t.TempDir()
	skillDir := filepath.Join(projectDir2, ".claude", "skills", "bad-skill")
	writeTestFile(t, filepath.Join(skillDir, "SKILL.md"), "# Bad\n\nBody.\n")
	if err := os.Symlink(outsideFile, filepath.Join(skillDir, "leak.md")); err != nil {
		t.Fatalf("symlink in skill: %v", err)
	}
	if _, err := Import(Options{
		Scope:          syncer.ScopeProject,
		SourceDir:      projectDir2,
		TargetBrainDir: filepath.Join(t.TempDir(), "brain2"),
		Agents:         []syncer.Agent{syncer.AgentClaude},
	}); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected symlink error inside skill dir, got: %v", err)
	}

	// 3. Scripts and executable files are skipped unless AllowScripts is true.
	projectDir3 := t.TempDir()
	scriptSkill := filepath.Join(projectDir3, ".claude", "skills", "scripted")
	writeTestFile(t, filepath.Join(scriptSkill, "SKILL.md"), "# Scripted\n\nHas scripts.\n")
	writeTestFile(t, filepath.Join(scriptSkill, "scripts", "run.sh"), "#!/bin/sh\necho hi\n")
	writeTestFile(t, filepath.Join(scriptSkill, "helper.py"), "print('hi')\n")

	brain3 := filepath.Join(t.TempDir(), "brain3")
	res, err := Import(Options{
		Scope:          syncer.ScopeProject,
		SourceDir:      projectDir3,
		TargetBrainDir: brain3,
		Agents:         []syncer.Agent{syncer.AgentClaude},
		AllowScripts:   false,
	})
	if err != nil {
		t.Fatalf("import with scripts skipped failed: %v", err)
	}
	if len(res.SkippedScripts) < 2 {
		t.Fatalf("expected scripts/ and helper.py to be skipped, got %v", res.SkippedScripts)
	}
	if _, err := os.Stat(filepath.Join(brain3, "skills", "scripted", "scripts", "run.sh")); !os.IsNotExist(err) {
		t.Fatalf("expected scripts/run.sh not to be copied by default")
	}

	// With AllowScripts=true and Force=true, scripts are copied.
	resAllow, err := Import(Options{
		Scope:          syncer.ScopeProject,
		SourceDir:      projectDir3,
		TargetBrainDir: brain3,
		Agents:         []syncer.Agent{syncer.AgentClaude},
		AllowScripts:   true,
		Force:          true,
	})
	if err != nil {
		t.Fatalf("import with AllowScripts=true failed: %v", err)
	}
	if len(resAllow.SkippedScripts) != 0 {
		t.Fatalf("expected 0 skipped scripts with AllowScripts=true, got %v", resAllow.SkippedScripts)
	}
	if _, err := os.Stat(filepath.Join(brain3, "skills", "scripted", "scripts", "run.sh")); err != nil {
		t.Fatalf("expected scripts/run.sh to be copied with AllowScripts=true: %v", err)
	}
}
