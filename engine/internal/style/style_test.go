package style

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStyle_FullLifecycleAndSecurity(t *testing.T) {
	dir := t.TempDir()
	stylePath := filepath.Join(dir, "STYLE.md")

	if _, err := ForgetRule(stylePath, "anything"); err == nil {
		t.Fatal("expected ForgetRule on missing STYLE.md to fail")
	}
	if _, err := AppendRule(stylePath, "General", "   -  "); err == nil {
		t.Fatal("expected empty rule to be rejected")
	}
	if _, err := AppendRule(stylePath, "General", "bad\x00rule"); err == nil {
		t.Fatal("expected null byte in rule to be rejected")
	}

	added, err := AppendRule(stylePath, "General", "Use early returns for guard clauses.")
	if err != nil || !added {
		t.Fatalf("AppendRule create failed: added=%v err=%v", added, err)
	}

	if _, err := AppendRule(stylePath, "General", "Good rule\n## Hacked\n- Evil"); err == nil {
		t.Fatal("expected newline injection in rule to be rejected")
	}
	if _, err := AppendRule(stylePath, "Bad\nSection", "Rule"); err == nil {
		t.Fatal("expected newline injection in section to be rejected")
	}
	if _, err := AppendRule(stylePath, "General", strings.Repeat("a", MaxRuleLength+1)); err == nil {
		t.Fatal("expected overlong rule to be rejected")
	}
	if addedDup, err := AppendRule(stylePath, "General", "use early returns for guard clauses."); err != nil || addedDup {
		t.Fatalf("expected duplicate to return false, got added=%v err=%v", addedDup, err)
	}

	if _, err := AppendRule(stylePath, "Error Handling", "Wrap errors with context."); err != nil {
		t.Fatal(err)
	}
	if _, err := AppendRule(stylePath, "general", "Keep functions small."); err != nil {
		t.Fatal(err)
	}

	if _, err := ForgetRule(stylePath, "e"); err == nil {
		t.Fatal("expected ambiguous ForgetRule query to fail")
	}
	if _, err := ForgetRule(stylePath, "does not exist"); err == nil {
		t.Fatal("expected missing ForgetRule query to fail")
	}

	oldText, err := ReplaceRule(stylePath, "Wrap errors", "Wrap errors with %w and actionable context.", "")
	if err != nil || oldText != "Wrap errors with context." {
		t.Fatalf("ReplaceRule failed: old=%q err=%v", oldText, err)
	}

	// Move a rule to a brand-new section.
	movedOld, err := ReplaceRule(stylePath, "Keep functions small", "Keep helpers focused and small.", "Structure")
	if err != nil || movedOld != "Keep functions small." {
		t.Fatalf("ReplaceRule move section failed: old=%q err=%v", movedOld, err)
	}

	removed, err := ForgetRule(stylePath, "early returns")
	if err != nil || removed != "Use early returns for guard clauses." {
		t.Fatalf("ForgetRule failed: removed=%q err=%v", removed, err)
	}

	data, err := os.ReadFile(stylePath)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	rules := ListRules(got)
	if len(rules) != 2 {
		t.Fatalf("ListRules() count = %d, want 2 (%+v)", len(rules), rules)
	}
	foundStructure := false
	for _, r := range rules {
		if r.Section == "Structure" && r.Text == "Keep helpers focused and small." {
			foundStructure = true
		}
	}
	if !foundStructure {
		t.Fatalf("expected moved rule under Structure section, got %+v", rules)
	}
	if CountRules(got) != 2 {
		t.Fatalf("CountRules() = %d, want 2", CountRules(got))
	}

	// Budget warning check for both rule count and line count.
	var bigRules strings.Builder
	bigRules.WriteString("# Style\n\n## General\n\n")
	for i := 0; i < MaxRecommendedRules+2; i++ {
		fmt.Fprintf(&bigRules, "- Rule number %d\n", i)
	}
	if warnings := CheckBudget(bigRules.String()); len(warnings) == 0 {
		t.Fatal("expected budget warnings when exceeding MaxRecommendedRules")
	}

	var bigLines strings.Builder
	bigLines.WriteString("# Style\n")
	for i := 0; i < MaxRecommendedLines+5; i++ {
		bigLines.WriteString("\n")
	}
	bigLines.WriteString("- One rule.\n")
	if warnings := CheckBudget(bigLines.String()); len(warnings) == 0 {
		t.Fatal("expected line-count budget warning when exceeding MaxRecommendedLines")
	}
}

func TestStyle_RejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.md")
	link := filepath.Join(dir, "STYLE.md")
	if err := os.WriteFile(target, []byte("# Real\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := AppendRule(link, "General", "Should refuse symlink."); err == nil {
		t.Fatal("expected AppendRule to refuse symlinked STYLE.md")
	}
}
