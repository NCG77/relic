package memory

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/testutil"
)

func TestSaveReadAppendClearAndGitExclude(t *testing.T) {
	dir := t.TempDir()
	initGit(t, dir)

	if _, exists, err := Read(dir); err != nil || exists {
		t.Fatalf("expected empty memory initially, exists=%v err=%v", exists, err)
	}

	path, err := Save(dir, Entry{
		Goal:      "Finish OAuth refresh token flow",
		Decisions: []string{"Store refresh tokens in HttpOnly cookies"},
		Completed: []string{"Added token rotation endpoint"},
		NextSteps: []string{"Wire frontend retry interceptor"},
		Blockers:  []string{"Waiting on staging client ID"},
		Agent:     "antigravity",
	})
	if err != nil {
		t.Fatalf("Save error: %v", err)
	}
	if filepath.Clean(path) != filepath.Clean(Path(dir)) {
		t.Fatalf("unexpected path %q", path)
	}

	if _, err := EnsureGitExclude(dir); err != nil {
		t.Fatalf("EnsureGitExclude error: %v", err)
	}
	excludeData, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(excludeData), ".relic/memory.md") {
		t.Fatalf("expected .relic/memory.md in .git/info/exclude, got:\n%s", string(excludeData))
	}

	if _, err := AppendNote(dir, "next", "Run integration test suite", "claude"); err != nil {
		t.Fatalf("AppendNote error: %v", err)
	}
	got, exists, err := Read(dir)
	if err != nil || !exists {
		t.Fatalf("Read error: exists=%v err=%v", exists, err)
	}
	for _, want := range []string{
		"Finish OAuth refresh token flow",
		"Store refresh tokens in HttpOnly cookies",
		"Run integration test suite",
		"Agent: claude",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in memory:\n%s", want, got)
		}
	}

	removed, err := Clear(dir)
	if err != nil || !removed {
		t.Fatalf("Clear failed: removed=%v err=%v", removed, err)
	}
	if _, exists, err := Read(dir); err != nil || exists {
		t.Fatalf("expected memory cleared, exists=%v err=%v", exists, err)
	}
	excludeAfter, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(excludeAfter), ".relic/memory.md") {
		t.Fatalf("expected exclude entry removed, got:\n%s", string(excludeAfter))
	}
}

func TestValidationAndSymlinkRejection(t *testing.T) {
	dir := t.TempDir()

	if _, err := Save(dir, Entry{}); err == nil {
		t.Fatal("expected empty entry to fail")
	}
	if _, err := AppendNote(dir, "next", "line1\nline2", "agy"); err == nil {
		t.Fatal("expected multi-line note to fail")
	}
	if _, err := AppendNote(dir, "next", "   -  ", "agy"); err == nil {
		t.Fatal("expected bare dash note to fail")
	}

	outside := t.TempDir()
	linkDir := filepath.Join(dir, DirName)
	testutil.RequireSymlink(t, outside, linkDir)
	if _, _, err := Read(dir); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("Read on symlinked .relic err = %v, want symlink error", err)
	}
	if _, err := Save(dir, Entry{Goal: "blocked"}); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("Save on symlinked .relic err = %v, want symlink error", err)
	}

	t.Run("rejects symlinked memory.md", func(t *testing.T) {
		proj := t.TempDir()
		if err := os.MkdirAll(filepath.Join(proj, DirName), 0o755); err != nil {
			t.Fatal(err)
		}
		outsideFile := filepath.Join(t.TempDir(), "secret.md")
		if err := os.WriteFile(outsideFile, []byte("SECRET"), 0o644); err != nil {
			t.Fatal(err)
		}
		testutil.RequireSymlink(t, outsideFile, Path(proj))

		if _, _, err := Read(proj); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("Read on symlinked memory.md err = %v, want symlink error", err)
		}
		if _, err := Save(proj, Entry{Goal: "blocked"}); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("Save on symlinked memory.md err = %v, want symlink error", err)
		}
		got, err := os.ReadFile(outsideFile)
		if err != nil || string(got) != "SECRET" {
			t.Fatalf("outside file modified: data=%q err=%v", string(got), err)
		}
	})

	t.Run("rejects dangling symlink at memory.md", func(t *testing.T) {
		proj := t.TempDir()
		if err := os.MkdirAll(filepath.Join(proj, DirName), 0o755); err != nil {
			t.Fatal(err)
		}
		missingTarget := filepath.Join(t.TempDir(), "missing.md")
		testutil.RequireSymlink(t, missingTarget, Path(proj))

		if _, _, err := Read(proj); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("Read on dangling memory.md err = %v, want symlink error", err)
		}
		if _, err := Save(proj, Entry{Goal: "blocked"}); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("Save on dangling memory.md err = %v, want symlink error", err)
		}
	})

	t.Run("rejects directory at .relic/memory.md", func(t *testing.T) {
		proj := t.TempDir()
		if err := os.MkdirAll(Path(proj), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Read(proj); err == nil || !strings.Contains(err.Error(), "non-regular") {
			t.Fatalf("Read on directory at memory.md err = %v, want non-regular error", err)
		}
	})

	t.Run("rejects regular file at .relic", func(t *testing.T) {
		proj := t.TempDir()
		if err := os.WriteFile(filepath.Join(proj, DirName), []byte("not a dir"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Read(proj); err == nil || !strings.Contains(err.Error(), "not a directory") {
			t.Fatalf("Read on file at .relic err = %v, want not a directory error", err)
		}
		if _, err := Save(proj, Entry{Goal: "blocked"}); err == nil || !strings.Contains(err.Error(), "not a directory") {
			t.Fatalf("Save on file at .relic err = %v, want not a directory error", err)
		}
	})

	t.Run("rejects oversized memory.md above MaxBytes", func(t *testing.T) {
		proj := t.TempDir()
		if err := os.MkdirAll(filepath.Join(proj, DirName), 0o755); err != nil {
			t.Fatal(err)
		}
		memPath := Path(proj)
		f, err := os.Create(memPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(memPath, MaxBytes+1); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Read(proj); err == nil || !strings.Contains(err.Error(), "exceeds maximum size") {
			t.Fatalf("Read on oversized memory.md err = %v, want exceeds maximum size error", err)
		}
	})
}

func initGit(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "init")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, string(out))
	}
}
