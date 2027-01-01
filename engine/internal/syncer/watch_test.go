package syncer

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NCG77/relic/engine/internal/skill"
)

func TestWatch_DebouncesMultiFileEditsAndResyncs(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md":               "# Brain\n\nInitial rules.\n",
		"STYLE.md":                "# Style\n\n- Initial style rule.\n",
		"skills/review/SKILL.md":  "---\nname: review\ndescription: Initial review skill.\n---\n\n# Review v1\n",
	})
	projectDir := t.TempDir()

	syncOpts := Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude, AgentCodex},
	}
	if _, err := Sync(brain, syncOpts); err != nil {
		t.Fatalf("initial Sync() error: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var syncCount atomic.Int32
	syncedCh := make(chan *Result, 4)

	errCh := make(chan error, 1)
	go func() {
		errCh <- Watch(ctx, WatchOptions{
			BrainDir:     brain.Dir,
			SyncOptions:  syncOpts,
			PollInterval: 20 * time.Millisecond,
			Debounce:     80 * time.Millisecond,
			OnSync: func(_ *skill.Brain, res *Result) {
				syncCount.Add(1)
				syncedCh <- res
			},
			OnError: func(err error) {
				t.Errorf("unexpected watch error: %v", err)
			},
		})
	}()

	// Give Watch time to take its initial snapshot and enter the poll loop.
	time.Sleep(50 * time.Millisecond)

	// Edit STYLE.md and SKILL.md within the debounce window.
	writeTestFile(t, filepath.Join(brain.Dir, "STYLE.md"), "# Style\n\n- Initial style rule.\n- Debounced style update.\n")
	time.Sleep(25 * time.Millisecond)
	writeTestFile(t, filepath.Join(brain.Dir, "skills", "review", "SKILL.md"), "---\nname: review\ndescription: Updated review skill.\n---\n\n# Review v2\n")

	select {
	case <-syncedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for watch re-sync")
	}

	// Ensure no duplicate re-sync fires after settling.
	time.Sleep(150 * time.Millisecond)
	if got := syncCount.Load(); got != 1 {
		t.Fatalf("expected 1 debounced sync, got %d", got)
	}

	claudeMD, err := os.ReadFile(filepath.Join(projectDir, "CLAUDE.md"))
	if err != nil {
		t.Fatalf("read CLAUDE.md: %v", err)
	}
	if !strings.Contains(string(claudeMD), "Debounced style update.") {
		t.Fatalf("expected updated STYLE.md rule in CLAUDE.md, got:\n%s", string(claudeMD))
	}

	skillMD, err := os.ReadFile(filepath.Join(projectDir, ".claude", "skills", "review", "SKILL.md"))
	if err != nil {
		t.Fatalf("read synced SKILL.md: %v", err)
	}
	if !strings.Contains(string(skillMD), "# Review v2") {
		t.Fatalf("expected updated SKILL.md in target dir, got:\n%s", string(skillMD))
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Watch() returned error on cancel: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Watch() to exit after cancel")
	}
}

func TestWatch_RecoversFromInvalidFrontmatter(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md":              "# Brain\n",
		"skills/review/SKILL.md": "---\nname: review\ndescription: Valid skill.\n---\n\n# Review v1\n",
	})
	projectDir := t.TempDir()
	syncOpts := Options{
		Scope:     ScopeProject,
		TargetDir: projectDir,
		Agents:    []Agent{AgentClaude},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var (
		errBufMu sync.Mutex
		errBuf   bytes.Buffer
	)
	errSeenCh := make(chan error, 4)
	syncedCh := make(chan struct{}, 4)

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- Watch(ctx, WatchOptions{
			BrainDir:     brain.Dir,
			SyncOptions:  syncOpts,
			PollInterval: 20 * time.Millisecond,
			Debounce:     40 * time.Millisecond,
			OnSync: func(_ *skill.Brain, _ *Result) {
				syncedCh <- struct{}{}
			},
			OnError: func(err error) {
				errBufMu.Lock()
				errBuf.WriteString(err.Error() + "\n")
				errBufMu.Unlock()
				errSeenCh <- err
			},
		})
	}()

	time.Sleep(50 * time.Millisecond)

	// Write invalid frontmatter (missing required description).
	writeTestFile(t, filepath.Join(brain.Dir, "skills", "review", "SKILL.md"), "---\nname: review\n---\n\n# Broken\n")

	select {
	case err := <-errSeenCh:
		if !strings.Contains(err.Error(), "validation failed") {
			t.Fatalf("expected validation error, got: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for validation error callback")
	}

	// Fix frontmatter; watcher should still be running and recover cleanly.
	writeTestFile(t, filepath.Join(brain.Dir, "skills", "review", "SKILL.md"), "---\nname: review\ndescription: Recovered skill.\n---\n\n# Review Recovered\n")

	select {
	case <-syncedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for watch recovery sync")
	}

	gotSkill, err := os.ReadFile(filepath.Join(projectDir, ".claude", "skills", "review", "SKILL.md"))
	if err != nil {
		t.Fatalf("read synced SKILL.md: %v", err)
	}
	if !strings.Contains(string(gotSkill), "# Review Recovered") {
		t.Fatalf("expected recovered skill content, got:\n%s", string(gotSkill))
	}

	cancel()
	if err := <-doneCh; err != nil {
		t.Fatalf("Watch() error on cancel: %v", err)
	}
}

func TestWatch_ExcludesTargetPathsAndGitWhenOverlappingBrainDir(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brain := loadTestBrain(t, map[string]string{
		"AGENTS.md":              "# Brain\n\nInitial agents.\n",
		"STYLE.md":               "# Style\n\n- Keep it simple.\n",
		"skills/review/SKILL.md": "---\nname: review\ndescription: Review skill.\n---\n\n# Review\n",
	})

	// Sync directly into brain.Dir so target outputs overlap brain.Dir.
	syncOpts := Options{
		Scope:     ScopeProject,
		TargetDir: brain.Dir,
		Agents:    DefaultAgents,
	}
	if _, err := Sync(brain, syncOpts); err != nil {
		t.Fatalf("initial Sync() error: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var syncCount atomic.Int32
	syncedCh := make(chan struct{}, 8)

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- Watch(ctx, WatchOptions{
			BrainDir:     brain.Dir,
			SyncOptions:  syncOpts,
			PollInterval: 20 * time.Millisecond,
			Debounce:     40 * time.Millisecond,
			OnSync: func(_ *skill.Brain, _ *Result) {
				syncCount.Add(1)
				syncedCh <- struct{}{}
			},
			OnError: func(err error) {
				t.Errorf("unexpected watch error: %v", err)
			},
		})
	}()

	time.Sleep(50 * time.Millisecond)

	// Touch .git metadata — must be ignored.
	writeTestFile(t, filepath.Join(brain.Dir, ".git", "COMMIT_EDITMSG"), "style: test\n")
	time.Sleep(120 * time.Millisecond)
	if got := syncCount.Load(); got != 0 {
		t.Fatalf("expected .git writes to be ignored, got %d sync(s)", got)
	}

	// Edit AGENTS.md (source file inside brain.Dir) — must trigger exactly 1 sync and NOT self-loop.
	writeTestFile(t, filepath.Join(brain.Dir, "AGENTS.md"), "# Brain\n\nUpdated agents instructions.\n")

	select {
	case <-syncedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for AGENTS.md edit to trigger sync")
	}

	// Wait multiple poll/debounce cycles to verify synced CLAUDE.md/.claude/.cursor/.agents do not re-trigger.
	time.Sleep(200 * time.Millisecond)
	if got := syncCount.Load(); got != 1 {
		t.Fatalf("expected exactly 1 sync without self-triggering loop, got %d", got)
	}

	claudeMD, err := os.ReadFile(filepath.Join(brain.Dir, "CLAUDE.md"))
	if err != nil {
		t.Fatalf("read CLAUDE.md: %v", err)
	}
	if !strings.Contains(string(claudeMD), "Updated agents instructions.") {
		t.Fatalf("expected updated AGENTS.md content in CLAUDE.md, got:\n%s", string(claudeMD))
	}

	cancel()
	if err := <-doneCh; err != nil {
		t.Fatalf("Watch() error on cancel: %v", err)
	}
}

func TestWatch_RejectsDryRun(t *testing.T) {
	brainDir := t.TempDir()
	err := Watch(context.Background(), WatchOptions{
		BrainDir:    brainDir,
		SyncOptions: Options{DryRun: true},
	})
	if err == nil || !strings.Contains(err.Error(), "--dry-run") {
		t.Fatalf("expected error rejecting --dry-run, got: %v", err)
	}
}
