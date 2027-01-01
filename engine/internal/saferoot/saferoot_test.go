package saferoot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
}

func chdirTemp(t *testing.T) string {
	t.Helper()
	workDir := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(workDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	return workDir
}

func TestOpen_RelativePaths(t *testing.T) {
	t.Run("current directory", func(t *testing.T) {
		workDir := chdirTemp(t)

		root, absPath, err := Open(".")
		if err != nil {
			t.Fatalf("Open(.) error: %v", err)
		}
		defer root.Close()

		wantAbs, err := filepath.Abs(workDir)
		if err != nil {
			t.Fatal(err)
		}
		if evalGot, evalWant := evalPath(t, absPath), evalPath(t, wantAbs); evalGot != evalWant {
			t.Fatalf("absPath = %q, want %q", evalGot, evalWant)
		}
	})

	t.Run("nested missing relative directory", func(t *testing.T) {
		workDir := chdirTemp(t)
		rel := filepath.Join("a", "b", "c")

		root, absPath, err := Open(rel)
		if err != nil {
			t.Fatalf("Open(%q) error: %v", rel, err)
		}
		defer root.Close()

		wantAbs := filepath.Join(workDir, "a", "b", "c")
		if evalGot, evalWant := evalPath(t, absPath), evalPath(t, wantAbs); evalGot != evalWant {
			t.Fatalf("absPath = %q, want %q", evalGot, evalWant)
		}
		info, err := os.Stat(absPath)
		if err != nil {
			t.Fatalf("stat %q: %v", absPath, err)
		}
		if !info.IsDir() {
			t.Fatalf("expected %q to be a directory", absPath)
		}
	})
}

func TestOpen_AbsolutePaths(t *testing.T) {
	t.Run("nested missing absolute directory", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "nested", "deep", "root")

		root, absPath, err := Open(target)
		if err != nil {
			t.Fatalf("Open(%q) error: %v", target, err)
		}
		defer root.Close()

		if absPath != filepath.Clean(target) {
			t.Fatalf("absPath = %q, want %q", absPath, filepath.Clean(target))
		}
		info, err := os.Stat(target)
		if err != nil {
			t.Fatalf("stat %q: %v", target, err)
		}
		if !info.IsDir() {
			t.Fatalf("expected %q to be a directory", target)
		}
	})

	t.Run("existing absolute directory", func(t *testing.T) {
		target := t.TempDir()

		root, absPath, err := Open(target)
		if err != nil {
			t.Fatalf("Open(%q) error: %v", target, err)
		}
		defer root.Close()

		if absPath != filepath.Clean(target) {
			t.Fatalf("absPath = %q, want %q", absPath, filepath.Clean(target))
		}
	})
}

func TestOpen_RejectsSymlinksAndNonDirectories(t *testing.T) {
	t.Run("symlinked root", func(t *testing.T) {
		outside := t.TempDir()
		link := filepath.Join(t.TempDir(), "root-link")
		symlinkOrSkip(t, outside, link)

		for _, arg := range []string{link, link + string(os.PathSeparator)} {
			root, _, err := Open(arg)
			if err == nil || !strings.Contains(err.Error(), "symlink") {
				if root != nil {
					_ = root.Close()
				}
				t.Fatalf("Open(%q) error = %v, want symlink error", arg, err)
			}
		}
	})

	t.Run("dangling symlink root", func(t *testing.T) {
		danglingTarget := filepath.Join(t.TempDir(), "does-not-exist")
		link := filepath.Join(t.TempDir(), "dangling-link")
		symlinkOrSkip(t, danglingTarget, link)

		root, _, err := Open(link)
		if err == nil || !strings.Contains(err.Error(), "symlink") {
			if root != nil {
				_ = root.Close()
			}
			t.Fatalf("Open(%q) error = %v, want symlink error", link, err)
		}
		if _, statErr := os.Stat(danglingTarget); !os.IsNotExist(statErr) {
			t.Fatalf("expected dangling target not to be created, stat err = %v", statErr)
		}
	})

	t.Run("intermediate symlink in relative path", func(t *testing.T) {
		outside := t.TempDir()
		workDir := chdirTemp(t)
		symlinkOrSkip(t, outside, filepath.Join(workDir, "nested"))

		root, _, err := Open(filepath.Join("nested", "sub", "out"))
		if err == nil || !strings.Contains(err.Error(), "symlink") {
			if root != nil {
				_ = root.Close()
			}
			t.Fatalf("Open() error = %v, want symlink error", err)
		}
		if _, statErr := os.Stat(filepath.Join(outside, "sub")); !os.IsNotExist(statErr) {
			t.Fatalf("expected outside/sub not to be created, stat err = %v", statErr)
		}
	})

	t.Run("intermediate symlink in absolute path", func(t *testing.T) {
		outside := t.TempDir()
		workDir := t.TempDir()
		symlinkOrSkip(t, outside, filepath.Join(workDir, "nested"))

		root, _, err := Open(filepath.Join(workDir, "nested", "sub", "out"))
		if err == nil || !strings.Contains(err.Error(), "symlink") {
			if root != nil {
				_ = root.Close()
			}
			t.Fatalf("Open() error = %v, want symlink error", err)
		}
		if _, statErr := os.Stat(filepath.Join(outside, "sub")); !os.IsNotExist(statErr) {
			t.Fatalf("expected outside/sub not to be created, stat err = %v", statErr)
		}
	})

	t.Run("blocking regular file at absolute root", func(t *testing.T) {
		blockingFile := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(blockingFile, []byte("file"), 0o644); err != nil {
			t.Fatal(err)
		}

		root, _, err := Open(blockingFile)
		if err == nil || !strings.Contains(err.Error(), "not a directory") {
			if root != nil {
				_ = root.Close()
			}
			t.Fatalf("Open(%q) error = %v, want not a directory error", blockingFile, err)
		}
	})

	t.Run("blocking regular file at relative intermediate path", func(t *testing.T) {
		workDir := chdirTemp(t)
		blockingFile := filepath.Join(workDir, "blocker")
		if err := os.WriteFile(blockingFile, []byte("file"), 0o644); err != nil {
			t.Fatal(err)
		}

		root, _, err := Open(filepath.Join("blocker", "sub"))
		if err == nil || !strings.Contains(err.Error(), "not a directory") {
			if root != nil {
				_ = root.Close()
			}
			t.Fatalf("Open() error = %v, want not a directory error", err)
		}
	})
}

func TestEnsureDir(t *testing.T) {
	t.Run("noop for dot and empty", func(t *testing.T) {
		root, absDir, err := Open(t.TempDir())
		if err != nil {
			t.Fatalf("Open() error: %v", err)
		}
		defer root.Close()

		for _, rel := range []string{"", "."} {
			if err := EnsureDir(root, absDir, rel); err != nil {
				t.Fatalf("EnsureDir(%q) error = %v, want nil", rel, err)
			}
		}
	})

	t.Run("creates nested subdirectories", func(t *testing.T) {
		root, absDir, err := Open(t.TempDir())
		if err != nil {
			t.Fatalf("Open() error: %v", err)
		}
		defer root.Close()

		rel := filepath.Join("skills", "demo", "references")
		if err := EnsureDir(root, absDir, rel); err != nil {
			t.Fatalf("EnsureDir(%q) error: %v", rel, err)
		}
		info, err := os.Stat(filepath.Join(absDir, rel))
		if err != nil {
			t.Fatalf("stat nested dir: %v", err)
		}
		if !info.IsDir() {
			t.Fatalf("expected nested path to be a directory")
		}

		// Calling EnsureDir again on existing nested directories succeeds.
		if err := EnsureDir(root, absDir, rel); err != nil {
			t.Fatalf("second EnsureDir(%q) error: %v", rel, err)
		}
	})

	t.Run("rejects symlinked subdirectory", func(t *testing.T) {
		outside := t.TempDir()
		baseDir := filepath.Join(t.TempDir(), "root")
		symlinkOrSkip(t, outside, filepath.Join(baseDir, "skills"))

		root, absDir, err := Open(baseDir)
		if err != nil {
			t.Fatalf("Open() error: %v", err)
		}
		defer root.Close()

		err = EnsureDir(root, absDir, filepath.Join("skills", "demo"))
		if err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("EnsureDir() error = %v, want symlink error", err)
		}
		if _, statErr := os.Stat(filepath.Join(outside, "demo")); !os.IsNotExist(statErr) {
			t.Fatalf("expected outside/demo not to be created, stat err = %v", statErr)
		}
	})

	t.Run("rejects blocking regular file in subdirectory path", func(t *testing.T) {
		baseDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(baseDir, "skills"), []byte("file"), 0o644); err != nil {
			t.Fatal(err)
		}

		root, absDir, err := Open(baseDir)
		if err != nil {
			t.Fatalf("Open() error: %v", err)
		}
		defer root.Close()

		err = EnsureDir(root, absDir, filepath.Join("skills", "demo"))
		if err == nil || !strings.Contains(err.Error(), "not a directory") {
			t.Fatalf("EnsureDir() error = %v, want not a directory error", err)
		}
	})
}

func evalPath(t *testing.T, p string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return filepath.Clean(p)
	}
	return resolved
}
