package project

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/NCG77/relic/engine/internal/testutil"
)

func TestWriteAtomic_ConcurrentReadersAndWriters(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "projects", "demo", "STATUS.md")
	seed := "# Project Status\n\n- Goal: Seed status.\n"
	makeBody := func(worker, iter int) string {
		return fmt.Sprintf("# Project Status\n\n- Goal: Writer %02d iteration %03d.\n- Marker: END-%02d-%03d\n", worker, iter, worker, iter)
	}

	testutil.RunConcurrentAtomicWrite(t, testutil.ConcurrentWriteConfig{
		Name:       "project writeAtomic",
		TargetPath: target,
		TempDir:    filepath.Dir(target),
		Seed: func() error {
			return writeAtomic(target, seed)
		},
		Write: func(worker, iter int) error {
			return writeAtomic(target, makeBody(worker, iter))
		},
		Validate: testutil.SnapshotValidator(seed, makeBody),
	})
}

func TestWriteAtomic_ErrorPathsCleanup(t *testing.T) {
	t.Parallel()

	testutil.RunParentIsRegularFileTest(t, func(blocker string) error {
		return writeAtomic(filepath.Join(blocker, "STATUS.md"), "hello")
	})

	testutil.RunTargetIsDirectoryTest(t, "STATUS.md", func(_ *testing.T, _, targetDir string) error {
		return writeAtomic(targetDir, "hello")
	})
}
