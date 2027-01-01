package starter_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/skill"
	"github.com/NCG77/relic/engine/internal/starter"
)

func TestCopyTo_ProducesValidBrain(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "my-brain")
	created, err := starter.CopyTo(dest)
	if err != nil {
		t.Fatalf("CopyTo() error: %v", err)
	}
	if len(created) == 0 {
		t.Fatal("expected embedded files to be created")
	}

	brain, valErrs, err := skill.ValidateBrainDir(dest)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("embedded starter-brain failed validation: err=%v valErrs=%v", err, valErrs)
	}
	if len(brain.Skills) != 3 {
		t.Fatalf("expected 3 skills, got %d", len(brain.Skills))
	}

	// Second call must not overwrite existing files.
	createdAgain, err := starter.CopyTo(dest)
	if err != nil {
		t.Fatalf("second CopyTo() error: %v", err)
	}
	if len(createdAgain) != 0 {
		t.Fatalf("expected no files overwritten on second CopyTo, got %v", createdAgain)
	}
}

func TestEmbeddedMatchesRootStarterBrain(t *testing.T) {
	rootStarter := filepath.Clean(filepath.Join("..", "..", "..", "starter-brain"))
	if _, err := os.Stat(rootStarter); os.IsNotExist(err) {
		t.Skip("root starter-brain not present")
	}

	dest := t.TempDir()
	created, err := starter.CopyTo(dest)
	if err != nil {
		t.Fatalf("CopyTo() error: %v", err)
	}

	for _, rel := range created {
		want, err := os.ReadFile(filepath.Join(rootStarter, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read root starter-brain/%s: %v", rel, err)
		}
		got, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read embedded/%s: %v", rel, err)
		}
		if string(got) != string(want) {
			t.Errorf("embedded %s drifted from starter-brain/%s", rel, rel)
		}
	}
}

func TestCopyTo_RejectsDestinationSymlinks(t *testing.T) {
	symlinkOrSkip := func(t *testing.T, target, link string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
	}

	assertNoFiles := func(t *testing.T, dir string) {
		t.Helper()
		var files []string
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !d.IsDir() {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %q: %v", dir, err)
		}
		if len(files) != 0 {
			t.Fatalf("expected zero files in %q, found %v", dir, files)
		}
	}

	t.Run("symlinked destDir", func(t *testing.T) {
		outsideDir := t.TempDir()
		destLink := filepath.Join(t.TempDir(), "brain-link")
		symlinkOrSkip(t, outsideDir, destLink)

		for _, arg := range []string{destLink, destLink + string(os.PathSeparator)} {
			if _, err := starter.CopyTo(arg); err == nil || !strings.Contains(err.Error(), "symlink") {
				t.Fatalf("CopyTo(%q) error = %v, want symlink error", arg, err)
			}
		}
		assertNoFiles(t, outsideDir)
	})

	t.Run("dangling symlink destDir", func(t *testing.T) {
		danglingTarget := filepath.Join(t.TempDir(), "does-not-exist")
		destLink := filepath.Join(t.TempDir(), "brain-link")
		symlinkOrSkip(t, danglingTarget, destLink)

		if _, err := starter.CopyTo(destLink); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("CopyTo() error = %v, want symlink error", err)
		}
		if _, err := os.Stat(danglingTarget); !os.IsNotExist(err) {
			t.Fatalf("expected dangling target not to be created, stat err = %v", err)
		}
	})

	t.Run("symlinked intermediate dir in relative destDir", func(t *testing.T) {
		outsideDir := t.TempDir()
		workDir := t.TempDir()
		symlinkOrSkip(t, outsideDir, filepath.Join(workDir, "nested"))

		origWD, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(workDir); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chdir(origWD) })

		if _, err := starter.CopyTo(filepath.Join("nested", "sub", "brain")); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("CopyTo() error = %v, want symlink error", err)
		}
		assertNoFiles(t, outsideDir)
	})

	t.Run("symlinked skills directory", func(t *testing.T) {
		outsideDir := t.TempDir()
		destDir := filepath.Join(t.TempDir(), "target")
		symlinkOrSkip(t, outsideDir, filepath.Join(destDir, "skills"))

		if _, err := starter.CopyTo(destDir); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("CopyTo() error = %v, want symlink error", err)
		}
		assertNoFiles(t, outsideDir)
	})

	t.Run("symlinked skills subdir", func(t *testing.T) {
		outsideDir := t.TempDir()
		destDir := filepath.Join(t.TempDir(), "target")
		symlinkOrSkip(t, outsideDir, filepath.Join(destDir, "skills", "change-summary"))

		if _, err := starter.CopyTo(destDir); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("CopyTo() error = %v, want symlink error", err)
		}
		assertNoFiles(t, outsideDir)
	})

	t.Run("symlinked destination file", func(t *testing.T) {
		outsideFile := filepath.Join(t.TempDir(), "canary.md")
		if err := os.WriteFile(outsideFile, []byte("CANARY\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		destDir := filepath.Join(t.TempDir(), "target")
		symlinkOrSkip(t, outsideFile, filepath.Join(destDir, "AGENTS.md"))

		if _, err := starter.CopyTo(destDir); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("CopyTo() error = %v, want symlink error", err)
		}
		got, err := os.ReadFile(outsideFile)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "CANARY\n" {
			t.Fatalf("canary modified: got %q", string(got))
		}
	})

	t.Run("non-directory blocking skills directory", func(t *testing.T) {
		destDir := filepath.Join(t.TempDir(), "target")
		if err := os.MkdirAll(destDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(destDir, "skills"), []byte("not a dir"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := starter.CopyTo(destDir); err == nil || !strings.Contains(err.Error(), "not a directory") {
			t.Fatalf("CopyTo() error = %v, want not a directory error", err)
		}
	})
}
