package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/NCG77/relic/engine/internal/testutil"
)

func TestWriteOutputFile_ConcurrentReadersAndWriters(t *testing.T) {
	t.Parallel()

	outDir := t.TempDir()
	root, err := os.OpenRoot(outDir)
	if err != nil {
		t.Fatalf("os.OpenRoot(%q): %v", outDir, err)
	}
	defer root.Close()

	const relPath = "BRAIN_FULL.md"
	seed := "# Compiled Brain\n\nSeed snapshot.\n"
	makeBody := func(worker, iter int) string {
		return fmt.Sprintf("# Compiled Brain\n\nWriter %02d iteration %03d complete bundle.\n", worker, iter)
	}

	testutil.RunConcurrentAtomicWrite(t, testutil.ConcurrentWriteConfig{
		Name:       "writeOutputFile",
		TargetPath: filepath.Join(outDir, relPath),
		TempDir:    outDir,
		Seed: func() error {
			return writeOutputFile(root, outDir, relPath, seed)
		},
		Write: func(worker, iter int) error {
			return writeOutputFile(root, outDir, relPath, makeBody(worker, iter))
		},
		Validate: testutil.SnapshotValidator(seed, makeBody),
	})
}

func TestWriteOutputFile_ErrorPathsCleanup(t *testing.T) {
	t.Parallel()

	testutil.RunTargetIsDirectoryTest(t, "as-dir", func(t *testing.T, baseDir, _ string) error {
		root, err := os.OpenRoot(baseDir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()

		return writeOutputFile(root, baseDir, "as-dir", "hello")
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
