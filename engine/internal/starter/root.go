package starter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// OpenSafeRoot validates and creates destDir without following symlinks, then opens an os.Root
// confined to destDir and returns the root handle along with the absolute destination path.
func OpenSafeRoot(destDir string) (*os.Root, string, error) {
	clean := filepath.Clean(destDir)
	if err := ensureSafeDir(clean); err != nil {
		return nil, "", fmt.Errorf("create brain directory %q: %w", destDir, err)
	}
	absDest, err := filepath.Abs(clean)
	if err != nil {
		return nil, "", fmt.Errorf("resolve directory %q: %w", destDir, err)
	}
	root, err := os.OpenRoot(clean)
	if err != nil {
		return nil, "", fmt.Errorf("open brain directory %q: %w", absDest, err)
	}
	return root, absDest, nil
}

// EnsureDirInRoot creates each relative directory segment inside root using Lstat and Mkdir,
// rejecting any symlinked or non-directory component.
func EnsureDirInRoot(root *os.Root, destDir, relDir string) error {
	clean := filepath.Clean(relDir)
	if clean == "." || clean == "" {
		return nil
	}

	parts := strings.Split(filepath.ToSlash(clean), "/")
	var cur string
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = filepath.Join(cur, part)
		}
		fullPath := filepath.Join(destDir, cur)
		info, err := root.Lstat(cur)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing to write through symlinked directory %q", fullPath)
			}
			if !info.IsDir() {
				return fmt.Errorf("%q is not a directory", fullPath)
			}
			continue
		}
		if !os.IsNotExist(err) {
			return fmt.Errorf("stat %q: %w", fullPath, err)
		}
		if err := root.Mkdir(cur, 0o755); err != nil {
			return fmt.Errorf("create directory %q: %w", fullPath, err)
		}
	}
	return nil
}

func ensureSafeDir(clean string) error {
	if !filepath.IsAbs(clean) {
		return ensureSafeRelativeDir(clean)
	}
	return ensureSafeAbsoluteDir(clean)
}

func ensureSafeRelativeDir(clean string) error {
	if clean == "." {
		return nil
	}
	parts := strings.Split(clean, string(os.PathSeparator))
	var cur string
	for _, part := range parts {
		if part == "" {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = filepath.Join(cur, part)
		}
		if part == "." || part == ".." {
			continue
		}
		info, err := os.Lstat(cur)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing to use symlinked directory %q", cur)
			}
			if !info.IsDir() {
				return fmt.Errorf("%q is not a directory", cur)
			}
			continue
		}
		if !os.IsNotExist(err) {
			return fmt.Errorf("stat %q: %w", cur, err)
		}
		if err := os.Mkdir(cur, 0o755); err != nil {
			return err
		}
	}
	return nil
}

func ensureSafeAbsoluteDir(clean string) error {
	var missing []string
	cur := clean
	for {
		info, err := os.Lstat(cur)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing to use symlinked directory %q", cur)
			}
			if !info.IsDir() {
				return fmt.Errorf("%q is not a directory", cur)
			}
			break
		}
		if !os.IsNotExist(err) {
			return fmt.Errorf("stat %q: %w", cur, err)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return fmt.Errorf("stat %q: %w", cur, err)
		}
		missing = append(missing, cur)
		cur = parent
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := os.Mkdir(missing[i], 0o755); err != nil {
			return err
		}
	}
	return nil
}
