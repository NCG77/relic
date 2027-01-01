package project

import (
	"fmt"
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
	if _, _, err := AppendDecisions(brainDir, "demo", []string{"Use SQLite"}, "claude"); err == nil {
		t.Fatal("expected AppendDecisions to reject symlinked project file")
	}
	if _, _, _, err := AppendStyleRules(brainDir, "demo", "General", []string{"Keep diffs small."}); err == nil {
		t.Fatal("expected AppendStyleRules to reject symlinked project file")
	}
}

func TestAppendDecisions_BatchBehaviorAndParity(t *testing.T) {
	t.Run("intra-batch deduplication and formatting parity", func(t *testing.T) {
		seqBrain := t.TempDir()
		batchBrain := t.TempDir()

		items := []string{
			"Use PostgreSQL for persistence",
			"Adopt RFC 7807 error responses",
			"use postgresql for persistence", // intra-batch duplicate
			"- Emit structured JSON logs",
		}
		for _, dec := range items {
			if _, _, err := AppendDecision(seqBrain, "demo", dec, "claude"); err != nil {
				t.Fatalf("sequential AppendDecision(%q) error: %v", dec, err)
			}
		}
		p, added, err := AppendDecisions(batchBrain, "demo", items, "claude")
		if err != nil {
			t.Fatalf("AppendDecisions error: %v", err)
		}
		if added != 3 {
			t.Fatalf("added = %d, want 3", added)
		}

		seqPath, _ := FilePath(seqBrain, "demo", FileDecisions)
		seqData, err := os.ReadFile(seqPath)
		if err != nil {
			t.Fatal(err)
		}
		batchData, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if string(batchData) != string(seqData) {
			t.Fatalf("batch DECISIONS.md differs from sequential:\n--- batch ---\n%s\n--- seq ---\n%s", string(batchData), string(seqData))
		}

		// Second batch appending to an already populated file matches sequential too.
		more := []string{"ADOPT RFC 7807 ERROR RESPONSES", "Keep handlers thin"}
		for _, dec := range more {
			if _, _, err := AppendDecision(seqBrain, "demo", dec, "codex"); err != nil {
				t.Fatal(err)
			}
		}
		if _, added2, err := AppendDecisions(batchBrain, "demo", more, "codex"); err != nil || added2 != 1 {
			t.Fatalf("second AppendDecisions: added=%d err=%v", added2, err)
		}
		seqData2, _ := os.ReadFile(seqPath)
		batchData2, _ := os.ReadFile(p)
		if string(batchData2) != string(seqData2) {
			t.Fatalf("second batch DECISIONS.md mismatch:\n--- batch ---\n%s\n--- seq ---\n%s", string(batchData2), string(seqData2))
		}
	})

	t.Run("all-duplicate batch skips write", func(t *testing.T) {
		brainDir := t.TempDir()
		p, added, err := AppendDecisions(brainDir, "demo", []string{"Use Go", "Use SQLite"}, "claude")
		if err != nil || added != 2 {
			t.Fatalf("initial AppendDecisions: added=%d err=%v", added, err)
		}
		beforeInfo, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		p2, added2, err := AppendDecisions(brainDir, "demo", []string{"use go", "USE SQLITE"}, "codex")
		if err != nil || added2 != 0 || p2 != p {
			t.Fatalf("duplicate AppendDecisions: p=%q added=%d err=%v", p2, added2, err)
		}
		afterInfo, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(beforeInfo, afterInfo) {
			t.Fatal("expected all-duplicate AppendDecisions to skip atomic file replacement")
		}
	})

	t.Run("invalid item and empty batch atomicity", func(t *testing.T) {
		brainDir := t.TempDir()
		if p, added, err := AppendDecisions(brainDir, "demo", nil, "claude"); err != nil || added != 0 || p != "" {
			t.Fatalf("empty AppendDecisions: p=%q added=%d err=%v", p, added, err)
		}
		if _, _, err := AppendDecisions(brainDir, "demo", []string{"Valid decision", "Invalid\ndecision"}, "claude"); err == nil {
			t.Fatal("expected error for invalid decision in batch")
		}
		target, _ := FilePath(brainDir, "demo", FileDecisions)
		if _, err := os.Lstat(target); !os.IsNotExist(err) {
			t.Fatalf("expected DECISIONS.md not to be created on invalid batch, stat err=%v", err)
		}
	})

	t.Run("MaxBytes check", func(t *testing.T) {
		brainDir := t.TempDir()
		huge := strings.Repeat("a", MaxBytes)
		if _, _, err := AppendDecisions(brainDir, "demo", []string{huge}, "claude"); err == nil {
			t.Fatal("expected MaxBytes error")
		}
		target, _ := FilePath(brainDir, "demo", FileDecisions)
		if _, err := os.Lstat(target); !os.IsNotExist(err) {
			t.Fatalf("expected DECISIONS.md not to be written when exceeding MaxBytes, stat err=%v", err)
		}
	})
}

func TestAppendStyleRules_BatchBehaviorAndAtomicity(t *testing.T) {
	t.Run("project header, intra-batch dedup, and all-duplicate content return", func(t *testing.T) {
		brainDir := t.TempDir()
		p, added, content, err := AppendStyleRules(brainDir, "demo-app", "API", []string{
			"Always return RFC 7807 errors.",
			"always return rfc 7807 errors.",
			"Validate payloads before decoding.",
		})
		if err != nil {
			t.Fatalf("AppendStyleRules error: %v", err)
		}
		if added != 2 {
			t.Fatalf("added = %d, want 2", added)
		}
		if !strings.HasPrefix(content, "# Project Code Style: demo-app\n") {
			t.Fatalf("unexpected header in returned content:\n%s", content)
		}
		disk, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if string(disk) != content {
			t.Fatalf("returned content != disk content")
		}

		beforeInfo, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		p2, added2, dupContent, err := AppendStyleRules(brainDir, "demo-app", "API", []string{"Always return RFC 7807 errors."})
		if err != nil || added2 != 0 || p2 != p {
			t.Fatalf("all-duplicate AppendStyleRules: p=%q added=%d err=%v", p2, added2, err)
		}
		if dupContent != content {
			t.Fatalf("expected all-duplicate call to return existing STYLE.md content")
		}
		afterInfo, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(beforeInfo, afterInfo) {
			t.Fatal("expected all-duplicate AppendStyleRules to skip atomic file replacement")
		}
	})

	t.Run("invalid item does not leave stub STYLE.md", func(t *testing.T) {
		brainDir := t.TempDir()
		if _, _, _, err := AppendStyleRules(brainDir, "demo-app", "API", []string{"Valid rule.", "Bad\nrule"}); err == nil {
			t.Fatal("expected error for invalid style rule in batch")
		}
		target, _ := FilePath(brainDir, "demo-app", FileStyle)
		if _, err := os.Lstat(target); !os.IsNotExist(err) {
			t.Fatalf("expected STYLE.md stub not to be created on invalid batch, stat err=%v", err)
		}
		if p, added, content, err := AppendStyleRules(brainDir, "demo-app", "API", nil); err != nil || added != 0 || p != "" || content != "" {
			t.Fatalf("empty AppendStyleRules: p=%q added=%d content=%q err=%v", p, added, content, err)
		}
	})
}

func BenchmarkAppendDecisions_50(b *testing.B) {
	items := make([]string, 50)
	for i := range items {
		items[i] = fmt.Sprintf("Decision number %02d for architecture alignment", i)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		brainDir := b.TempDir()
		b.StartTimer()
		if _, _, err := AppendDecisions(brainDir, "demo", items, "claude"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAppendDecision_Sequential50(b *testing.B) {
	items := make([]string, 50)
	for i := range items {
		items[i] = fmt.Sprintf("Decision number %02d for architecture alignment", i)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		brainDir := b.TempDir()
		b.StartTimer()
		for _, item := range items {
			if _, _, err := AppendDecision(brainDir, "demo", item, "claude"); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func BenchmarkAppendStyleRules_50(b *testing.B) {
	rules := make([]string, 50)
	for i := range rules {
		rules[i] = fmt.Sprintf("Follow project style rule %02d consistently.", i)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		brainDir := b.TempDir()
		b.StartTimer()
		if _, _, _, err := AppendStyleRules(brainDir, "demo", "General", rules); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAppendStyleRule_Sequential50(b *testing.B) {
	rules := make([]string, 50)
	for i := range rules {
		rules[i] = fmt.Sprintf("Follow project style rule %02d consistently.", i)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		brainDir := b.TempDir()
		b.StartTimer()
		for _, r := range rules {
			if _, _, err := AppendStyleRule(brainDir, "demo", "General", r); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func TestContext_FileContent(t *testing.T) {
	var nilCtx *Context
	if _, _, err := nilCtx.FileContent("status"); err == nil {
		t.Fatal("expected error for nil Context")
	}

	ctx := &Context{
		Slug:      "demo",
		Status:    "# Status\n\nActive work\n",
		Plan:      "# Plan\n\nPhase 1\n",
		Decisions: "# Decisions\n\n- Use Go\n",
		Style:     "# Style\n\n- Keep diffs small.\n",
	}

	validCases := []struct {
		input    string
		wantFile string
		wantBody string
	}{
		{input: "status", wantFile: FileStatus, wantBody: ctx.Status},
		{input: "STATUS.md", wantFile: FileStatus, wantBody: ctx.Status},
		{input: "  status  ", wantFile: FileStatus, wantBody: ctx.Status},
		{input: "plan", wantFile: FilePlan, wantBody: ctx.Plan},
		{input: "plan.md", wantFile: FilePlan, wantBody: ctx.Plan},
		{input: "decision", wantFile: FileDecisions, wantBody: ctx.Decisions},
		{input: "decisions", wantFile: FileDecisions, wantBody: ctx.Decisions},
		{input: "DECISIONS.md", wantFile: FileDecisions, wantBody: ctx.Decisions},
		{input: "style", wantFile: FileStyle, wantBody: ctx.Style},
		{input: "STYLE.md", wantFile: FileStyle, wantBody: ctx.Style},
	}

	for _, tc := range validCases {
		gotFile, gotBody, err := ctx.FileContent(tc.input)
		if err != nil {
			t.Errorf("FileContent(%q) unexpected error: %v", tc.input, err)
			continue
		}
		if gotFile != tc.wantFile {
			t.Errorf("FileContent(%q) filename = %q, want %q", tc.input, gotFile, tc.wantFile)
		}
		if gotBody != tc.wantBody {
			t.Errorf("FileContent(%q) content = %q, want %q", tc.input, gotBody, tc.wantBody)
		}
	}

	emptyCtx := &Context{Slug: "empty"}
	if gotFile, gotBody, err := emptyCtx.FileContent("plan"); err != nil || gotFile != FilePlan || gotBody != "" {
		t.Fatalf("emptyCtx.FileContent(plan) = (%q, %q, %v), want (%q, \"\", nil)", gotFile, gotBody, err, FilePlan)
	}

	invalidInputs := []string{"", "   ", "readme", "NOTES.md", "../STATUS.md"}
	for _, input := range invalidInputs {
		if _, _, err := ctx.FileContent(input); err == nil {
			t.Errorf("FileContent(%q) expected error, got nil", input)
		}
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmdArgs := append([]string{"-C", dir}, args...)
	if out, err := exec.Command("git", cmdArgs...).CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func TestSaveStatus_MergeByDefaultAndReplace(t *testing.T) {
	brainDir := t.TempDir()
	projDir := t.TempDir()
	runGit(t, projDir, "init")

	if _, err := SaveStatus(brainDir, "demo", memory.Entry{
		Goal:      "Initial goal",
		Decisions: []string{"Use SQLite"},
		Completed: []string{"Built parser"},
		NextSteps: []string{"Add tests"},
		Blockers:  []string{"Waiting on CI"},
		Agent:     "antigravity",
	}, projDir); err != nil {
		t.Fatalf("initial SaveStatus error: %v", err)
	}

	// Partial update with only NextSteps preserves all other sections.
	if _, err := SaveStatus(brainDir, "demo", memory.Entry{
		NextSteps: []string{"Ship PR"},
		Agent:     "claude",
	}, projDir); err != nil {
		t.Fatalf("partial SaveStatus error: %v", err)
	}

	ctx, exists, err := Read(brainDir, "demo")
	if err != nil || !exists {
		t.Fatalf("Read error: exists=%v err=%v", exists, err)
	}
	for _, want := range []string{
		"# Project Status: demo",
		"Initial goal",
		"Use SQLite",
		"Built parser",
		"Ship PR",
		"Waiting on CI",
		"Agent: claude",
	} {
		if !strings.Contains(ctx.Status, want) {
			t.Fatalf("merged STATUS.md missing %q:\n%s", want, ctx.Status)
		}
	}
	if strings.Contains(ctx.Status, "Add tests") {
		t.Fatalf("expected old Next Steps item to be replaced:\n%s", ctx.Status)
	}

	// Explicit Replace clears omitted sections.
	if _, err := SaveStatus(brainDir, "demo", memory.Entry{
		Goal: "Fresh milestone",
	}, projDir, memory.SaveOptions{Replace: true}); err != nil {
		t.Fatalf("replace SaveStatus error: %v", err)
	}

	ctx2, exists, err := Read(brainDir, "demo")
	if err != nil || !exists {
		t.Fatalf("Read after replace error: exists=%v err=%v", exists, err)
	}
	if !strings.Contains(ctx2.Status, "Fresh milestone") {
		t.Fatalf("replaced STATUS.md missing new goal:\n%s", ctx2.Status)
	}
	for _, unwanted := range []string{"Initial goal", "Use SQLite", "Built parser", "Ship PR", "Waiting on CI"} {
		if strings.Contains(ctx2.Status, unwanted) {
			t.Fatalf("replaced STATUS.md should not contain %q:\n%s", unwanted, ctx2.Status)
		}
	}
}

func TestSavePlan_GuardScaffoldAppendReplaceAndConflict(t *testing.T) {
	brainDir := t.TempDir()
	if _, err := Init(brainDir, "demo"); err != nil {
		t.Fatalf("Init error: %v", err)
	}

	// First real write over Init's default PLAN.md scaffold succeeds without Replace.
	planPath, err := SavePlan(brainDir, "demo", "## Phase 1\n\n- Build core\n", false)
	if err != nil {
		t.Fatalf("first SavePlan over default scaffold failed: %v", err)
	}
	beforeData, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}

	// Unflagged write over populated PLAN.md must fail without modifying the file.
	if _, err := SavePlan(brainDir, "demo", "## Phase 2\n\n- Overwrite attempt\n", false); err == nil {
		t.Fatal("expected unflagged SavePlan on populated PLAN.md to fail")
	} else if !strings.Contains(err.Error(), "--append") || !strings.Contains(err.Error(), "--replace") {
		t.Fatalf("expected error mentioning --append and --replace, got: %v", err)
	}
	afterFailedData, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterFailedData) != string(beforeData) {
		t.Fatalf("PLAN.md was modified on rejected write:\n%s", string(afterFailedData))
	}

	// Combining Append and Replace must fail.
	if _, err := SavePlanWithOptions(brainDir, "demo", "Conflict", PlanOptions{Append: true, Replace: true}); err == nil {
		t.Fatal("expected combining Append and Replace to fail")
	}

	// Append succeeds and retains prior content.
	if _, err := SavePlanWithOptions(brainDir, "demo", "## Phase 2\n\n- Add tests\n", PlanOptions{Append: true}); err != nil {
		t.Fatalf("SavePlanWithOptions Append error: %v", err)
	}
	appendedData, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(appendedData), "Build core") || !strings.Contains(string(appendedData), "Add tests") {
		t.Fatalf("unexpected appended PLAN.md:\n%s", string(appendedData))
	}

	// Replace succeeds and overwrites prior content.
	if _, err := SavePlanWithOptions(brainDir, "demo", "## New Plan\n\n- Clean start\n", PlanOptions{Replace: true}); err != nil {
		t.Fatalf("SavePlanWithOptions Replace error: %v", err)
	}
	replacedData, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(replacedData), "Build core") || !strings.Contains(string(replacedData), "Clean start") {
		t.Fatalf("unexpected replaced PLAN.md:\n%s", string(replacedData))
	}

	// A modified scaffold (non-empty content added under Architecture) is NOT treated as empty.
	modifiedScaffold := "# Project Plan: demo2\n\n## Architecture\n\n- Modular Go engine\n\n## Roadmap\n"
	plan2Path, err := FilePath(brainDir, "demo2", FilePlan)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(plan2Path, modifiedScaffold); err != nil {
		t.Fatal(err)
	}
	if _, err := SavePlan(brainDir, "demo2", "## Unflagged\n", false); err == nil {
		t.Fatal("expected modified scaffold PLAN.md not to be treated as empty")
	}
}
