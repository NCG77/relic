package compiler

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

func TestWriteOutputFile_ConcurrentReadersAndWriters(t *testing.T) {
	t.Parallel()

	outDir := t.TempDir()
	root, err := os.OpenRoot(outDir)
	if err != nil {
		t.Fatalf("os.OpenRoot(%q): %v", outDir, err)
	}
	defer root.Close()

	const (
		relPath    = "BRAIN_FULL.md"
		writers    = 6
		readers    = 6
		iterations = 25
	)

	validSnapshots := make(map[string]struct{}, writers*iterations+1)
	seedContent := "# Compiled Brain\n\nSeed snapshot.\n"
	validSnapshots[seedContent] = struct{}{}
	if err := writeOutputFile(root, outDir, relPath, seedContent); err != nil {
		t.Fatalf("initial writeOutputFile error: %v", err)
	}

	for w := range writers {
		for i := range iterations {
			body := fmt.Sprintf("# Compiled Brain\n\nWriter %02d iteration %03d complete bundle.\n", w, i)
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

	fullPath := filepath.Join(outDir, relPath)

	for w := range writers {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			defer writersActive.Add(-1)
			for i := range iterations {
				body := fmt.Sprintf("# Compiled Brain\n\nWriter %02d iteration %03d complete bundle.\n", worker, i)
				if err := writeOutputFile(root, outDir, relPath, body); err != nil {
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
				data, err := os.ReadFile(fullPath)
				if err != nil {
					if runtime.GOOS == "windows" {
						continue
					}
					recordErr("reader %d read error: %v", reader, err)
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
		t.Fatalf("concurrent writeOutputFile failures:\n%s", strings.Join(errs, "\n"))
	}
	if writeSuccess.Load() == 0 {
		t.Fatal("expected at least one successful write")
	}

	finalData, err := os.ReadFile(fullPath)
	if err != nil {
		t.Fatalf("read final %s: %v", relPath, err)
	}
	if _, ok := validSnapshots[string(finalData)]; !ok {
		t.Fatalf("final %s has invalid content: %q", relPath, string(finalData))
	}

	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", outDir, err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("leftover temp file found: %s", entry.Name())
		}
	}
}

func TestWriteOutputFile_ErrorPathsCleanup(t *testing.T) {
	t.Parallel()

	t.Run("target is directory", func(t *testing.T) {
		t.Parallel()
		outDir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(outDir, "as-dir"), 0o755); err != nil {
			t.Fatal(err)
		}
		root, err := os.OpenRoot(outDir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()

		if err := writeOutputFile(root, outDir, "as-dir", "hello"); err == nil {
			t.Fatal("expected error when target is a directory")
		}
	})

	t.Run("missing parent subdirectory fails cleanly", func(t *testing.T) {
		t.Parallel()
		outDir := t.TempDir()
		root, err := os.OpenRoot(outDir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()

		if err := writeOutputFile(root, outDir, filepath.Join("missing-sub", "out.md"), "hello"); err == nil {
			t.Fatal("expected error when parent subdirectory does not exist")
		}
	})
}
