package syncer

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/skill"
)

func TestUnifiedDiff_NewModifiedUnchangedAndMultiHunk(t *testing.T) {
	// Unchanged
	if got := UnifiedDiff("AGENTS.md", "line1\nline2\n", "line1\nline2\n", true); got != "" {
		t.Fatalf("expected empty diff for unchanged file, got:\n%s", got)
	}

	// New file
	newDiff := UnifiedDiff("AGENTS.md", "", "# Title\nRule 1\n", false)
	for _, want := range []string{"--- /dev/null\n", "+++ b/AGENTS.md\n", "@@ -0,0 +1,2 @@\n", "+# Title\n", "+Rule 1\n"} {
		if !strings.Contains(newDiff, want) {
			t.Fatalf("new file diff missing %q:\n%s", want, newDiff)
		}
	}

	// Modified file with single hunk
	before := "header\nkeep1\nold rule\nkeep2\nfooter\n"
	after := "header\nkeep1\nnew rule\nkeep2\nfooter\n"
	modDiff := UnifiedDiff("CLAUDE.md", before, after, true)
	for _, want := range []string{"--- a/CLAUDE.md\n", "+++ b/CLAUDE.md\n", "-old rule\n", "+new rule\n", " keep1\n", " keep2\n"} {
		if !strings.Contains(modDiff, want) {
			t.Fatalf("modified diff missing %q:\n%s", want, modDiff)
		}
	}

	// Multi-hunk diff (> 6 unchanged lines between two changes)
	var beforeLines, afterLines []string
	for i := 1; i <= 15; i++ {
		line := "line-" + string(rune('a'+i-1))
		beforeLines = append(beforeLines, line)
		afterLines = append(afterLines, line)
	}
	afterLines[1] = "line-b-modified"
	afterLines[13] = "line-n-modified"
	multiDiff := UnifiedDiff("multi.md", strings.Join(beforeLines, "\n")+"\n", strings.Join(afterLines, "\n")+"\n", true)
	if count := strings.Count(multiDiff, "@@ "); count != 2 {
		t.Fatalf("expected 2 hunks in multi-hunk diff, got %d:\n%s", count, multiDiff)
	}
}

func TestSync_DiffIsNonMutatingAndSummarizesSkills(t *testing.T) {
	relicHome := t.TempDir()
	t.Setenv("RELIC_HOME", relicHome)

	brainDir := t.TempDir()
	writeTestFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Brain\n\nRule A.\n")
	writeTestFile(t, filepath.Join(brainDir, "STYLE.md"), "# Style\n\n- Keep functions small.\n")
	writeTestFile(t, filepath.Join(brainDir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha v1\n")
	writeTestFile(t, filepath.Join(brainDir, "skills", "alpha", "references", "old.md"), "old ref\n")

	brain := loadBrainFromDir(t, brainDir)
	projectDir := t.TempDir()
	// Pre-existing user AGENTS.md without Relic block.
	agentsPath := filepath.Join(projectDir, "AGENTS.md")
	writeTestFile(t, agentsPath, "# Project Rules\n\nDo not break prod.\n")

	// 1. Run --diff (even with Backup: true, preview must not write anything or create backups).
	diffRes, err := Sync(brain, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude, AgentCursor, AgentCodex},
		Diff:      true,
		Backup:    true,
	})
	if err != nil {
		t.Fatalf("Sync(Diff) error: %v", err)
	}
	if !diffRes.Diff {
		t.Fatal("expected res.Diff == true")
	}
	if diffRes.BackupID != "" {
		t.Fatalf("diff preview must not create backup, got %q", diffRes.BackupID)
	}

	// Verify non-mutating: AGENTS.md unchanged, CLAUDE.md and .cursor/rules/relic.mdc absent, skills absent.
	gotAgents, err := os.ReadFile(agentsPath)
	if err != nil || string(gotAgents) != "# Project Rules\n\nDo not break prod.\n" {
		t.Fatalf("AGENTS.md was mutated during --diff: %q err=%v", string(gotAgents), err)
	}
	for _, absent := range []string{
		filepath.Join(projectDir, "CLAUDE.md"),
		filepath.Join(projectDir, ".cursor", "rules", "relic.mdc"),
		filepath.Join(projectDir, ".claude", "skills", "alpha"),
		filepath.Join(relicHome, "sync-state.json"),
		filepath.Join(relicHome, "backups"),
	} {
		if _, err := os.Stat(absent); !os.IsNotExist(err) {
			t.Fatalf("diff preview must not create %q", absent)
		}
	}

	// Check FileDiffs: AGENTS.md modified (preserving user lines), CLAUDE.md & relic.mdc added.
	byPath := make(map[string]FileDiff)
	for _, fd := range diffRes.FileDiffs {
		byPath[fd.Path] = fd
	}
	if fd := byPath[agentsPath]; fd.Status != "modified" || !strings.Contains(fd.Unified, " # Project Rules") || !strings.Contains(fd.Unified, "+<!-- relic:start -->") {
		t.Fatalf("unexpected AGENTS.md diff: %+v", fd)
	}
	claudePath := filepath.Join(projectDir, "CLAUDE.md")
	if fd := byPath[claudePath]; fd.Status != "added" || !strings.Contains(fd.Unified, "--- /dev/null") {
		t.Fatalf("unexpected CLAUDE.md diff: %+v", fd)
	}
	mdcPath := filepath.Join(projectDir, ".cursor", "rules", "relic.mdc")
	if fd := byPath[mdcPath]; fd.Status != "added" || !strings.Contains(fd.Unified, "+alwaysApply: true") {
		t.Fatalf("unexpected relic.mdc diff: %+v", fd)
	}

	// Check SkillDiffs: all added.
	if len(diffRes.SkillDiffs) != 3 {
		t.Fatalf("expected 3 skill diffs, got %d: %+v", len(diffRes.SkillDiffs), diffRes.SkillDiffs)
	}
	for _, sd := range diffRes.SkillDiffs {
		if sd.Status != "added" || len(sd.AddedFiles) != 2 {
			t.Fatalf("expected added skill with 2 files, got %+v", sd)
		}
	}

	// 2. Real sync, then --diff should show all files and skills unchanged.
	if _, err := Sync(brain, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude, AgentCursor, AgentCodex},
	}); err != nil {
		t.Fatalf("Sync() error: %v", err)
	}

	unchangedRes, err := Sync(brain, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude, AgentCursor, AgentCodex},
		Diff:      true,
	})
	if err != nil {
		t.Fatalf("Sync(Diff unchanged) error: %v", err)
	}
	for _, fd := range unchangedRes.FileDiffs {
		if fd.Status != "unchanged" || fd.Unified != "" {
			t.Fatalf("expected unchanged file diff, got %+v", fd)
		}
	}
	for _, sd := range unchangedRes.SkillDiffs {
		if sd.Status != "unchanged" {
			t.Fatalf("expected unchanged skill diff, got %+v", sd)
		}
	}

	// 3. Modify brain (update STYLE.md, update SKILL.md, add new.md, remove old.md) and diff again.
	writeTestFile(t, filepath.Join(brainDir, "STYLE.md"), "# Style\n\n- Keep functions tiny and focused.\n")
	writeTestFile(t, filepath.Join(brainDir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha v2\n")
	writeTestFile(t, filepath.Join(brainDir, "skills", "alpha", "references", "new.md"), "new ref\n")
	if err := os.Remove(filepath.Join(brainDir, "skills", "alpha", "references", "old.md")); err != nil {
		t.Fatal(err)
	}

	brain2 := loadBrainFromDir(t, brainDir)
	updateRes, err := Sync(brain2, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentCodex},
		Diff:      true,
	})
	if err != nil {
		t.Fatalf("Sync(Diff update) error: %v", err)
	}
	if len(updateRes.FileDiffs) != 1 || updateRes.FileDiffs[0].Status != "modified" {
		t.Fatalf("expected modified AGENTS.md diff, got %+v", updateRes.FileDiffs)
	}
	u := updateRes.FileDiffs[0].Unified
	if !strings.Contains(u, "-- Keep functions small.") || !strings.Contains(u, "+- Keep functions tiny and focused.") {
		t.Fatalf("expected style rule diff lines, got:\n%s", u)
	}
	if len(updateRes.SkillDiffs) != 1 {
		t.Fatalf("expected 1 skill diff, got %+v", updateRes.SkillDiffs)
	}
	sd := updateRes.SkillDiffs[0]
	if sd.Status != "updated" ||
		!slices.Equal(sd.AddedFiles, []string{"references/new.md"}) ||
		!slices.Equal(sd.UpdatedFiles, []string{"SKILL.md"}) ||
		!slices.Equal(sd.RemovedFiles, []string{"references/old.md"}) {
		t.Fatalf("unexpected updated SkillDiff: %+v", sd)
	}
}

func loadBrainFromDir(t *testing.T, dir string) *skill.Brain {
	t.Helper()
	brain, valErrs, err := skill.ValidateBrainDir(dir)
	if err != nil {
		t.Fatalf("ValidateBrainDir(%q) error: %v", dir, err)
	}
	if len(valErrs) > 0 {
		t.Fatalf("ValidateBrainDir(%q) validation errors: %v", dir, valErrs)
	}
	return brain
}
