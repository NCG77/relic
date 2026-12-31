package fsutil

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWriteFileAtomic_CreatesDirectoriesAndPermissions(t *testing.T) {
	tests := []struct {
		name       string
		dirPerm    os.FileMode
		filePerm   os.FileMode
		tmpPattern string
	}{
		{
			name:       "restrictive permissions",
			dirPerm:    0o700,
			filePerm:   0o600,
			tmpPattern: ".restrictive-*.tmp",
		},
		{
			name:       "standard permissions",
			dirPerm:    0o755,
			filePerm:   0o644,
			tmpPattern: ".standard-*.tmp",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			nestedDir := filepath.Join(root, "a", "b")
			target := filepath.Join(nestedDir, "file.txt")
			want := []byte("hello atomic world\n")

			if err := WriteFileAtomic(target, want, tc.dirPerm, tc.filePerm, tc.tmpPattern); err != nil {
				t.Fatalf("WriteFileAtomic returned error: %v", err)
			}

			got, err := os.ReadFile(target)
			if err != nil {
				t.Fatalf("ReadFile(%q): %v", target, err)
			}
			if string(got) != string(want) {
				t.Fatalf("content mismatch: got %q, want %q", got, want)
			}

			if runtime.GOOS != "windows" {
				dirInfo, err := os.Stat(nestedDir)
				if err != nil {
					t.Fatalf("Stat(%q): %v", nestedDir, err)
				}
				if dirInfo.Mode().Perm() != tc.dirPerm {
					t.Errorf("dir perm = %04o, want %04o", dirInfo.Mode().Perm(), tc.dirPerm)
				}

				fileInfo, err := os.Stat(target)
				if err != nil {
					t.Fatalf("Stat(%q): %v", target, err)
				}
				if fileInfo.Mode().Perm() != tc.filePerm {
					t.Errorf("file perm = %04o, want %04o", fileInfo.Mode().Perm(), tc.filePerm)
				}
			}

			entries, err := os.ReadDir(nestedDir)
			if err != nil {
				t.Fatalf("ReadDir(%q): %v", nestedDir, err)
			}
			if len(entries) != 1 || entries[0].Name() != "file.txt" {
				t.Fatalf("unexpected directory entries after write: %v", entries)
			}
		})
	}
}

func TestWriteFileAtomic_ReplacesExistingFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "config.json")

	if err := WriteFileAtomic(target, []byte("initial content"), 0o700, 0o600, ".relic-*.tmp"); err != nil {
		t.Fatalf("initial write failed: %v", err)
	}

	replacement := []byte("updated content")
	if err := WriteFileAtomic(target, replacement, 0o700, 0o644, ".relic-*.tmp"); err != nil {
		t.Fatalf("replacement write failed: %v", err)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile(%q): %v", target, err)
	}
	if string(got) != string(replacement) {
		t.Fatalf("content mismatch: got %q, want %q", got, replacement)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(target)
		if err != nil {
			t.Fatalf("Stat(%q): %v", target, err)
		}
		if info.Mode().Perm() != 0o644 {
			t.Errorf("file perm = %04o, want 0644", info.Mode().Perm())
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", dir, err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.json" {
		t.Fatalf("expected only target file in dir, got %v", entries)
	}
}

func TestWriteFileAtomic_CleansUpTempFileOnRenameFailure(t *testing.T) {
	dir := t.TempDir()
	// Create a non-empty directory at target path so os.Rename fails on all platforms.
	target := filepath.Join(dir, "occupied")
	if err := os.MkdirAll(filepath.Join(target, "child"), 0o755); err != nil {
		t.Fatalf("setup target dir: %v", err)
	}

	err := WriteFileAtomic(target, []byte("should fail"), 0o755, 0o644, ".cleanup-*.tmp")
	if err == nil {
		t.Fatalf("expected WriteFileAtomic to fail when target is a non-empty directory")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".cleanup-") {
			t.Fatalf("temp file %q was not cleaned up after rename failure", entry.Name())
		}
	}
}

func TestWriteFileAtomic_FailsWhenParentIsFile(t *testing.T) {
	dir := t.TempDir()
	blockingFile := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(blockingFile, []byte("x"), 0o644); err != nil {
		t.Fatalf("setup blocking file: %v", err)
	}

	target := filepath.Join(blockingFile, "child.txt")
	if err := WriteFileAtomic(target, []byte("data"), 0o755, 0o644, ".test-*.tmp"); err == nil {
		t.Fatalf("expected WriteFileAtomic to fail when parent path is a regular file")
	}
}
