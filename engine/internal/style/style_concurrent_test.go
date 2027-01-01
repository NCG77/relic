package style

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/NCG77/relic/engine/internal/testutil"
)

func TestWriteStyleAtomic_ConcurrentReadersAndWriters(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "STYLE.md")
	seed := "# Personal Coding Style\n\n## General\n\n- Seed rule.\n"
	makeBody := func(worker, iter int) string {
		return fmt.Sprintf("# Personal Coding Style\n\n## General\n\n- Rule from writer %02d iteration %03d.\n", worker, iter)
	}

	testutil.RunConcurrentAtomicWrite(t, testutil.ConcurrentWriteConfig{
		Name:       "writeStyleAtomic",
		TargetPath: target,
		TempDir:    dir,
		Seed: func() error {
			return writeStyleAtomic(target, seed)
		},
		Write: func(worker, iter int) error {
			return writeStyleAtomic(target, makeBody(worker, iter))
		},
		Validate: testutil.SnapshotValidator(seed, makeBody),
	})
}

func TestWriteStyleAtomic_ErrorPathsCleanup(t *testing.T) {
	t.Parallel()

	testutil.RunParentIsRegularFileTest(t, func(blocker string) error {
		return writeStyleAtomic(filepath.Join(blocker, "STYLE.md"), "hello")
	})

	testutil.RunTargetIsDirectoryTest(t, "STYLE.md", func(_ *testing.T, _, targetDir string) error {
		return writeStyleAtomic(targetDir, "hello")
	})
}
