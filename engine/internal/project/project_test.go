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

func TestResolveFileName(t *testing.T) {
	valid := map[string]string{
		"status":         FileStatus,
		"STATUS.md":      FileStatus,
		"  Status.MD  ":  FileStatus,
		"plan":           FilePlan,
		"plan.md":        FilePlan,
		"decision":       FileDecisions,
		"decisions":      FileDecisions,
		"DECISIONS.md":   FileDecisions,
		"style":          FileStyle,
		"STYLE.md":       FileStyle,
		"  style  ":      FileStyle,
	}
	for input, want := range valid {
		got, err := ResolveFileName(input)
		if err != nil {
			t.Errorf("ResolveFileName(%q) unexpected error: %v", input, err)
		} else if got != want {
			t.Errorf("ResolveFileName(%q) = %q, want %q", input, got, want)
		}
	}

	invalid := []string{"", "   ", "notes", "README.md", "../STATUS.md"}
	for _, input := range invalid {
		if _, err := ResolveFileName(input); err == nil {
			t.Errorf("ResolveFileName(%q) expected error, got nil", input)
		}
	}
}

func TestReadFile(t *testing.T) {
	brainDir := t.TempDir()

	// Missing project directory returns exists=false, err=nil.
	filename, content, exists, err := ReadFile(brainDir, "missing-proj", "status")
	if err != nil || exists || filename != FileStatus || content != "" {
		t.Fatalf("missing project: got (%q, %q, %v, %v), want (%q, \"\", false, nil)", filename, content, exists, err, FileStatus)
	}

	// Unknown file key returns error.
	if _, _, _, err := ReadFile(brainDir, "missing-proj", "unknown"); err == nil {
		t.Fatal("expected error for unknown file key")
	}

	// Invalid slug returns error.
	if _, _, _, err := ReadFile(brainDir, "../escape", "status"); err == nil {
		t.Fatal("expected error for invalid slug")
	}

	// Create project dir with STATUS.md (with UTF-8 BOM + CRLF), omit PLAN.md.
	projDir := filepath.Join(brainDir, DirName, "demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, FileStatus), []byte("\uFEFF# Status\r\n\r\nGoal: Ship\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, FileDecisions), []byte("# Decisions\n- Use Go\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, FileStyle), []byte("# Style\n- Keep simple\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Valid keys with BOM & CRLF normalization.
	filename, content, exists, err = ReadFile(brainDir, "demo", "STATUS")
	if err != nil || !exists || filename != FileStatus {
		t.Fatalf("ReadFile status: got (%q, %v, %v)", filename, exists, err)
	}
	wantStatus := "# Status\n\nGoal: Ship\n"
	if content != wantStatus {
		t.Fatalf("ReadFile status content = %q, want %q", content, wantStatus)
	}

	// Alias "decision" maps to DECISIONS.md.
	filename, content, exists, err = ReadFile(brainDir, "demo", "decision")
	if err != nil || !exists || filename != FileDecisions || !strings.Contains(content, "Use Go") {
		t.Fatalf("ReadFile decision: got (%q, %q, %v, %v)", filename, content, exists, err)
	}

	// Missing target file in existing directory returns exists=true, empty content.
	filename, content, exists, err = ReadFile(brainDir, "demo", "plan")
	if err != nil || !exists || filename != FilePlan || content != "" {
		t.Fatalf("ReadFile missing plan: got (%q, %q, %v, %v), want (%q, \"\", true, nil)", filename, content, exists, err, FilePlan)
	}

	// Oversized target file exceeding MaxBytes is rejected.
	oversized := make([]byte, MaxBytes+1)
	for i := range oversized {
		oversized[i] = 'a'
	}
	if err := os.WriteFile(filepath.Join(projDir, FileStyle), oversized, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ReadFile(brainDir, "demo", "style"); err == nil {
		t.Fatal("expected ReadFile to reject file exceeding MaxBytes")
	}
}

func TestReadFile_RejectsSymlinks(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Symlinked target file.
	brain1 := t.TempDir()
	proj1 := filepath.Join(brain1, DirName, "demo")
	if err := os.MkdirAll(proj1, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(proj1, FileStatus)); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, _, _, err := ReadFile(brain1, "demo", "status"); err == nil {
		t.Fatal("expected ReadFile to reject symlinked target file")
	}

	// 2. Symlinked project directory.
	brain2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(brain2, DirName), 0o755); err != nil {
		t.Fatal(err)
	}
	outsideDir := t.TempDir()
	if err := os.Symlink(outsideDir, filepath.Join(brain2, DirName, "demo")); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ReadFile(brain2, "demo", "status"); err == nil {
		t.Fatal("expected ReadFile to reject symlinked project directory")
	}

	// 3. Symlinked projects root directory.
	brain3 := t.TempDir()
	if err := os.Symlink(outsideDir, filepath.Join(brain3, DirName)); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ReadFile(brain3, "demo", "status"); err == nil {
		t.Fatal("expected ReadFile to reject symlinked projects root directory")
	}
}

func TestReadFile_IgnoresUnrelatedOversizedAndSymlinkedFiles(t *testing.T) {
	brainDir := t.TempDir()
	projDir := filepath.Join(brainDir, DirName, "demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, FileStatus), []byte("# Status\n\nAll good.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Unrelated DECISIONS.md exceeds MaxBytes.
	oversized := make([]byte, MaxBytes+1)
	for i := range oversized {
		oversized[i] = 'x'
	}
	if err := os.WriteFile(filepath.Join(projDir, FileDecisions), oversized, 0o644); err != nil {
		t.Fatal(err)
	}

	// Unrelated PLAN.md is a symlink (if supported).
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(outside, filepath.Join(projDir, FilePlan))

	// Full Read must fail on the oversized/symlinked unrelated files.
	if _, _, err := Read(brainDir, "demo"); err == nil {
		t.Fatal("expected Read to fail when DECISIONS.md exceeds MaxBytes")
	}

	// Targeted ReadFile for STATUS.md must succeed without touching DECISIONS.md or PLAN.md.
	filename, content, exists, err := ReadFile(brainDir, "demo", "status")
	if err != nil || !exists || filename != FileStatus || !strings.Contains(content, "All good.") {
		t.Fatalf("ReadFile status failed despite valid STATUS.md: filename=%q exists=%v err=%v content=%q", filename, exists, err, content)
	}
}

func BenchmarkReadVsReadFile_2MBDecisions(b *testing.B) {
	brainDir := b.TempDir()
	projDir := filepath.Join(brainDir, DirName, "bench-proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, FileStatus), []byte("# Project Status: bench-proj\n\n## Goal\n\nKeep latency low.\n"), 0o644); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, FilePlan), []byte("# Project Plan: bench-proj\n"), 0o644); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, FileStyle), []byte("# Project Style: bench-proj\n"), 0o644); err != nil {
		b.Fatal(err)
	}

	// 2 MiB DECISIONS.md
	line := "- 2026-01-01 (agent): Architectural decision entry for benchmark sizing.\n"
	decisions := strings.Repeat(line, (2<<20)/len(line)+1)
	if err := os.WriteFile(filepath.Join(projDir, FileDecisions), []byte(decisions), 0o644); err != nil {
		b.Fatal(err)
	}

	b.Run("Read", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			ctx, exists, err := Read(brainDir, "bench-proj")
			if err != nil || !exists || ctx.Status == "" {
				b.Fatalf("Read failed: exists=%v err=%v", exists, err)
			}
		}
	})

	b.Run("ReadFile", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, content, exists, err := ReadFile(brainDir, "bench-proj", "status")
			if err != nil || !exists || content == "" {
				b.Fatalf("ReadFile failed: exists=%v err=%v", exists, err)
			}
		}
	})
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmdArgs := append([]string{"-C", dir}, args...)
	if out, err := exec.Command("git", cmdArgs...).CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}
