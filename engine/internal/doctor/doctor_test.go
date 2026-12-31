package doctor

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/skill"
	"github.com/NCG77/relic/engine/internal/starter"
	"github.com/NCG77/relic/engine/internal/syncer"
)

func setupHealthyWorkspace(t *testing.T) (relicHome, brainDir, projectDir string) {
	t.Helper()
	relicHome = t.TempDir()
	t.Setenv("RELIC_HOME", relicHome)

	brainDir = filepath.Join(t.TempDir(), "my-brain")
	if _, err := starter.CopyTo(brainDir); err != nil {
		t.Fatalf("starter.CopyTo() error: %v", err)
	}
	initGitRepo(t, brainDir)

	cfg := &config.Config{
		ActiveBrain: "my-brain",
		Brains: map[string]config.BrainEntry{
			"my-brain": {
				Name:      "my-brain",
				Source:    brainDir,
				LocalPath: brainDir,
				BrainDir:  brainDir,
				IsRemote:  false,
			},
		},
	}
	if err := config.Save(cfg); err != nil {
		t.Fatalf("config.Save() error: %v", err)
	}

	brain, valErrs, err := skill.ValidateBrainDir(brainDir)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("ValidateBrainDir() failed: err=%v valErrs=%v", err, valErrs)
	}

	projectDir = filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	initGitRepo(t, projectDir)

	if _, err := syncer.Sync(brain, syncer.Options{
		Scope:     syncer.ScopeProject,
		TargetDir: projectDir,
		Exclude:   true,
	}); err != nil {
		t.Fatalf("syncer.Sync() error: %v", err)
	}
	return relicHome, brainDir, projectDir
}

func TestDoctor_HealthyStateAndReadOnly(t *testing.T) {
	relicHome, brainDir, projectDir := setupHealthyWorkspace(t)

	cfgPath := filepath.Join(relicHome, "config.json")
	statePath := filepath.Join(relicHome, "sync-state.json")
	cfgBefore, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	stateBefore, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}

	report := Run(Options{})
	if report.HasFailures() {
		t.Fatalf("expected healthy report with 0 failures, got: %+v", report.Findings)
	}
	if report.Summary.Warn != 0 {
		t.Fatalf("expected 0 warnings in healthy state, got %d: %+v", report.Summary.Warn, report.Findings)
	}
	if report.Summary.Pass == 0 {
		t.Fatalf("expected pass findings in healthy state, got 0")
	}
	if report.ActiveBrain != "my-brain" || !samePath(report.BrainDir, brainDir) {
		t.Fatalf("unexpected report header: active=%q brainDir=%q", report.ActiveBrain, report.BrainDir)
	}

	var buf bytes.Buffer
	FormatText(&buf, report)
	out := buf.String()
	if !strings.Contains(out, "Relic Doctor") || !strings.Contains(out, "Summary:") {
		t.Fatalf("unexpected FormatText output:\n%s", out)
	}

	// Verify read-only guarantee: config, sync-state, and git status are untouched.
	cfgAfter, _ := os.ReadFile(cfgPath)
	stateAfter, _ := os.ReadFile(statePath)
	if !bytes.Equal(cfgBefore, cfgAfter) || !bytes.Equal(stateBefore, stateAfter) {
		t.Fatal("doctor mutated config.json or sync-state.json")
	}
	if _, err := os.Stat(filepath.Join(projectDir, "AGENTS.md")); err != nil {
		t.Fatalf("expected project AGENTS.md to remain intact: %v", err)
	}
}

func TestDoctor_MissingRelicHomeDoesNotCreateIt(t *testing.T) {
	missingHome := filepath.Join(t.TempDir(), "does-not-exist")
	report := Run(Options{RelicHome: missingHome})
	if report.HasFailures() {
		t.Fatalf("missing RELIC_HOME should warn, not fail: %+v", report.Findings)
	}
	if report.Summary.Warn == 0 {
		t.Fatalf("expected warning for missing RELIC_HOME, got %+v", report.Findings)
	}
	if _, err := os.Stat(missingHome); !os.IsNotExist(err) {
		t.Fatalf("doctor must not create RELIC_HOME, stat err=%v", err)
	}
}

func TestDoctor_SymlinksDetected(t *testing.T) {
	relicHome, brainDir, projectDir := setupHealthyWorkspace(t)

	// 1. Broken symlink inside RELIC_HOME
	brokenHomeLink := filepath.Join(relicHome, "broken-link")
	trySymlink(t, filepath.Join(relicHome, "nonexistent-target"), brokenHomeLink)

	// 2. Unexpected symlink inside brain directory
	brainLink := filepath.Join(brainDir, "extra-link.md")
	trySymlink(t, filepath.Join(brainDir, "AGENTS.md"), brainLink)

	// 3. Symlink replacing a synced instruction file
	claudePath := filepath.Join(projectDir, "CLAUDE.md")
	if err := os.Remove(claudePath); err != nil {
		t.Fatal(err)
	}
	trySymlink(t, filepath.Join(brainDir, "AGENTS.md"), claudePath)

	report := Run(Options{})
	if !report.HasFailures() {
		t.Fatalf("expected failures for broken/unexpected symlinks, got: %+v", report.Findings)
	}
	assertHasFinding(t, report, "symlinks", SeverityFail, "broken symlink")
	assertHasFinding(t, report, "symlinks", SeverityFail, "unexpected symlink")
	assertHasTargetFinding(t, report, "symlinks", SeverityFail, claudePath)
}

func TestDoctor_ManagedBlocksIntegrity(t *testing.T) {
	cases := []struct {
		name       string
		content    string
		wantSubstr string
	}{
		{
			name:       "unbalanced_missing_end",
			content:    "# Project\n\n<!-- relic:start -->\n# Rules\n",
			wantSubstr: "unbalanced",
		},
		{
			name:       "unbalanced_orphaned_end",
			content:    "# Project\n\n<!-- relic:end -->\n",
			wantSubstr: "unbalanced",
		},
		{
			name:       "inverted_markers",
			content:    "<!-- relic:end -->\n# Rules\n<!-- relic:start -->\n",
			wantSubstr: "inverted",
		},
		{
			name:       "duplicate_blocks",
			content:    "<!-- relic:start -->\nA\n<!-- relic:end -->\n<!-- relic:start -->\nB\n<!-- relic:end -->\n",
			wantSubstr: "duplicate",
		},
		{
			name:       "tampered_incomplete_marker",
			content:    "<!-- relic:start\n# Rules\n<!-- relic:end -->\n",
			wantSubstr: "tampered",
		},
		{
			name:       "empty_managed_block",
			content:    "<!-- relic:start -->\n   \n<!-- relic:end -->\n",
			wantSubstr: "empty",
		},
		{
			name:       "missing_managed_block_in_tracked_file",
			content:    "# Just user docs\n",
			wantSubstr: "missing",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, projectDir := setupHealthyWorkspace(t)
			agentsPath := filepath.Join(projectDir, "AGENTS.md")
			if err := os.WriteFile(agentsPath, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}

			report := Run(Options{})
			if !report.HasFailures() {
				t.Fatalf("expected failure for %s, got: %+v", tc.name, report.Findings)
			}
			assertHasFinding(t, report, "managed-blocks", SeverityFail, tc.wantSubstr)
		})
	}
}

func TestDoctor_OrphanedManagedBlockInUntrackedFile(t *testing.T) {
	_, _, projectDir := setupHealthyWorkspace(t)

	// Remove projectDir from sync-state.json so AGENTS.md becomes an orphaned managed block.
	st, err := config.LoadSyncState()
	if err != nil {
		t.Fatal(err)
	}
	st.Targets = make(map[string]config.SyncRecord)
	if err := config.SaveSyncState(st); err != nil {
		t.Fatal(err)
	}

	report := Run(Options{Dir: projectDir})
	assertHasFinding(t, report, "sync-state", SeverityWarn, "not tracked in sync-state.json")
	assertHasFinding(t, report, "managed-blocks", SeverityWarn, "orphaned Relic managed block")
}

func TestDoctor_StaleSyncStateEntries(t *testing.T) {
	_, _, projectDir := setupHealthyWorkspace(t)

	st, err := config.LoadSyncState()
	if err != nil {
		t.Fatal(err)
	}
	rec, ok := st.Targets["project:"+projectDir]
	if !ok || len(rec.SkillDirs) < 2 {
		t.Fatalf("expected at least 2 synced skill dirs, got %+v", rec.SkillDirs)
	}

	// Remove one synced instruction file and one synced skill directory.
	if err := os.Remove(filepath.Join(projectDir, "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(rec.SkillDirs[0]); err != nil {
		t.Fatal(err)
	}
	// Remove .relic-managed from another synced skill dir.
	if err := os.Remove(filepath.Join(rec.SkillDirs[1], syncer.ManagedMarkerFile)); err != nil {
		t.Fatal(err)
	}

	// Add an orphaned target directory that does not exist on disk.
	ghostDir := filepath.Join(t.TempDir(), "deleted-project")
	st.Targets["project:"+ghostDir] = config.SyncRecord{
		InstructionFiles: []string{filepath.Join(ghostDir, "AGENTS.md")},
	}
	if err := config.SaveSyncState(st); err != nil {
		t.Fatal(err)
	}

	report := Run(Options{})
	if report.HasFailures() {
		t.Fatalf("stale sync-state entries should warn, not fail: %+v", report.Findings)
	}
	assertHasFinding(t, report, "sync-state", SeverityWarn, "orphaned sync-state.json target")
	assertHasFinding(t, report, "sync-state", SeverityWarn, "synced instruction file no longer exists")
	assertHasFinding(t, report, "sync-state", SeverityWarn, "synced skill directory no longer exists")
	assertHasFinding(t, report, "sync-state", SeverityWarn, "missing .relic-managed marker")
}

func TestDoctor_BrainGitHealth(t *testing.T) {
	t.Run("dirty_working_tree", func(t *testing.T) {
		_, brainDir, _ := setupHealthyWorkspace(t)
		if err := os.WriteFile(filepath.Join(brainDir, "uncommitted.txt"), []byte("dirty\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		report := Run(Options{})
		if report.HasFailures() {
			t.Fatalf("dirty working tree should warn, not fail: %+v", report.Findings)
		}
		assertHasFinding(t, report, "brain-git", SeverityWarn, "dirty/unpinned")
	})

	t.Run("detached_head", func(t *testing.T) {
		_, brainDir, _ := setupHealthyWorkspace(t)
		runGitTest(t, brainDir, "checkout", "--detach", "HEAD")
		report := Run(Options{})
		if report.HasFailures() {
			t.Fatalf("detached HEAD should warn, not fail: %+v", report.Findings)
		}
		assertHasFinding(t, report, "brain-git", SeverityWarn, "detached HEAD")
	})

	t.Run("missing_brain_path", func(t *testing.T) {
		_, brainDir, _ := setupHealthyWorkspace(t)
		if err := os.RemoveAll(brainDir); err != nil {
			t.Fatal(err)
		}
		report := Run(Options{})
		if !report.HasFailures() {
			t.Fatalf("expected failure for missing brain path, got: %+v", report.Findings)
		}
		assertHasFinding(t, report, "brain", SeverityFail, "does not exist")
	})
}

func TestDoctor_DirFilterScopesSyncAudit(t *testing.T) {
	_, _, projectDir := setupHealthyWorkspace(t)

	// Add an unrelated broken target in sync-state.json.
	st, err := config.LoadSyncState()
	if err != nil {
		t.Fatal(err)
	}
	ghostDir := filepath.Join(t.TempDir(), "other-deleted-project")
	st.Targets["project:"+ghostDir] = config.SyncRecord{
		InstructionFiles: []string{filepath.Join(ghostDir, "AGENTS.md")},
	}
	if err := config.SaveSyncState(st); err != nil {
		t.Fatal(err)
	}

	// Filtering to projectDir should ignore the unrelated ghostDir.
	report := Run(Options{Dir: projectDir})
	if report.HasFailures() || report.Summary.Warn != 0 {
		t.Fatalf("expected clean report when filtered to healthy projectDir, got: %+v", report.Findings)
	}
}

func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	runGitTest(t, dir, "init")
	runGitTest(t, dir, "config", "user.email", "test@example.com")
	runGitTest(t, dir, "config", "user.name", "Test User")
	runGitTest(t, dir, "add", ".")
	runGitTest(t, dir, "commit", "-m", "init", "--allow-empty")
}

func runGitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmdArgs := append([]string{"-C", dir}, args...)
	if out, err := exec.Command("git", cmdArgs...).CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func trySymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks not supported in this environment: %v", err)
	}
}

func assertHasFinding(t *testing.T, r *Report, category string, sev Severity, msgSubstr string) {
	t.Helper()
	for _, f := range r.Findings {
		if f.Category == category && f.Severity == sev && strings.Contains(strings.ToLower(f.Message), strings.ToLower(msgSubstr)) {
			return
		}
	}
	t.Fatalf("expected finding (category=%q severity=%q message~=%q), got:\n%+v", category, sev, msgSubstr, r.Findings)
}

func assertHasTargetFinding(t *testing.T, r *Report, category string, sev Severity, target string) {
	t.Helper()
	for _, f := range r.Findings {
		if f.Category == category && f.Severity == sev && samePath(f.Target, target) {
			return
		}
	}
	t.Fatalf("expected finding (category=%q severity=%q target=%q), got:\n%+v", category, sev, target, r.Findings)
}
