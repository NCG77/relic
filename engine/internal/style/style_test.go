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
	if _, _, err := AppendRules(link, "General", []string{"Should refuse symlink."}); err == nil {
		t.Fatal("expected AppendRules to refuse symlinked STYLE.md")
	}
}

func TestAppendRules_BatchBehaviorAndParity(t *testing.T) {
	t.Run("intra-batch deduplication and formatting parity", func(t *testing.T) {
		dir := t.TempDir()
		seqPath := filepath.Join(dir, "seq.md")
		batchPath := filepath.Join(dir, "batch.md")

		input := []string{
			"Use early returns.",
			"Wrap errors with %w.",
			"use early returns.", // intra-batch case-insensitive duplicate
			"- Keep helpers focused.",
		}
		for _, r := range input {
			if _, err := AppendRule(seqPath, "Go", r); err != nil {
				t.Fatalf("sequential AppendRule(%q) error: %v", r, err)
			}
		}
		added, content, err := AppendRules(batchPath, "Go", input)
		if err != nil {
			t.Fatalf("AppendRules error: %v", err)
		}
		if added != 3 {
			t.Fatalf("added = %d, want 3", added)
		}

		seqData, err := os.ReadFile(seqPath)
		if err != nil {
			t.Fatal(err)
		}
		batchData, err := os.ReadFile(batchPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(batchData) != string(seqData) {
			t.Fatalf("batch output differs from sequential:\n--- batch ---\n%s\n--- seq ---\n%s", string(batchData), string(seqData))
		}
		if content != string(batchData) {
			t.Fatalf("returned content differs from disk:\n--- returned ---\n%s\n--- disk ---\n%s", content, string(batchData))
		}

		// Second batch appending to an existing populated section matches sequential too.
		more := []string{"Prefer table-driven tests.", "WRAP ERRORS WITH %W.", "Avoid global state."}
		for _, r := range more {
			if _, err := AppendRule(seqPath, "go", r); err != nil {
				t.Fatal(err)
			}
		}
		added2, content2, err := AppendRules(batchPath, "go", more)
		if err != nil || added2 != 2 {
			t.Fatalf("second AppendRules: added=%d err=%v", added2, err)
		}
		seqData2, _ := os.ReadFile(seqPath)
		batchData2, _ := os.ReadFile(batchPath)
		if string(batchData2) != string(seqData2) || content2 != string(batchData2) {
			t.Fatalf("second batch output mismatch:\n--- batch ---\n%s\n--- seq ---\n%s", string(batchData2), string(seqData2))
		}
	})

	t.Run("empty section parity", func(t *testing.T) {
		dir := t.TempDir()
		initial := "# Personal Coding Style\n\n## Go\n\n## Next\n\n- Existing.\n"
		seqPath := filepath.Join(dir, "seq.md")
		batchPath := filepath.Join(dir, "batch.md")
		if err := os.WriteFile(seqPath, []byte(initial), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(batchPath, []byte(initial), 0o644); err != nil {
			t.Fatal(err)
		}
		rules := []string{"Rule A.", "Rule B."}
		for _, r := range rules {
			if _, err := AppendRule(seqPath, "Go", r); err != nil {
				t.Fatal(err)
			}
		}
		if added, _, err := AppendRules(batchPath, "Go", rules); err != nil || added != 2 {
			t.Fatalf("AppendRules empty section: added=%d err=%v", added, err)
		}
		seqData, _ := os.ReadFile(seqPath)
		batchData, _ := os.ReadFile(batchPath)
		if string(batchData) != string(seqData) {
			t.Fatalf("empty section parity mismatch:\n--- batch ---\n%s\n--- seq ---\n%s", string(batchData), string(seqData))
		}
	})

	t.Run("all-duplicate batch skips write and returns existing content", func(t *testing.T) {
		dir := t.TempDir()
		stylePath := filepath.Join(dir, "STYLE.md")
		added, initialContent, err := AppendRules(stylePath, "General", []string{"Rule one.", "Rule two."})
		if err != nil || added != 2 {
			t.Fatalf("initial AppendRules: added=%d err=%v", added, err)
		}
		beforeInfo, err := os.Stat(stylePath)
		if err != nil {
			t.Fatal(err)
		}
		addedDup, dupContent, err := AppendRules(stylePath, "General", []string{"rule one.", "RULE TWO."})
		if err != nil || addedDup != 0 {
			t.Fatalf("duplicate AppendRules: added=%d err=%v", addedDup, err)
		}
		if dupContent != initialContent {
			t.Fatalf("duplicate AppendRules content = %q, want %q", dupContent, initialContent)
		}
		afterInfo, err := os.Stat(stylePath)
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(beforeInfo, afterInfo) {
			t.Fatal("expected all-duplicate AppendRules to skip atomic file replacement")
		}
	})

	t.Run("invalid item rejects batch atomically without creating file", func(t *testing.T) {
		dir := t.TempDir()
		stylePath := filepath.Join(dir, "STYLE.md")
		if _, _, err := AppendRules(stylePath, "General", []string{"Valid rule.", "Bad\nrule"}); err == nil {
			t.Fatal("expected error for invalid rule in batch")
		}
		if _, err := os.Lstat(stylePath); !os.IsNotExist(err) {
			t.Fatalf("expected STYLE.md not to be created on invalid batch, stat err=%v", err)
		}
		if added, content, err := AppendRules(stylePath, "General", nil); err != nil || added != 0 || content != "" {
			t.Fatalf("empty rules batch: added=%d content=%q err=%v", added, content, err)
		}
		if _, err := os.Lstat(stylePath); !os.IsNotExist(err) {
			t.Fatalf("expected STYLE.md not to be created on empty batch, stat err=%v", err)
		}
	})
}

func TestStyleGuardrail_BlocksSecretsAndAllowsOverride(t *testing.T) {
	dir := t.TempDir()
	stylePath := filepath.Join(dir, "STYLE.md")
	secretPayload := "9xK2mP4qR7sT1vW3yZ5bC8dF0gH2jL4nM6pQ"
	secretRule := "Use token " + "ghp_" + secretPayload + " in CI."

	if _, err := AppendRule(stylePath, "General", secretRule); err == nil {
		t.Fatal("expected AppendRule to block GitHub token by default")
	} else if strings.Contains(err.Error(), secretPayload) {
		t.Fatalf("error leaked secret payload: %v", err)
	}
	if _, err := os.Lstat(stylePath); !os.IsNotExist(err) {
		t.Fatalf("expected STYLE.md not to be written when blocked, stat err=%v", err)
	}

	if added, err := AppendRuleWithOptions(stylePath, "General", secretRule, WriteOptions{AllowSecrets: true}); err != nil || !added {
		t.Fatalf("expected AllowSecrets override to succeed: added=%v err=%v", added, err)
	}

	// Appending a clean rule to a file that already contains an overridden secret must still succeed.
	if added, err := AppendRule(stylePath, "General", "Prefer early returns."); err != nil || !added {
		t.Fatalf("expected clean AppendRule on file with prior secret to succeed: added=%v err=%v", added, err)
	}

	// ReplaceRule blocks secrets by default and permits override.
	if _, err := ReplaceRule(stylePath, "Prefer early returns.", "Auth with "+"AKIA"+"IOSFODNN7EXAMPLE", ""); err == nil {
		t.Fatal("expected ReplaceRule to block AWS access key ID")
	}
	if _, err := ReplaceRuleWithOptions(stylePath, "Prefer early returns.", "Auth with "+"AKIA"+"IOSFODNN7EXAMPLE", "", WriteOptions{AllowSecrets: true}); err != nil {
		t.Fatalf("expected ReplaceRuleWithOptions AllowSecrets to succeed: %v", err)
	}
}

func BenchmarkAppendRules_50(b *testing.B) {
	rules := make([]string, 50)
	for i := range rules {
		rules[i] = fmt.Sprintf("Follow style rule number %02d consistently.", i)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		stylePath := filepath.Join(b.TempDir(), "STYLE.md")
		b.StartTimer()
		if _, _, err := AppendRules(stylePath, "General", rules); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAppendRule_Sequential50(b *testing.B) {
	rules := make([]string, 50)
	for i := range rules {
		rules[i] = fmt.Sprintf("Follow style rule number %02d consistently.", i)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		stylePath := filepath.Join(b.TempDir(), "STYLE.md")
		b.StartTimer()
		for _, r := range rules {
			if _, err := AppendRule(stylePath, "General", r); err != nil {
				b.Fatal(err)
			}
		}
	}
}
