package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestWriteJSONAtomic_ConcurrentReadersAndWriters(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "config.json")

	const (
		writers    = 6
		readers    = 6
		iterations = 25
	)

	validPayloads := make(map[string]struct{}, writers*iterations)
	for w := range writers {
		for i := range iterations {
			name := fmt.Sprintf("brain-w%02d-i%03d", w, i)
			validPayloads[name] = struct{}{}
		}
	}

	// Seed initial file so readers can observe valid content immediately.
	initial := &Config{
		ActiveBrain: "seed-brain",
		Brains: map[string]BrainEntry{
			"seed-brain": {Name: "seed-brain", Source: "/tmp/seed", LocalPath: "/tmp/seed"},
		},
	}
	validPayloads["seed-brain"] = struct{}{}
	if err := writeJSONAtomic(target, initial); err != nil {
		t.Fatalf("initial writeJSONAtomic error: %v", err)
	}

	var (
		wg            sync.WaitGroup
		mu            sync.Mutex
		errs          []string
		writeSuccess  atomic.Int64
		writersActive atomic.Int32
	)
	writersActive.Store(writers)

	recordErr := func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		errs = append(errs, fmt.Sprintf(format, args...))
	}

	for w := range writers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			defer writersActive.Add(-1)
			for i := range iterations {
				name := fmt.Sprintf("brain-w%02d-i%03d", worker, i)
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
				if err := writeJSONAtomic(target, cfg); err != nil {
					if runtime.GOOS != "windows" {
						recordErr("writer %d iter %d: %v", worker, i, err)
					}
					continue
				}
				writeSuccess.Add(1)
			}
		}(w)
	}

	for r := range readers {
		wg.Add(1)
		go func(reader int) {
			defer wg.Done()
			for i := 0; i < iterations*3 || writersActive.Load() > 0; i++ {
				data, err := os.ReadFile(target)
				if err != nil {
					if runtime.GOOS == "windows" {
						continue
					}
					recordErr("reader %d read error: %v", reader, err)
					return
				}
				var cfg Config
				if err := json.Unmarshal(data, &cfg); err != nil {
					recordErr("reader %d observed invalid JSON: %v\ncontent=%q", reader, err, string(data))
					return
				}
				if _, ok := validPayloads[cfg.ActiveBrain]; !ok {
					recordErr("reader %d observed unexpected ActiveBrain %q", reader, cfg.ActiveBrain)
					return
				}
				if entry, ok := cfg.Brains[cfg.ActiveBrain]; !ok || entry.Name != cfg.ActiveBrain {
					recordErr("reader %d observed inconsistent Brains map for %q", reader, cfg.ActiveBrain)
					return
				}
				if i > 1000 {
					break
				}
			}
		}(r)
	}

	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("concurrent writeJSONAtomic failures:\n%s", strings.Join(errs, "\n"))
	}
	if writeSuccess.Load() == 0 {
		t.Fatal("expected at least one successful write")
	}

	// Verify final file is valid JSON and no temp files remain.
	finalData, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read final config.json: %v", err)
	}
	var finalCfg Config
	if err := json.Unmarshal(finalData, &finalCfg); err != nil {
		t.Fatalf("final config.json invalid: %v", err)
	}
	if _, ok := validPayloads[finalCfg.ActiveBrain]; !ok {
		t.Fatalf("final config.json has unexpected ActiveBrain %q", finalCfg.ActiveBrain)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("leftover temp file found: %s", entry.Name())
		}
	}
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

	t.Run("parent path is regular file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		blocker := filepath.Join(dir, "blocker")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := writeJSONAtomic(filepath.Join(blocker, "config.json"), &Config{}); err == nil {
			t.Fatal("expected MkdirAll error when parent is a file")
		}
	})

	t.Run("target is directory cleans up temp file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		targetDir := filepath.Join(dir, "existing-dir")
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := writeJSONAtomic(targetDir, &Config{ActiveBrain: "x"}); err == nil {
			t.Fatal("expected Rename error when target is a directory")
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".tmp") {
				t.Errorf("leftover temp file after failed rename: %s", e.Name())
			}
		}
	})
}
