package memory

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/NCG77/relic/engine/internal/testutil"
)

func TestWriteAtomic_ConcurrentReadersAndWriters(t *testing.T) {
	t.Parallel()

	projectDir := t.TempDir()
	memDir := filepath.Join(projectDir, DirName)
	target := filepath.Join(memDir, FileName)
	seed := "# Project Memory\n\n## Goal\n\nSeed snapshot.\n"
	makeBody := func(worker, iter int) string {
		return fmt.Sprintf("# Project Memory\n\n## Goal\n\nWriter %02d iteration %03d complete snapshot.\n\n## Next Steps\n\n- Step %02d-%03d\n", worker, iter, worker, iter)
	}

	testutil.RunConcurrentAtomicWrite(t, testutil.ConcurrentWriteConfig{
		Name:       "memory writeAtomic",
		TargetPath: target,
		TempDir:    memDir,
		Seed: func() error {
			got, err := writeAtomic(projectDir, seed)
			if err != nil {
				return err
			}
			if got != target {
				return fmt.Errorf("unexpected memory path %q, want %q", got, target)
			}
			return nil
		},
		Write: func(worker, iter int) error {
			_, err := writeAtomic(projectDir, makeBody(worker, iter))
			return err
		},
		Validate: testutil.SnapshotValidator(seed, makeBody),
	})
}

func TestWriteAtomic_ErrorPathsCleanup(t *testing.T) {
	t.Parallel()

	testutil.RunParentIsRegularFileTest(t, func(blocker string) error {
		_, err := writeAtomic(blocker, "hello")
		return err
	})

	testutil.RunTargetIsDirectoryTest(t, filepath.Join(DirName, FileName), func(_ *testing.T, baseDir, _ string) error {
		_, err := writeAtomic(baseDir, "hello")
		return err
	})
}
