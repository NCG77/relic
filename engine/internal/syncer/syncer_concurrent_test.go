package syncer

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NCG77/relic/engine/internal/config"
)

func TestSyncUnsync_Concurrent(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md": "# Concurrent Brain\n\nKeep code clean.\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha skill.\n---\n\n# Alpha\n",
		"skills/beta/SKILL.md":  "---\nname: beta\ndescription: Beta skill.\n---\n\n# Beta\n",
	})

	// 1. Concurrent Sync across multiple distinct project directories exercises sync-state.json updates.
	const numProjects = 6
	projectDirs := make([]string, numProjects)
	for i := range numProjects {
		projectDirs[i] = t.TempDir()
	}

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []string
	)
	recordErr := func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		errs = append(errs, fmt.Sprintf(format, args...))
	}

	for i, dir := range projectDirs {
		wg.Add(1)
		go func(idx int, projDir string) {
			defer wg.Done()
			for round := range 3 {
				if _, err := Sync(brain, Options{
					Scope:     ScopeProject,
					TargetDir: projDir,
					Agents:    []Agent{AgentClaude, AgentCodex},
				}); err != nil {
					recordErr("project[%d] round %d Sync error: %v", idx, round, err)
					return
				}
			}
		}(i, dir)
	}
	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("concurrent multi-project Sync errors:\n%s", strings.Join(errs, "\n"))
	}

	state, err := config.LoadSyncState()
	if err != nil {
		t.Fatalf("LoadSyncState after concurrent Sync: %v", err)
	}
	for i, dir := range projectDirs {
		absDir, err := filepath.Abs(dir)
		if err != nil {
			t.Fatal(err)
		}
		key := "project:" + absDir
		rec, ok := state.Targets[key]
		if !ok {
			t.Errorf("sync-state.json missing target %q for project[%d]", key, i)
			continue
		}
		if len(rec.SkillDirs) == 0 || len(rec.InstructionFiles) == 0 {
			t.Errorf("sync-state.json target %q has incomplete record: %+v", key, rec)
		}
		assertNoLeftoverSyncTempDirs(t, filepath.Join(dir, ".claude", "skills"))
		assertNoLeftoverSyncTempDirs(t, filepath.Join(dir, ".agents", "skills"))
	}

	// 2. Concurrent Sync and Unsync against a shared project directory exercises swapDir + sync-state.json.
	sharedDir := t.TempDir()
	const workers = 6
	for w := range workers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for iter := range 4 {
				if (worker+iter)%2 == 0 {
					if _, err := Sync(brain, Options{
						Scope:     ScopeProject,
						TargetDir: sharedDir,
						Agents:    []Agent{AgentClaude, AgentCursor},
					}); err != nil {
						recordErr("shared worker %d iter %d Sync error: %v", worker, iter, err)
					}
				} else {
					if _, err := Unsync(Options{
						Scope:     ScopeProject,
						TargetDir: sharedDir,
						Agents:    []Agent{AgentClaude, AgentCursor},
					}); err != nil {
						recordErr("shared worker %d iter %d Unsync error: %v", worker, iter, err)
					}
				}
			}
		}(w)
	}
	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("concurrent shared Sync/Unsync errors:\n%s", strings.Join(errs, "\n"))
	}

	// Verify sync-state.json is valid JSON and no temp/backup directories remain.
	if _, err := config.LoadSyncState(); err != nil {
		t.Fatalf("LoadSyncState after concurrent Sync/Unsync: %v", err)
	}
	assertNoLeftoverSyncTempDirs(t, filepath.Join(sharedDir, ".claude", "skills"))
	assertNoLeftoverSyncTempDirs(t, filepath.Join(sharedDir, ".cursor", "skills"))

	// Final Sync should converge cleanly to a complete synced state.
	finalRes, err := Sync(brain, Options{
		Scope:     ScopeProject,
		TargetDir: sharedDir,
		Agents:    []Agent{AgentClaude, AgentCursor},
	})
	if err != nil {
		t.Fatalf("final converging Sync error: %v", err)
	}
	if finalRes.SkillsSynced != 2 {
		t.Fatalf("final Sync SkillsSynced = %d, want 2", finalRes.SkillsSynced)
	}
	assertNoLeftoverSyncTempDirs(t, filepath.Join(sharedDir, ".claude", "skills"))
	assertNoLeftoverSyncTempDirs(t, filepath.Join(sharedDir, ".cursor", "skills"))
}

func TestSync_DisjointTargetsDoNotBlockAndDryRunIsLockFree(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md":             "# Parallel Brain\n\nKeep code clean.\n",
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Alpha skill.\n---\n\n# Alpha\n",
	})

	dirA := t.TempDir()
	dirB := t.TempDir()
	dirC := t.TempDir()

	// Seed dirA and dirC in sync-state.json first.
	if _, err := Sync(brain, Options{
		Scope:     ScopeProject,
		TargetDir: dirA,
		Agents:    []Agent{AgentClaude},
	}); err != nil {
		t.Fatalf("seed Sync dirA: %v", err)
	}
	if _, err := Sync(brain, Options{
		Scope:     ScopeProject,
		TargetDir: dirC,
		Agents:    []Agent{AgentClaude},
	}); err != nil {
		t.Fatalf("seed Sync dirC: %v", err)
	}

	// Hold the per-target lock for dirA to simulate an in-flight Sync/Unsync on dirA.
	unlockA := syncTargetLocks.Lock(canonicalStateKey(ScopeProject, "project:"+filepath.Clean(dirA)))
	defer unlockA()

	// 1. Sync on disjoint target dirB must complete without blocking on dirA's lock.
	syncBDone := make(chan error, 1)
	go func() {
		_, err := Sync(brain, Options{
			Scope:     ScopeProject,
			TargetDir: dirB,
			Agents:    []Agent{AgentClaude},
		})
		syncBDone <- err
	}()
	select {
	case err := <-syncBDone:
		if err != nil {
			t.Fatalf("Sync on disjoint dirB failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Sync on disjoint dirB blocked while dirA target lock was held")
	}

	// 2. Unsync on disjoint target dirC must complete without blocking on dirA's lock
	// and must preserve dirA and dirB in sync-state.json.
	unsyncCDone := make(chan error, 1)
	go func() {
		_, err := Unsync(Options{
			Scope:     ScopeProject,
			TargetDir: dirC,
			Agents:    []Agent{AgentClaude},
		})
		unsyncCDone <- err
	}()
	select {
	case err := <-unsyncCDone:
		if err != nil {
			t.Fatalf("Unsync on disjoint dirC failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Unsync on disjoint dirC blocked while dirA target lock was held")
	}

	// 3. DryRun Sync and Unsync on dirA itself must remain completely lock-free.
	drySyncDone := make(chan error, 1)
	go func() {
		_, err := Sync(brain, Options{
			Scope:     ScopeProject,
			TargetDir: dirA,
			Agents:    []Agent{AgentClaude},
			DryRun:    true,
		})
		drySyncDone <- err
	}()
	select {
	case err := <-drySyncDone:
		if err != nil {
			t.Fatalf("DryRun Sync on dirA failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("DryRun Sync blocked on held target lock")
	}

	dryUnsyncDone := make(chan error, 1)
	go func() {
		_, err := Unsync(Options{
			Scope:     ScopeProject,
			TargetDir: dirA,
			Agents:    []Agent{AgentClaude},
			DryRun:    true,
		})
		dryUnsyncDone <- err
	}()
	select {
	case err := <-dryUnsyncDone:
		if err != nil {
			t.Fatalf("DryRun Unsync on dirA failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("DryRun Unsync blocked on held target lock")
	}

	// 4. Verify sync-state.json preserved dirA and dirB while removing dirC.
	state, err := config.LoadSyncState()
	if err != nil {
		t.Fatalf("LoadSyncState: %v", err)
	}
	absA, _ := filepath.Abs(dirA)
	absB, _ := filepath.Abs(dirB)
	absC, _ := filepath.Abs(dirC)
	if _, ok := state.Targets["project:"+filepath.Clean(absA)]; !ok {
		t.Errorf("sync-state.json lost dirA record")
	}
	if _, ok := state.Targets["project:"+filepath.Clean(absB)]; !ok {
		t.Errorf("sync-state.json missing dirB record")
	}
	if _, ok := state.Targets["project:"+filepath.Clean(absC)]; ok {
		t.Errorf("sync-state.json still contains unsynced dirC record")
	}

	// 5. Non-dry-run Sync via a symlink to dirA must block until unlockA is released.
	linkA := filepath.Join(t.TempDir(), "link-a")
	if symErr := os.Symlink(dirA, linkA); symErr == nil {
		symDone := make(chan error, 1)
		go func() {
			_, err := Sync(brain, Options{
				Scope:     ScopeProject,
				TargetDir: linkA,
				Agents:    []Agent{AgentClaude},
			})
			symDone <- err
		}()

		select {
		case err := <-symDone:
			t.Fatalf("Sync via symlink to dirA did not serialize with dirA lock (err=%v)", err)
		case <-time.After(50 * time.Millisecond):
		}

		unlockA()

		select {
		case err := <-symDone:
			if err != nil {
				t.Fatalf("Sync via symlink to dirA failed after unlock: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Sync via symlink to dirA did not complete after unlock")
		}
	}
}

func TestSwapDir_ConcurrentAndErrorPaths(t *testing.T) {
	t.Parallel()

	t.Run("parallel swaps across destinations", func(t *testing.T) {
		t.Parallel()
		parentDir := t.TempDir()

		const workers = 6
		const rounds = 8
		var (
			wg   sync.WaitGroup
			mu   sync.Mutex
			errs []string
		)
		recordErr := func(format string, args ...any) {
			mu.Lock()
			defer mu.Unlock()
			errs = append(errs, fmt.Sprintf(format, args...))
		}

		for w := range workers {
			wg.Add(1)
			go func(worker int) {
				defer wg.Done()
				dstDir := filepath.Join(parentDir, fmt.Sprintf("skill-%02d", worker))
				for r := range rounds {
					stageDir, err := os.MkdirTemp(parentDir, ".relic-stage-*")
					if err != nil {
						recordErr("worker %d round %d MkdirTemp: %v", worker, r, err)
						return
					}
					payload := fmt.Sprintf("worker=%d round=%d\n", worker, r)
					if err := os.WriteFile(filepath.Join(stageDir, "SKILL.md"), []byte(payload), 0o644); err != nil {
						_ = os.RemoveAll(stageDir)
						recordErr("worker %d round %d write SKILL.md: %v", worker, r, err)
						return
					}
					if err := swapDir(stageDir, dstDir); err != nil {
						_ = os.RemoveAll(stageDir)
						recordErr("worker %d round %d swapDir: %v", worker, r, err)
						return
					}
				}
			}(w)
		}
		wg.Wait()
		if len(errs) > 0 {
			t.Fatalf("parallel swapDir errors:\n%s", strings.Join(errs, "\n"))
		}

		for w := range workers {
			dstFile := filepath.Join(parentDir, fmt.Sprintf("skill-%02d", w), "SKILL.md")
			data, err := os.ReadFile(dstFile)
			if err != nil {
				t.Fatalf("read final %s: %v", dstFile, err)
			}
			want := fmt.Sprintf("worker=%d round=%d\n", w, rounds-1)
			if string(data) != want {
				t.Errorf("final %s = %q, want %q", dstFile, string(data), want)
			}
		}
		assertNoLeftoverSyncTempDirs(t, parentDir)
	})

	t.Run("missing stageDir restores original dstDir and leaves no backup", func(t *testing.T) {
		t.Parallel()
		parentDir := t.TempDir()
		dstDir := filepath.Join(parentDir, "my-skill")
		if err := os.MkdirAll(dstDir, 0o755); err != nil {
			t.Fatal(err)
		}
		origFile := filepath.Join(dstDir, "SKILL.md")
		if err := os.WriteFile(origFile, []byte("original\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		missingStage := filepath.Join(parentDir, ".relic-stage-does-not-exist")
		if err := swapDir(missingStage, dstDir); err == nil {
			t.Fatal("expected swapDir error when stageDir does not exist")
		}

		got, err := os.ReadFile(origFile)
		if err != nil || string(got) != "original\n" {
			t.Fatalf("expected dstDir to be restored, got %q err=%v", string(got), err)
		}
		assertNoLeftoverSyncTempDirs(t, parentDir)
	})

	t.Run("missing parent dir fails cleanly", func(t *testing.T) {
		t.Parallel()
		missingParent := filepath.Join(t.TempDir(), "does-not-exist")
		if err := swapDir(filepath.Join(missingParent, "stage"), filepath.Join(missingParent, "dst")); err == nil {
			t.Fatal("expected swapDir error when parent directory does not exist")
		}
	})
}

func assertNoLeftoverSyncTempDirs(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatalf("ReadDir(%q): %v", dir, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".relic-backup-") || strings.HasPrefix(name, ".relic-stage-") {
			t.Errorf("leftover temp/backup directory in %q: %s", dir, name)
		}
	}
}
