package config

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/NCG77/relic/engine/internal/testutil"
)

func TestWriteJSONAtomic_ConcurrentReadersAndWriters(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "config.json")

	validPayloads := make(map[string]struct{}, testutil.DefaultConcurrentWriters*testutil.DefaultConcurrentIterations+1)
	validPayloads["seed-brain"] = struct{}{}
	for w := range testutil.DefaultConcurrentWriters {
		for i := range testutil.DefaultConcurrentIterations {
			validPayloads[fmt.Sprintf("brain-w%02d-i%03d", w, i)] = struct{}{}
		}
	}

	initial := &Config{
		ActiveBrain: "seed-brain",
		Brains: map[string]BrainEntry{
			"seed-brain": {Name: "seed-brain", Source: "/tmp/seed", LocalPath: "/tmp/seed"},
		},
	}

	testutil.RunConcurrentAtomicWrite(t, testutil.ConcurrentWriteConfig{
		Name:       "writeJSONAtomic",
		TargetPath: target,
		TempDir:    dir,
		Seed: func() error {
			return writeJSONAtomic(target, initial)
		},
		Write: func(worker, iter int) error {
			name := fmt.Sprintf("brain-w%02d-i%03d", worker, iter)
			cfg := &Config{
				ActiveBrain: name,
				Brains: map[string]BrainEntry{
					name: {
						Name:      name,
						Source:    "/tmp/" + name,
						LocalPath: "/tmp/" + name,
					},
				},
			}
			return writeJSONAtomic(target, cfg)
		},
		Validate: func(data []byte) error {
			var cfg Config
			if err := json.Unmarshal(data, &cfg); err != nil {
				return fmt.Errorf("observed invalid JSON: %v\ncontent=%q", err, string(data))
			}
			if _, ok := validPayloads[cfg.ActiveBrain]; !ok {
				return fmt.Errorf("observed unexpected ActiveBrain %q", cfg.ActiveBrain)
			}
			if entry, ok := cfg.Brains[cfg.ActiveBrain]; !ok || entry.Name != cfg.ActiveBrain {
				return fmt.Errorf("observed inconsistent Brains map for %q", cfg.ActiveBrain)
			}
			return nil
		},
	})
}

func TestWriteJSONAtomic_ErrorPathsCleanup(t *testing.T) {
	t.Parallel()

	t.Run("unmarshalable value", func(t *testing.T) {
		t.Parallel()
		target := filepath.Join(t.TempDir(), "bad.json")
		if err := writeJSONAtomic(target, make(chan int)); err == nil {
			t.Fatal("expected json.MarshalIndent error for channel value")
		}
	})

	testutil.RunParentIsRegularFileTest(t, func(blocker string) error {
		return writeJSONAtomic(filepath.Join(blocker, "config.json"), &Config{})
	})

	testutil.RunTargetIsDirectoryTest(t, "existing-dir", func(_ *testing.T, _, targetDir string) error {
		return writeJSONAtomic(targetDir, &Config{ActiveBrain: "x"})
	})
}
