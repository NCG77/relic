package starter

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

//go:embed all:brain
var embeddedBrain embed.FS

// CopyTo writes the embedded starter-brain files into destDir without overwriting existing files.
func CopyTo(destDir string) ([]string, error) {
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return nil, fmt.Errorf("resolve directory %q: %w", destDir, err)
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return nil, fmt.Errorf("create brain directory %q: %w", absDest, err)
	}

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
		dstPath := filepath.Join(absDest, rel)
		if _, statErr := os.Lstat(dstPath); statErr == nil {
			return nil
		}
		data, err := embeddedBrain.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dstPath, data, 0o644); err != nil {
			return err
		}
		created = append(created, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(created)
	return created, nil
}
