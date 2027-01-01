package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestWriteAtomic_ConcurrentReadersAndWriters(t *testing.T) {
	t.Parallel()

	projectDir := t.TempDir()
	const (
		writers    = 6
		readers    = 6
		iterations = 25
	)

	validSnapshots := make(map[string]struct{}, writers*iterations+1)
	seedContent := "# Project Memory\n\n## Goal\n\nSeed snapshot.\n"
	validSnapshots[seedContent] = struct{}{}
	target, err := writeAtomic(projectDir, seedContent)
	if err != nil {
		t.Fatalf("initial writeAtomic error: %v", err)
	}

	for w := range writers {
		for i := range iterations {
			body := fmt.Sprintf("# Project Memory\n\n## Goal\n\nWriter %02d iteration %03d complete snapshot.\n\n## Next Steps\n\n- Step %02d-%03d\n", w, i, w, i)
			validSnapshots[body] = struct{}{}
		}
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
				body := fmt.Sprintf("# Project Memory\n\n## Goal\n\nWriter %02d iteration %03d complete snapshot.\n\n## Next Steps\n\n- Step %02d-%03d\n", worker, i, worker, i)
				if _, writeErr := writeAtomic(projectDir, body); writeErr != nil {
					if runtime.GOOS != "windows" {
						recordErr("writer %d iter %d: %v", worker, i, writeErr)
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
				data, readErr := os.ReadFile(target)
				if readErr != nil {
					if runtime.GOOS == "windows" {
						continue
					}
					recordErr("reader %d read error: %v", reader, readErr)
					return
				}
				if _, ok := validSnapshots[string(data)]; !ok {
					recordErr("reader %d observed partial or corrupted content: %q", reader, string(data))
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
		t.Fatalf("concurrent memory writeAtomic failures:\n%s", strings.Join(errs, "\n"))
	}
	if writeSuccess.Load() == 0 {
		t.Fatal("expected at least one successful write")
	}

	finalData, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read final memory.md: %v", err)
	}
	if _, ok := validSnapshots[string(finalData)]; !ok {
		t.Fatalf("final memory.md has invalid content: %q", string(finalData))
	}

	memDir := filepath.Join(projectDir, DirName)
	entries, err := os.ReadDir(memDir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", memDir, err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("leftover temp file found: %s", entry.Name())
		}
	}
}

func TestWriteAtomic_ErrorPathsCleanup(t *testing.T) {
	t.Parallel()

	t.Run("parent path is regular file", func(t *testing.T) {
		t.Parallel()
		blocker := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := writeAtomic(blocker, "hello"); err == nil {
			t.Fatal("expected MkdirAll error when projectDir is a file")
		}
	})

	t.Run("target memory.md is directory cleans up temp file", func(t *testing.T) {
		t.Parallel()
		projectDir := t.TempDir()
		memDir := filepath.Join(projectDir, DirName)
		targetDir := filepath.Join(memDir, FileName)
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := writeAtomic(projectDir, "hello"); err == nil {
			t.Fatal("expected Rename error when memory.md is a directory")
		}
		entries, err := os.ReadDir(memDir)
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
