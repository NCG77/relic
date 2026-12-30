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

	added, err := AppendRule(stylePath, "General", "Use early returns for guard clauses.")
	if err != nil || !added {
		t.Fatalf("AppendRule create failed: added=%v err=%v", added, err)
	}

	// Reject newline injection in rules and sections.
	if _, err := AppendRule(stylePath, "General", "Good rule\n## Hacked\n- Evil"); err == nil {
		t.Fatal("expected newline injection in rule to be rejected")
	}
	if _, err := AppendRule(stylePath, "Bad\nSection", "Rule"); err == nil {
		t.Fatal("expected newline injection in section to be rejected")
	}

	// Reject overlong rules.
	if _, err := AppendRule(stylePath, "General", strings.Repeat("a", MaxRuleLength+1)); err == nil {
		t.Fatal("expected overlong rule to be rejected")
	}

	// Duplicate check (case-insensitive)
	if addedDup, err := AppendRule(stylePath, "General", "use early returns for guard clauses."); err != nil || addedDup {
		t.Fatalf("expected duplicate to return false, got added=%v err=%v", addedDup, err)
	}

	if _, err := AppendRule(stylePath, "Error Handling", "Wrap errors with context."); err != nil {
		t.Fatal(err)
	}
	if _, err := AppendRule(stylePath, "general", "Keep functions small."); err != nil {
		t.Fatal(err)
	}

	// Ambiguous substring match must fail.
	if _, err := ForgetRule(stylePath, "e"); err == nil {
		t.Fatal("expected ambiguous ForgetRule query to fail")
	}

	// Replace in place.
	oldText, err := ReplaceRule(stylePath, "Wrap errors", "Wrap errors with %w and actionable context.", "")
	if err != nil || oldText != "Wrap errors with context." {
		t.Fatalf("ReplaceRule failed: old=%q err=%v", oldText, err)
	}

	// Forget exact/unique rule.
	removed, err := ForgetRule(stylePath, "early returns")
	if err != nil || removed != "Use early returns for guard clauses." {
		t.Fatalf("ForgetRule failed: removed=%q err=%v", removed, err)
	}

	data, err := os.ReadFile(stylePath)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if strings.Contains(got, "early returns") {
		t.Fatalf("expected removed rule to be gone:\n%s", got)
	}
	if !strings.Contains(got, "Wrap errors with %w and actionable context.") {
		t.Fatalf("expected replaced rule to be present:\n%s", got)
	}
	if CountRules(got) != 2 {
		t.Fatalf("CountRules() = %d, want 2", CountRules(got))
	}

	// Budget warning check.
	var big strings.Builder
	big.WriteString("# Style\n\n## General\n\n")
	for i := 0; i < MaxRecommendedRules+2; i++ {
		fmt.Fprintf(&big, "- Rule number %d\n", i)
	}
	if warnings := CheckBudget(big.String()); len(warnings) == 0 {
		t.Fatal("expected budget warnings when exceeding MaxRecommendedRules")
	}
}
