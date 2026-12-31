package syncer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSync_BackupAndRestore(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Brain v2\n\nNew rule.\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha v2.\n---\n\n# Alpha v2\n",
		"skills/beta/SKILL.md":  "---\nname: beta\ndescription: Beta.\n---\n\n# Beta\n",
	})

	projectDir := t.TempDir()
	agentsPath := filepath.Join(projectDir, "AGENTS.md")
	writeTestFile(t, agentsPath, "# Existing Project Agents\n\nOriginal content.\n")

	// Pre-existing managed skill alpha with v1 content.
	alphaDir := filepath.Join(projectDir, ".agents", "skills", "alpha")
	writeTestFile(t, filepath.Join(alphaDir, ManagedMarkerFile), managedMarkerContent)
	writeTestFile(t, filepath.Join(alphaDir, "SKILL.md"), "# Alpha v1\n")

	// Sync with Backup: true.
	res, err := Sync(brain, Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentCodex, AgentClaude, AgentCursor},
		Backup:    true,
		BrainName: "test-brain",
	})
	if err != nil {
		t.Fatalf("Sync(Backup) error: %v", err)
	}
	if res.BackupID == "" || res.BackupDir == "" {
		t.Fatalf("expected backup snapshot ID and dir, got %+v", res)
	}

	// Verify sync mutated AGENTS.md, created CLAUDE.md and relic.mdc, updated alpha, created beta.
	gotAgents, _ := os.ReadFile(agentsPath)
	if !strings.Contains(string(gotAgents), "New rule.") {
		t.Fatalf("expected synced AGENTS.md to contain new rule, got:\n%s", string(gotAgents))
	}
	claudePath := filepath.Join(projectDir, "CLAUDE.md")
	mdcPath := filepath.Join(projectDir, ".cursor", "rules", "relic.mdc")
	betaDir := filepath.Join(projectDir, ".agents", "skills", "beta")
	for _, p := range []string{claudePath, mdcPath, betaDir} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected synced path %q to exist: %v", p, err)
		}
	}

	// ListBackups should return our snapshot.
	list, err := ListBackups()
	if err != nil {
		t.Fatalf("ListBackups() error: %v", err)
	}
	if len(list) != 1 || list[0].ID != res.BackupID || list[0].BrainName != "test-brain" {
		t.Fatalf("unexpected backup list: %+v", list)
	}

	// Dry-run restore must not mutate files.
	dryRes, err := RestoreBackup(res.BackupID, true)
	if err != nil {
		t.Fatalf("RestoreBackup(dryRun) error: %v", err)
	}
	if !dryRes.DryRun || len(dryRes.RestoredFiles) == 0 || len(dryRes.RemovedFiles) == 0 {
		t.Fatalf("unexpected dry-run restore result: %+v", dryRes)
	}
	if _, err := os.Stat(claudePath); err != nil {
		t.Fatal("dry-run restore must not remove CLAUDE.md")
	}

	// Real restore rolls back everything to pre-sync state.
	restoreRes, err := RestoreBackup(res.BackupID, false)
	if err != nil {
		t.Fatalf("RestoreBackup() error: %v", err)
	}
	if restoreRes.SnapshotID != res.BackupID {
		t.Fatalf("unexpected snapshot ID: %+v", restoreRes)
	}

	// AGENTS.md restored to exact pre-sync bytes.
	gotAgents, err = os.ReadFile(agentsPath)
	if err != nil || string(gotAgents) != "# Existing Project Agents\n\nOriginal content.\n" {
		t.Fatalf("AGENTS.md not restored: %q err=%v", string(gotAgents), err)
	}
	// Alpha skill restored to v1.
	gotAlpha, err := os.ReadFile(filepath.Join(alphaDir, "SKILL.md"))
	if err != nil || string(gotAlpha) != "# Alpha v1\n" {
		t.Fatalf("alpha skill not restored: %q err=%v", string(gotAlpha), err)
	}
	// Newly created files and skill dirs removed.
	for _, removed := range []string{claudePath, mdcPath, betaDir} {
		if _, err := os.Stat(removed); !os.IsNotExist(err) {
			t.Fatalf("expected newly synced path %q to be removed on restore", removed)
		}
	}
}

func TestRestoreBackup_LatestAndMultipleSnapshots(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	projectDir := t.TempDir()
	agentsPath := filepath.Join(projectDir, "AGENTS.md")
	writeTestFile(t, agentsPath, "# State 0\n")

	brain1 := loadTestBrain(t, map[string]string{
		"AGENTS.md":             "# State 1\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
	})
	res1, err := Sync(brain1, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentCodex}, Backup: true})
	if err != nil {
		t.Fatalf("first Sync(Backup) error: %v", err)
	}

	brain2 := loadTestBrain(t, map[string]string{
		"AGENTS.md":             "# State 2\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
	})
	res2, err := Sync(brain2, Options{Scope: ScopeProject, TargetDir: projectDir, Agents: []Agent{AgentCodex}, Backup: true})
	if err != nil {
		t.Fatalf("second Sync(Backup) error: %v", err)
	}
	if res1.BackupID == res2.BackupID {
		t.Fatalf("expected unique backup IDs, both were %q", res1.BackupID)
	}

	list, err := ListBackups()
	if err != nil {
		t.Fatalf("ListBackups() error: %v", err)
	}
	if len(list) != 2 || list[0].ID != res2.BackupID || list[1].ID != res1.BackupID {
		t.Fatalf("expected newest-first order [%s, %s], got %+v", res2.BackupID, res1.BackupID, list)
	}

	// Restore "latest" should restore State 1 (the pre-sync state before brain2).
	if _, err := RestoreBackup("latest", false); err != nil {
		t.Fatalf("RestoreBackup(latest) error: %v", err)
	}
	got, _ := os.ReadFile(agentsPath)
	if !strings.Contains(string(got), "# State 1") || strings.Contains(string(got), "# State 2") {
		t.Fatalf("expected State 1 after restoring latest, got:\n%s", string(got))
	}
}

func TestBackupAndRestore_SecurityChecks(t *testing.T) {
	relicHome := t.TempDir()
	t.Setenv("RELIC_HOME", relicHome)

	// Invalid snapshot IDs must be rejected.
	for _, badID := range []string{"", ".", "..", "../escape", "a/b", ".hidden", "-flag", "id\x00bad"} {
		if _, err := RestoreBackup(badID, false); err == nil {
			t.Errorf("expected error for bad snapshot ID %q", badID)
		}
	}

	// Tampered metadata.json pointing outside TargetDir must be rejected.
	targetDir := t.TempDir()
	snapDir := filepath.Join(relicHome, "backups", "20260101T000000Z")
	writeTestFile(t, filepath.Join(snapDir, "files", "escape.txt"), "evil\n")
	tampered := BackupMetadata{
		ID:        "20260101T000000Z",
		Scope:     ScopeProject,
		TargetDir: targetDir,
		Entries: []BackupEntry{
			{
				OriginalPath: filepath.Join(filepath.Dir(targetDir), "outside.txt"),
				RelPath:      "../outside.txt",
				BackupRel:    "escape.txt",
				Kind:         "file",
				Existed:      true,
			},
		},
	}
	data, _ := json.Marshal(tampered)
	writeTestFile(t, filepath.Join(snapDir, backupMetadataFile), string(data))
	if _, err := RestoreBackup("20260101T000000Z", false); err == nil {
		t.Fatal("expected tampered rel_path traversal in metadata.json to be rejected")
	}

	// Symlink safety during backup and restore (skip on Windows if symlink creation isn't privileged).
	if runtime.GOOS == "windows" {
		return
	}
	outsideFile := filepath.Join(t.TempDir(), "secret.txt")
	writeTestFile(t, outsideFile, "secret\n")

	symProject := t.TempDir()
	if err := os.Symlink(outsideFile, filepath.Join(symProject, "AGENTS.md")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}
	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md":             "# Brain\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
	})
	if _, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: symProject, Agents: []Agent{AgentCodex}, Backup: true}); err == nil {
		t.Fatal("expected backup to reject symlink target AGENTS.md")
	}

	// Valid backup, then replace destination with symlink before restore -> must refuse.
	cleanProject := t.TempDir()
	writeTestFile(t, filepath.Join(cleanProject, "AGENTS.md"), "# Original\n")
	res, err := Sync(brain, Options{Scope: ScopeProject, TargetDir: cleanProject, Agents: []Agent{AgentCodex}, Backup: true})
	if err != nil {
		t.Fatalf("Sync(Backup) error: %v", err)
	}
	if err := os.Remove(filepath.Join(cleanProject, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(cleanProject, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreBackup(res.BackupID, false); err == nil {
		t.Fatal("expected restore to refuse writing through symlink AGENTS.md")
	}
}
