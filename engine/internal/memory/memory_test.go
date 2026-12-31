package memory

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
	if err := os.Symlink(outside, linkDir); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := Save(dir, Entry{Goal: "blocked"}); err == nil {
		t.Fatal("expected symlinked .relic directory to be rejected")
	}
}

func TestMemoryGuardrail_BlocksSecretsAndAllowsOverride(t *testing.T) {
	dir := t.TempDir()
	secretPayload := "51AbCdEfGhIjKlMnOpQrStUvWxYz012345"
	secretKey := "sk_live_" + secretPayload

	if _, err := Save(dir, Entry{Goal: "Debug billing with " + secretKey}); err == nil {
		t.Fatal("expected Save to block Stripe live key by default")
	} else if strings.Contains(err.Error(), secretPayload) {
		t.Fatalf("Save error leaked secret payload: %v", err)
	}
	if _, exists, err := Read(dir); err != nil || exists {
		t.Fatalf("expected no memory.md written when blocked: exists=%v err=%v", exists, err)
	}

	if _, err := SaveWithOptions(dir, Entry{Goal: "Debug billing with " + secretKey}, WriteOptions{AllowSecrets: true}); err != nil {
		t.Fatalf("expected SaveWithOptions AllowSecrets to succeed: %v", err)
	}

	// Clean AppendNote succeeds even though existing memory.md has an overridden secret.
	if _, err := AppendNote(dir, "next", "Verify webhook signature handling", "claude"); err != nil {
		t.Fatalf("expected clean AppendNote to succeed: %v", err)
	}

	if _, err := AppendNote(dir, "blockers", "db_password=Tr0ub4dor&3xK9mQ2vZ8", "claude"); err == nil {
		t.Fatal("expected AppendNote to block high-entropy password assignment")
	}
	if _, err := AppendNoteWithOptions(dir, "blockers", "db_password=Tr0ub4dor&3xK9mQ2vZ8", "claude", WriteOptions{AllowSecrets: true}); err != nil {
		t.Fatalf("expected AppendNoteWithOptions AllowSecrets to succeed: %v", err)
	}
}

func initGit(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "init")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, string(out))
	}
}
