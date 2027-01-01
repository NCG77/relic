package starter

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/NCG77/relic/engine/internal/saferoot"
)

//go:embed all:brain
var embeddedBrain embed.FS

// CopyTo writes the embedded starter-brain files into destDir without overwriting existing files.
func CopyTo(destDir string) ([]string, error) {
	destRoot, absDest, err := saferoot.Open(destDir)
	if err != nil {
		return nil, err
	}
	defer destRoot.Close()

	var created []string
	err = fs.WalkDir(embeddedBrain, "brain", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel("brain", filepath.FromSlash(path))
		if err != nil {
			return err
		}
		if err := saferoot.EnsureDir(destRoot, absDest, filepath.Dir(rel)); err != nil {
			return err
		}
		info, statErr := destRoot.Lstat(rel)
		if statErr == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing to write through symlink %q", filepath.Join(absDest, rel))
			}
			return nil
		}
		if !os.IsNotExist(statErr) {
			return fmt.Errorf("stat %q: %w", filepath.Join(absDest, rel), statErr)
		}
		data, err := embeddedBrain.ReadFile(path)
		if err != nil {
			return err
		}
		f, err := destRoot.OpenFile(rel, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		if _, err := f.Write(data); err != nil {
			_ = f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		created = append(created, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(created)
	return created, nil
}
