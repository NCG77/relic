package skill

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestParseRule_AndEffectiveGlobs(t *testing.T) {
	content := "\uFEFF---\r\ndescription: Go testing conventions\r\nglobs:\r\n  - \"**/*.go\"\r\npaths:\r\n  - \"**/*.go\"\r\n  - \"*_test.go\"\r\nalwaysApply: false\r\nsubdir: services/api\r\nprofiles:\r\n  - backend\r\n  - go\r\n---\r\n\r\n# Go Tests\r\n\r\nUse table-driven tests.\r\n"

	r, err := ParseRule(content, "go-tests", "rules/go-tests.md")
	if err != nil {
		t.Fatalf("ParseRule() error: %v", err)
	}
	if r.Name != "go-tests" {
		t.Fatalf("Name = %q, want go-tests", r.Name)
	}
	if r.Description != "Go testing conventions" {
		t.Fatalf("Description = %q", r.Description)
	}
	if r.AlwaysApply {
		t.Fatal("AlwaysApply = true, want false")
	}
	if r.Subdir != "services/api" {
		t.Fatalf("Subdir = %q, want services/api", r.Subdir)
	}
	wantGlobs := []string{"**/*.go", "*_test.go"}
	if got := r.EffectiveGlobs(); !slices.Equal(got, wantGlobs) {
		t.Fatalf("EffectiveGlobs() = %v, want %v", got, wantGlobs)
	}
	if !strings.Contains(r.Body, "Use table-driven tests.") {
		t.Fatalf("unexpected Body: %q", r.Body)
	}
	if errs := ValidateRule(r); len(errs) > 0 {
		t.Fatalf("expected valid rule, got errors: %v", errs)
	}
}

func TestValidateRule_Errors(t *testing.T) {
	tests := []struct {
		name      string
		rule      *Rule
		wantField string
	}{
		{
			name: "missing description",
			rule: &Rule{
				Name:     "go-tests",
				Body:     "# Body",
				FilePath: "rules/go-tests.md",
			},
			wantField: "description",
		},
		{
			name: "empty body",
			rule: &Rule{
				RuleFrontmatter: RuleFrontmatter{Description: "Valid"},
				Name:            "go-tests",
				Body:            "   \n  ",
				FilePath:        "rules/go-tests.md",
			},
			wantField: "body",
		},
		{
			name: "invalid slug uppercase",
			rule: &Rule{
				RuleFrontmatter: RuleFrontmatter{Description: "Valid"},
				Name:            "GoTests",
				Body:            "# Body",
				FilePath:        "rules/GoTests.md",
			},
			wantField: "name",
		},
		{
			name: "invalid slug underscore",
			rule: &Rule{
				RuleFrontmatter: RuleFrontmatter{Description: "Valid"},
				Name:            "go_tests",
				Body:            "# Body",
				FilePath:        "rules/go_tests.md",
			},
			wantField: "name",
		},
		{
			name: "subdir path traversal",
			rule: &Rule{
				RuleFrontmatter: RuleFrontmatter{Description: "Valid", Subdir: "../outside"},
				Name:            "api",
				Body:            "# Body",
				FilePath:        "rules/api.md",
			},
			wantField: "subdir",
		},
		{
			name: "subdir absolute path",
			rule: &Rule{
				RuleFrontmatter: RuleFrontmatter{Description: "Valid", Subdir: "/etc/passwd"},
				Name:            "api",
				Body:            "# Body",
				FilePath:        "rules/api.md",
			},
			wantField: "subdir",
		},
		{
			name: "subdir dot",
			rule: &Rule{
				RuleFrontmatter: RuleFrontmatter{Description: "Valid", Subdir: "."},
				Name:            "api",
				Body:            "# Body",
				FilePath:        "rules/api.md",
			},
			wantField: "subdir",
		},
		{
			name: "reserved start marker in body",
			rule: &Rule{
				RuleFrontmatter: RuleFrontmatter{Description: "Valid"},
				Name:            "api",
				Body:            "text\n<!-- relic:start -->\nmore",
				FilePath:        "rules/api.md",
			},
			wantField: "body",
		},
		{
			name: "invalid profile",
			rule: &Rule{
				RuleFrontmatter: RuleFrontmatter{Description: "Valid", Profiles: []string{"../bad"}},
				Name:            "api",
				Body:            "# Body",
				FilePath:        "rules/api.md",
			},
			wantField: "profiles[0]",
		},
		{
			name: "empty glob entry",
			rule: &Rule{
				RuleFrontmatter: RuleFrontmatter{Description: "Valid", Globs: []string{"  "}},
				Name:            "api",
				Body:            "# Body",
				FilePath:        "rules/api.md",
			},
			wantField: "globs[0]",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := ValidateRule(tc.rule)
			if len(errs) == 0 {
				t.Fatalf("expected validation error for %s, got none", tc.name)
			}
			found := false
			for _, e := range errs {
				if e.Field == tc.wantField {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected error on field %q, got: %v", tc.wantField, errs)
			}
		})
	}
}

func TestValidateBrainDir_RulesDir(t *testing.T) {
	t.Run("valid rules directory sorted by name", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
		writeTestFile(t, filepath.Join(dir, "rules", "zeta.md"), "---\ndescription: Zeta rule\npaths:\n  - \"**/*.ts\"\n---\n\n# Zeta\n")
		writeTestFile(t, filepath.Join(dir, "rules", "alpha-go.md"), "---\ndescription: Go rule\nglobs:\n  - \"**/*.go\"\nalwaysApply: false\nsubdir: services/api\nprofiles: [backend]\n---\n\n# Go\n")

		brain, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("ValidateBrainDir() error: %v", err)
		}
		if len(errs) > 0 {
			t.Fatalf("expected no validation errors, got: %v", errs)
		}
		if len(brain.Rules) != 2 {
			t.Fatalf("len(brain.Rules) = %d, want 2", len(brain.Rules))
		}
		if brain.Rules[0].Name != "alpha-go" || brain.Rules[1].Name != "zeta" {
			t.Fatalf("unexpected rule order: %q, %q", brain.Rules[0].Name, brain.Rules[1].Name)
		}
	})

	t.Run("rejects reserved markers and invalid slugs in rules dir", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
		writeTestFile(t, filepath.Join(dir, "rules", "BadSlug.md"), "---\ndescription: Bad slug\n---\n\n# Bad\n")
		writeTestFile(t, filepath.Join(dir, "rules", "marker-rule.md"), "---\ndescription: Marker\n---\n\n<!-- relic:end -->\n")

		_, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("ValidateBrainDir() error: %v", err)
		}
		if len(errs) < 2 {
			t.Fatalf("expected at least 2 validation errors, got: %v", errs)
		}
	})

	t.Run("rejects symlinked rules dir and symlinked rule file", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink test skipped on Windows")
		}

		// Symlinked rule file
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
		outside := filepath.Join(t.TempDir(), "secret.md")
		writeTestFile(t, outside, "---\ndescription: Secret\n---\n\n# Secret\n")
		if err := os.MkdirAll(filepath.Join(dir, "rules"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, "rules", "link-rule.md")); err != nil {
			t.Fatal(err)
		}

		_, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("ValidateBrainDir() error: %v", err)
		}
		if len(errs) == 0 || !strings.Contains(errs[0].Message, "symlink") {
			t.Fatalf("expected symlink validation error, got: %v", errs)
		}

		// Symlinked rules directory
		dir2 := t.TempDir()
		writeTestFile(t, filepath.Join(dir2, "AGENTS.md"), "# Brain\n")
		writeTestFile(t, filepath.Join(dir2, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
		targetRules := t.TempDir()
		if err := os.Symlink(targetRules, filepath.Join(dir2, "rules")); err != nil {
			t.Fatal(err)
		}

		_, errs2, err2 := ValidateBrainDir(dir2)
		if err2 != nil {
			t.Fatalf("ValidateBrainDir() error: %v", err2)
		}
		if len(errs2) == 0 || !strings.Contains(errs2[0].Message, "symlink") {
			t.Fatalf("expected symlink validation error for rules dir, got: %v", errs2)
		}
	})
}
