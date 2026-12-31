package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/memory"
)

func TestValidateAndSanitizeSlug(t *testing.T) {
	valid := []string{"relic", "my-app", "api_v2", "svc.1", "a"}
	for _, s := range valid {
		if err := ValidateSlug(s); err != nil {
			t.Errorf("ValidateSlug(%q) unexpected error: %v", s, err)
		}
	}

	invalid := []string{"", "../etc", "a/b", "a\\b", "-lead", "trail-", "Upper", "two..dots", strings.Repeat("a", MaxSlugLength+1)}
	for _, s := range invalid {
		if err := ValidateSlug(s); err == nil {
			t.Errorf("ValidateSlug(%q) expected error, got nil", s)
		}
	}

	cases := map[string]string{
		"My-Cool_Repo.git": "my-cool_repo",
		"  Relic  ":        "relic",
		"Foo Bar!!":        "foo-bar",
		"a..b":             "a-b",
	}
	for raw, want := range cases {
		got, err := SanitizeSlug(raw)
		if err != nil {
			t.Errorf("SanitizeSlug(%q) error: %v", raw, err)
		} else if got != want {
			t.Errorf("SanitizeSlug(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestDetectSlug_GitOriginAndFallback(t *testing.T) {
	cases := map[string]string{
		"https://github.com/NCG77/Relic.git":  "relic",
		"https://github.com/NCG77/my-app/":    "my-app",
		"git@github.com:org/billing_api.git":  "billing_api",
		"ssh://git@github.com/org/web-ui.git": "web-ui",
	}
	for origin, want := range cases {
		if got := repoNameFromOrigin(origin); got == "" {
			t.Fatalf("repoNameFromOrigin(%q) returned empty", origin)
		} else if slug, err := SanitizeSlug(got); err != nil || slug != want {
			t.Errorf("origin %q -> slug %q (err=%v), want %q", origin, slug, err, want)
		}
	}

	repoDir := filepath.Join(t.TempDir(), "Fallback_Dir")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	slug, err := DetectSlug(repoDir)
	if err != nil || slug != "fallback_dir" {
		t.Fatalf("DetectSlug(%q) = %q, err=%v; want fallback_dir", repoDir, slug, err)
	}

	runGit(t, repoDir, "init")
	runGit(t, repoDir, "remote", "add", "origin", "https://github.com/NCG77/Actual-Repo.git")
	slug, err = DetectSlug(repoDir)
	if err != nil || slug != "actual-repo" {
		t.Fatalf("DetectSlug with origin = %q, err=%v; want actual-repo", slug, err)
	}
}

func TestProjectLifecycle_InitStatusNotePlanDecisionsStyleAndRender(t *testing.T) {
	brainDir := t.TempDir()
	projDir := t.TempDir()
	runGit(t, projDir, "init")

	created, err := Init(brainDir, "demo-app")
	if err != nil {
		t.Fatalf("Init error: %v", err)
	}
	if len(created) != 4 {
		t.Fatalf("expected 4 starter files, got %d: %v", len(created), created)
	}
	createdAgain, err := Init(brainDir, "demo-app")
	if err != nil || len(createdAgain) != 0 {
		t.Fatalf("second Init should create 0 files, got %d err=%v", len(createdAgain), err)
	}

	slugs, err := List(brainDir)
	if err != nil || !slices.Equal(slugs, []string{"demo-app"}) {
		t.Fatalf("List = %v, err=%v; want [demo-app]", slugs, err)
	}

	if _, err := SaveStatus(brainDir, "demo-app", memory.Entry{
		Goal:      "Ship OAuth refresh",
		Completed: []string{"Added PKCE helper"},
		NextSteps: []string{"Wire callback handler"},
		Agent:     "antigravity",
	}, projDir); err != nil {
		t.Fatalf("SaveStatus error: %v", err)
	}

	if _, err := AppendStatusNote(brainDir, "demo-app", "blockers", "Check clock skew", "claude", projDir); err != nil {
		t.Fatalf("AppendStatusNote error: %v", err)
	}

	if _, err := SavePlan(brainDir, "demo-app", "## Phase 1\n\n- Build OAuth\n", false); err != nil {
		t.Fatalf("SavePlan replace error: %v", err)
	}
	if _, err := SavePlan(brainDir, "demo-app", "## Phase 2\n\n- Add audit logs\n", true); err != nil {
		t.Fatalf("SavePlan append error: %v", err)
	}

	_, added1, err := AppendDecision(brainDir, "demo-app", "Use Go templates for email", "antigravity")
	if err != nil || !added1 {
		t.Fatalf("AppendDecision 1: added=%v err=%v", added1, err)
	}
	_, added2, err := AppendDecision(brainDir, "demo-app", "Use Go templates for email", "claude")
	if err != nil || added2 {
		t.Fatalf("AppendDecision duplicate should be skipped: added=%v err=%v", added2, err)
	}
	_, added3, err := AppendDecision(brainDir, "demo-app", "Use Go", "claude")
	if err != nil || !added3 {
		t.Fatalf("AppendDecision shorter non-duplicate should be added: added=%v err=%v", added3, err)
	}

	if _, added, err := AppendStyleRule(brainDir, "demo-app", "API", "Always return RFC 7807 errors."); err != nil || !added {
		t.Fatalf("AppendStyleRule: added=%v err=%v", added, err)
	}

	ctx, exists, err := Read(brainDir, "demo-app")
	if err != nil || !exists {
		t.Fatalf("Read: exists=%v err=%v", exists, err)
	}

	bundle := RenderBundle("# Global Brain\n\n- Keep diffs small.\n", ctx, true)
	for _, want := range []string{
		"# Global Brain",
		"Shared Project Memory: `demo-app`",
		"Ship OAuth refresh",
		"Check clock skew",
		"Phase 1",
		"Phase 2",
		"Use Go templates for email",
		"Always return RFC 7807 errors.",
	} {
		if !strings.Contains(bundle, want) {
			t.Errorf("RenderBundle missing %q:\n%s", want, bundle)
		}
	}

	projectOnly := RenderBundle("# Global Brain\n", ctx, false)
	if strings.Contains(projectOnly, "# Global Brain") {
		t.Fatalf("project-only bundle should not include brain instructions:\n%s", projectOnly)
	}
}

func TestProject_RejectsSymlinks(t *testing.T) {
	brainDir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	projDir := filepath.Join(brainDir, DirName, "demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(projDir, FileStatus)); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, _, err := Read(brainDir, "demo"); err == nil {
		t.Fatal("expected Read to reject symlinked STATUS.md")
	}
	if _, err := SaveStatus(brainDir, "demo", memory.Entry{Goal: "x"}, ""); err == nil {
		t.Fatal("expected SaveStatus to reject symlinked STATUS.md")
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmdArgs := append([]string{"-C", dir}, args...)
	if out, err := exec.Command("git", cmdArgs...).CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}
