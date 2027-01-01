package syncer

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NCG77/relic/engine/internal/skill"
)

const (
	// DefaultWatchInterval is the default polling interval for Watch.
	DefaultWatchInterval = 500 * time.Millisecond
	// DefaultWatchDebounce is the default debounce window for coalescing multi-file edits.
	DefaultWatchDebounce = 200 * time.Millisecond
)

// WatchOptions configures continuous polling sync for a brain directory.
type WatchOptions struct {
	// BrainDir is the root directory of the brain to monitor.
	BrainDir string
	// SyncOptions are passed to Sync whenever changes settle.
	SyncOptions Options
	// PollInterval controls how often BrainDir is scanned. Defaults to DefaultWatchInterval.
	PollInterval time.Duration
	// Debounce controls how long changes must settle before reloading and syncing. Defaults to DefaultWatchDebounce.
	Debounce time.Duration
	// Reload loads and validates the brain from BrainDir. Defaults to skill.ValidateBrainDir.
	Reload func(dir string) (*skill.Brain, error)
	// OnSync is called after each successful sync triggered by a detected change.
	OnSync func(brain *skill.Brain, res *Result)
	// OnError is called when scanning, reloading, or syncing fails. If nil, errors are logged to Stderr.
	OnError func(err error)
	// Stderr receives warning logs when OnError is nil.
	Stderr io.Writer
}

type fileState struct {
	size    int64
	modTime int64
}

// Watch polls opts.BrainDir for file changes, debounces rapid edits, reloads the brain,
// and runs Sync until ctx is canceled. Reload and sync errors are reported without stopping
// the watch loop so transient mid-save errors recover on subsequent edits.
func Watch(ctx context.Context, opts WatchOptions) error {
	if strings.TrimSpace(opts.BrainDir) == "" {
		return fmt.Errorf("brain directory cannot be empty")
	}
	if opts.SyncOptions.DryRun {
		return fmt.Errorf("--watch cannot be combined with --dry-run")
	}

	absBrainDir, err := filepath.Abs(opts.BrainDir)
	if err != nil {
		return fmt.Errorf("resolve brain directory: %w", err)
	}
	absBrainDir = filepath.Clean(absBrainDir)

	info, err := os.Stat(absBrainDir)
	if err != nil {
		return fmt.Errorf("stat brain directory %q: %w", absBrainDir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("brain path %q is not a directory", absBrainDir)
	}

	pollInterval := opts.PollInterval
	if pollInterval <= 0 {
		pollInterval = DefaultWatchInterval
	}
	debounce := opts.Debounce
	if debounce <= 0 {
		debounce = DefaultWatchDebounce
	}
	reload := opts.Reload
	if reload == nil {
		reload = defaultReloadBrain
	}

	reportErr := opts.OnError
	if reportErr == nil {
		stderr := opts.Stderr
		if stderr == nil {
			stderr = io.Discard
		}
		reportErr = func(watchErr error) {
			fmt.Fprintf(stderr, "warning: watch sync error: %v\n", watchErr)
		}
	}

	if ctx.Err() != nil {
		return nil
	}

	skipFiles, skipDirs, err := buildWatchSkipPaths(absBrainDir, opts.SyncOptions)
	if err != nil {
		return err
	}

	lastSnap, err := snapshotDir(absBrainDir, skipFiles, skipDirs)
	if err != nil {
		return fmt.Errorf("initial snapshot of %q: %w", absBrainDir, err)
	}

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	var (
		pendingSnap   map[string]fileState
		debounceTimer *time.Timer
		debounceC     <-chan time.Time
	)
	stopDebounce := func() {
		if debounceTimer != nil {
			debounceTimer.Stop()
		}
		debounceC = nil
		pendingSnap = nil
	}
	defer stopDebounce()

	resetDebounce := func(snap map[string]fileState) {
		pendingSnap = snap
		if debounceTimer == nil {
			debounceTimer = time.NewTimer(debounce)
		} else {
			debounceTimer.Reset(debounce)
		}
		debounceC = debounceTimer.C
	}

	for {
		select {
		case <-ctx.Done():
			return nil

		case <-ticker.C:
			currentSnap, snapErr := snapshotDir(absBrainDir, skipFiles, skipDirs)
			if snapErr != nil {
				reportErr(fmt.Errorf("scan brain directory: %w", snapErr))
				continue
			}

			if pendingSnap != nil {
				if maps.Equal(currentSnap, lastSnap) {
					stopDebounce()
				} else if !maps.Equal(currentSnap, pendingSnap) {
					resetDebounce(currentSnap)
				}
			} else if !maps.Equal(currentSnap, lastSnap) {
				resetDebounce(currentSnap)
			}

		case <-debounceC:
			snapToCommit := pendingSnap
			debounceC = nil
			pendingSnap = nil

			brain, reloadErr := reload(absBrainDir)
			if reloadErr != nil {
				reportErr(reloadErr)
				lastSnap = snapToCommit
				continue
			}

			res, syncErr := Sync(brain, opts.SyncOptions)
			if syncErr != nil {
				reportErr(syncErr)
				lastSnap = snapToCommit
				continue
			}

			lastSnap = snapToCommit
			if opts.OnSync != nil {
				opts.OnSync(brain, res)
			}
		}
	}
}

func defaultReloadBrain(dir string) (*skill.Brain, error) {
	brain, valErrs, err := skill.ValidateBrainDir(dir)
	if err != nil {
		return nil, err
	}
	if len(valErrs) > 0 {
		msgs := make([]string, len(valErrs))
		for i, ve := range valErrs {
			msgs[i] = ve.Error()
		}
		return nil, fmt.Errorf("validation failed for %s:\n  - %s", dir, strings.Join(msgs, "\n  - "))
	}
	return brain, nil
}

// buildWatchSkipPaths returns absolute file and directory paths under synced target
// locations that should be excluded from watcher snapshots to prevent self-triggering loops
// when the sync target overlaps brainDir.
func buildWatchSkipPaths(absBrainDir string, syncOpts Options) (map[string]bool, map[string]bool, error) {
	agentsPath := filepath.Clean(filepath.Join(absBrainDir, "AGENTS.md"))
	scope, _, instrTargets, skillRoots, err := resolveTargets(syncOpts, agentsPath)
	if err != nil {
		return nil, nil, err
	}

	skipFiles := make(map[string]bool)
	skipDirs := make(map[string]bool)

	for _, target := range instrTargets {
		clean := filepath.Clean(target.path)
		if clean != agentsPath {
			skipFiles[clean] = true
		}
	}
	for _, root := range skillRoots {
		skipDirs[filepath.Clean(root)] = true
	}

	if scope == ScopeProject {
		targetDir := syncOpts.TargetDir
		if strings.TrimSpace(targetDir) == "" {
			if cwd, wdErr := os.Getwd(); wdErr == nil {
				targetDir = cwd
			}
		}
		if strings.TrimSpace(targetDir) != "" {
			if absTarget, absErr := filepath.Abs(targetDir); absErr == nil {
				absTarget = filepath.Clean(absTarget)
				skipDirs[filepath.Join(absTarget, ".cursor")] = true
				skipDirs[filepath.Join(absTarget, ".claude")] = true
				skipDirs[filepath.Join(absTarget, ".agents")] = true
				skipFiles[filepath.Join(absTarget, "CLAUDE.md")] = true
				targetAgents := filepath.Join(absTarget, "AGENTS.md")
				if targetAgents != agentsPath {
					skipFiles[targetAgents] = true
				}
			}
		}
	}

	return skipFiles, skipDirs, nil
}

func snapshotDir(root string, skipFiles, skipDirs map[string]bool) (map[string]fileState, error) {
	snap := make(map[string]fileState)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}

		cleanPath := filepath.Clean(path)
		if d.IsDir() {
			if cleanPath != root && (d.Name() == ".git" || skipDirs[cleanPath]) {
				return filepath.SkipDir
			}
			return nil
		}

		if skipFiles[cleanPath] {
			return nil
		}

		info, infoErr := d.Info()
		if infoErr != nil {
			if os.IsNotExist(infoErr) {
				return nil
			}
			return infoErr
		}

		rel, relErr := filepath.Rel(root, cleanPath)
		if relErr != nil {
			return relErr
		}
		snap[filepath.ToSlash(rel)] = fileState{
			size:    info.Size(),
			modTime: info.ModTime().UnixNano(),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return snap, nil
}
