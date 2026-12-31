package skill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidationError_ErrorWithLine(t *testing.T) {
	ve := ValidationError{
		File:    "skills/alpha/SKILL.md",
		Line:    12,
		Field:   "links",
		Message: "broken relative link",
	}
	want := "skills/alpha/SKILL.md:12 [links]: broken relative link"
	if got := ve.Error(); got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}

	noLine := ValidationError{
		File:    "AGENTS.md",
		Field:   "budget",
		Message: "too many lines",
	}
	wantNoLine := "AGENTS.md [budget]: too many lines"
	if got := noLine.Error(); got != wantNoLine {
		t.Fatalf("Error() without line = %q, want %q", got, wantNoLine)
	}
}

func TestValidateBrainDirStrict_StarterBrainPasses(t *testing.T) {
	starterDir := filepath.Clean(filepath.Join("..", "..", "..", "starter-brain"))
	if _, err := os.Stat(starterDir); os.IsNotExist(err) {
		t.Skip("starter-brain directory not found")
	}

	brain, errs, err := ValidateBrainDirStrict(starterDir, DefaultStrictOptions())
	if err != nil {
		t.Fatalf("ValidateBrainDirStrict() unexpected error: %v", err)
	}
	if len(errs) > 0 {
		t.Fatalf("expected starter-brain to pass strict validation, got %d error(s): %v", len(errs), errs)
	}
	if len(brain.Skills) != 3 {
		t.Fatalf("expected 3 skills in starter-brain, got %d", len(brain.Skills))
	}
}

func TestValidateBrainDirStrict_Budgets(t *testing.T) {
	makeValidBrain := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Team Brain\n\nFollow engineering standards.\n")
		writeTestFile(t, filepath.Join(dir, "STYLE.md"), "# Style\n\n- Prefer early returns.\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha skill for testing strict validation.\n---\n\n# Alpha\n\nDo the work cleanly.\n")
		writeTestFile(t, filepath.Join(dir, "projects", "demo", "STATUS.md"), "# Status\n\n- Goal: Ship v1.\n")
		return dir
	}

	t.Run("oversized AGENTS.md lines and tokens", func(t *testing.T) {
		dir := makeValidBrain(t)
		longAgents := "# Brain\n" + strings.Repeat("Rule line with extra context words.\n", 210)
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), longAgents)

		_, errs, err := ValidateBrainDirStrict(dir, DefaultStrictOptions())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		assertHasError(t, errs, "budget", "AGENTS.md has")
		assertHasError(t, errs, "budget", "lines (max 200)")
	})

	t.Run("oversized AGENTS.md tokens via custom threshold", func(t *testing.T) {
		dir := makeValidBrain(t)
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n\n"+strings.Repeat("word ", 100)+"\n")

		opts := StrictOptions{MaxAgentsTokens: 50}
		_, errs, err := ValidateBrainDirStrict(dir, opts)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		assertHasError(t, errs, "budget", "estimated tokens (max 50)")
	})

	t.Run("oversized STYLE.md rules and lines", func(t *testing.T) {
		dir := makeValidBrain(t)
		var b strings.Builder
		b.WriteString("# Style\n\n## General\n\n")
		for i := 0; i < 45; i++ {
			b.WriteString("- Keep functions focused and small.\n")
		}
		writeTestFile(t, filepath.Join(dir, "STYLE.md"), b.String())

		_, errs, err := ValidateBrainDirStrict(dir, DefaultStrictOptions())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		assertHasError(t, errs, "budget", "STYLE.md has 45 rules (max 40)")
	})

	t.Run("oversized SKILL.md lines", func(t *testing.T) {
		dir := makeValidBrain(t)
		skillContent := "---\nname: alpha\ndescription: Alpha skill for testing strict validation.\n---\n\n# Alpha\n" +
			strings.Repeat("Instruction line.\n", 305)
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), skillContent)

		_, errs, err := ValidateBrainDirStrict(dir, DefaultStrictOptions())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		assertHasError(t, errs, "budget", "SKILL.md has")
		assertHasError(t, errs, "budget", "lines (max 300)")
	})

	t.Run("oversized project memory file", func(t *testing.T) {
		dir := makeValidBrain(t)
		planContent := "# Plan\n" + strings.Repeat("Milestone step detail.\n", 205)
		writeTestFile(t, filepath.Join(dir, "projects", "demo", "PLAN.md"), planContent)

		_, errs, err := ValidateBrainDirStrict(dir, DefaultStrictOptions())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		assertHasError(t, errs, "budget", "PLAN.md has")
		assertHasError(t, errs, "budget", "lines (max 200)")
	})
}

func TestValidateBrainDirStrict_Frontmatter(t *testing.T) {
	runCase := func(t *testing.T, skillDirName, content string) []ValidationError {
		t.Helper()
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n\nStandards.\n")
		writeTestFile(t, filepath.Join(dir, "skills", skillDirName, "SKILL.md"), content)

		_, errs, err := ValidateBrainDirStrict(dir, DefaultStrictOptions())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return errs
	}

	t.Run("unknown frontmatter key reports line number", func(t *testing.T) {
		content := "---\nname: alpha\ndescription: Valid alpha skill description.\nprofile: [core]\n---\n\n# Alpha\n"
		errs := runCase(t, "alpha", content)
		assertHasErrorWithLine(t, errs, "frontmatter", `unknown frontmatter key "profile"`, 4)
	})

	t.Run("missing required fields caught", func(t *testing.T) {
		content := "---\nlicense: MIT\n---\n\n# Alpha\n"
		errs := runCase(t, "alpha", content)
		assertHasError(t, errs, "name", "name is required")
		assertHasError(t, errs, "description", "description is required")
	})

	t.Run("invalid YAML syntax caught", func(t *testing.T) {
		content := "---\nname: [unclosed\ndescription: Broken YAML.\n---\n\n# Alpha\n"
		errs := runCase(t, "alpha", content)
		assertHasError(t, errs, "frontmatter", "parse frontmatter")
	})

	t.Run("description too short rejected", func(t *testing.T) {
		content := "---\nname: alpha\ndescription: Short.\n---\n\n# Alpha\n"
		errs := runCase(t, "alpha", content)
		assertHasErrorWithLine(t, errs, "description", "description is too short", 3)
	})

	t.Run("description too long for strict mode rejected", func(t *testing.T) {
		longDesc := strings.Repeat("a", DefaultStrictMaxDescriptionLength+10)
		content := "---\nname: alpha\ndescription: " + longDesc + "\n---\n\n# Alpha\n"
		errs := runCase(t, "alpha", content)
		assertHasErrorWithLine(t, errs, "description", "description is too long for strict mode", 3)
	})

	t.Run("duplicate profile rejected", func(t *testing.T) {
		content := "---\nname: alpha\ndescription: Valid alpha skill description.\nprofiles: [core, review, core]\n---\n\n# Alpha\n"
		errs := runCase(t, "alpha", content)
		assertHasErrorWithLine(t, errs, "profiles[2]", `duplicate profile "core"`, 4)
	})

	t.Run("empty license rejected", func(t *testing.T) {
		content := "---\nname: alpha\ndescription: Valid alpha skill description.\nlicense: \"   \"\n---\n\n# Alpha\n"
		errs := runCase(t, "alpha", content)
		assertHasErrorWithLine(t, errs, "license", "license must be a non-empty string", 4)
	})

	t.Run("name mismatch with directory rejected", func(t *testing.T) {
		content := "---\nname: beta\ndescription: Valid beta skill description.\n---\n\n# Beta\n"
		errs := runCase(t, "alpha", content)
		assertHasError(t, errs, "name", `must match parent directory name "alpha"`)
	})

	t.Run("valid strict frontmatter passes", func(t *testing.T) {
		content := "---\nname: alpha\ndescription: Valid alpha skill description.\nlicense: MIT\nprofiles: [core, review]\ndisable-model-invocation: true\n---\n\n# Alpha\n"
		errs := runCase(t, "alpha", content)
		if len(errs) != 0 {
			t.Fatalf("expected no errors, got: %v", errs)
		}
	})
}

func TestValidateBrainDirStrict_RelativeLinks(t *testing.T) {
	t.Run("valid relative links, anchors, external URLs, and code blocks ignored", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), strings.Join([]string{
			"# Team Brain",
			"",
			"See [Style](./STYLE.md#general) and [Alpha Skill](skills/alpha/SKILL.md).",
			"External: [GitHub](https://github.com/NCG77/relic), [Docs](http://example.com), [Email](mailto:dev@example.com), [Local Anchor](#team-brain).",
			"Inline code fake link: `[Fake](./does-not-exist.md)` and ``[Fake2](../missing.md)``.",
			"",
			"```markdown",
			"Fenced backtick fake link: [Missing](./nonexistent.md)",
			"```",
			"",
			"~~~md",
			"Fenced tilde fake link: [MissingTilde](./also-missing.md)",
			"~~~",
			"",
			"<!-- HTML comment fake link: [Commented](./missing-comment.md) -->",
			"",
			"[ref-style]: ./STYLE.md#general \"Style Guide\"",
			"",
		}, "\n"))
		writeTestFile(t, filepath.Join(dir, "STYLE.md"), "# Style\n\n## General\n\n- See [Agents](AGENTS.md).\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), strings.Join([]string{
			"---",
			"name: alpha",
			"description: Alpha skill referencing [fake](missing-in-frontmatter.md) in description.",
			"---",
			"",
			"# Alpha",
			"",
			"Use [Reference](./references/guide.md#section-1) and [Spaced](<./references/my guide.md>).",
			"Also check [Encoded](./references/my%20guide.md?v=1#top) and [Root Agents](/AGENTS.md).",
			"",
		}, "\n"))
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "references", "guide.md"), "# Guide\n\nBack to [Skill](../SKILL.md).\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "references", "my guide.md"), "# My Guide\n")
		writeTestFile(t, filepath.Join(dir, "projects", "demo", "STATUS.md"), "# Status\n\nSee [Plan](./PLAN.md#milestones).\n")
		writeTestFile(t, filepath.Join(dir, "projects", "demo", "PLAN.md"), "# Plan\n\n## Milestones\n\n- Ship it.\n")

		_, errs, err := ValidateBrainDirStrict(dir, DefaultStrictOptions())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) != 0 {
			t.Fatalf("expected no validation errors, got: %v", errs)
		}
	})

	t.Run("broken relative links flagged with exact line numbers", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n\nLine 3 [Broken](./missing-agents.md#sec).\n")
		writeTestFile(t, filepath.Join(dir, "STYLE.md"), "# Style\n\n- See [MissingStyle](no-such-file.md).\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), strings.Join([]string{
			"---",
			"name: alpha",
			"description: Alpha skill with broken reference link.",
			"---",
			"",
			"# Alpha",
			"",
			"See [Ref](./references/missing.md).",
			"![Diagram](./assets/missing.png)",
			"[bad-ref]: ./references/missing-ref.md",
			"",
		}, "\n"))
		writeTestFile(t, filepath.Join(dir, "projects", "demo", "STATUS.md"), "# Status\n\nSee [MissingPlan](./PLAN.md).\n")

		_, errs, err := ValidateBrainDirStrict(dir, DefaultStrictOptions())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		assertHasErrorWithLine(t, errs, "links", "./missing-agents.md#sec", 3)
		assertHasErrorWithLine(t, errs, "links", "no-such-file.md", 3)
		assertHasErrorWithLine(t, errs, "links", "./references/missing.md", 8)
		assertHasErrorWithLine(t, errs, "links", "./assets/missing.png", 9)
		assertHasErrorWithLine(t, errs, "links", "./references/missing-ref.md", 10)
		assertHasErrorWithLine(t, errs, "links", "./PLAN.md", 3)
	})

	t.Run("relative link escaping brain root flagged", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n\nSee [Escape](../../etc/passwd).\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Valid alpha skill description.\n---\n\n# Alpha\n")

		_, errs, err := ValidateBrainDirStrict(dir, DefaultStrictOptions())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		assertHasErrorWithLine(t, errs, "links", "escapes brain root", 3)
	})
}

func assertHasError(t *testing.T, errs []ValidationError, field, substr string) {
	t.Helper()
	for _, ve := range errs {
		if ve.Field == field && strings.Contains(ve.Message, substr) {
			return
		}
	}
	t.Fatalf("expected error with field=%q containing %q, got: %v", field, substr, errs)
}

func assertHasErrorWithLine(t *testing.T, errs []ValidationError, field, substr string, wantLine int) {
	t.Helper()
	for _, ve := range errs {
		if ve.Field == field && ve.Line == wantLine && strings.Contains(ve.Message, substr) {
			return
		}
	}
	t.Fatalf("expected error with field=%q line=%d containing %q, got: %v", field, wantLine, substr, errs)
}
