package skill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateSkill_Names(t *testing.T) {
	tests := []struct {
		name      string
		skillName string
		dirName   string
		wantValid bool
	}{
		{name: "valid simple", skillName: "review", dirName: "review", wantValid: true},
		{name: "valid hyphenated", skillName: "no-comments", dirName: "no-comments", wantValid: true},
		{name: "valid alphanumeric", skillName: "api-v2-check", dirName: "api-v2-check", wantValid: true},
		{name: "valid max 64 chars", skillName: strings.Repeat("a", 64), dirName: strings.Repeat("a", 64), wantValid: true},
		{name: "empty name", skillName: "", dirName: "review", wantValid: false},
		{name: "uppercase rejected", skillName: "No-Comments", dirName: "No-Comments", wantValid: false},
		{name: "leading hyphen rejected", skillName: "-review", dirName: "-review", wantValid: false},
		{name: "trailing hyphen rejected", skillName: "review-", dirName: "review-", wantValid: false},
		{name: "consecutive hyphens rejected", skillName: "no--comments", dirName: "no--comments", wantValid: false},
		{name: "underscore rejected", skillName: "no_comments", dirName: "no_comments", wantValid: false},
		{name: "space rejected", skillName: "no comments", dirName: "no comments", wantValid: false},
		{name: "over 64 chars rejected", skillName: strings.Repeat("a", 65), dirName: strings.Repeat("a", 65), wantValid: false},
		{name: "folder mismatch rejected", skillName: "no-comments", dirName: "other-folder", wantValid: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := &Skill{
				Frontmatter: Frontmatter{
					Name:        tc.skillName,
					Description: "Valid description explaining when to trigger.",
				},
				Body:     "# Heading\n\nBody text.",
				DirName:  tc.dirName,
				FilePath: "skills/" + tc.dirName + "/SKILL.md",
			}

			errs := ValidateSkill(s)
			if tc.wantValid && len(errs) > 0 {
				t.Fatalf("expected valid skill, got errors: %v", errs)
			}
			if !tc.wantValid && len(errs) == 0 {
				t.Fatal("expected validation errors, got none")
			}
		})
	}
}

func TestValidateSkill_DescriptionBodyAndProfiles(t *testing.T) {
	tests := []struct {
		name      string
		desc      string
		body      string
		profiles  []string
		wantValid bool
	}{
		{
			name:      "valid at max description length",
			desc:      strings.Repeat("x", 1024),
			body:      "# Valid",
			profiles:  []string{"core", "code-review", "qa_team"},
			wantValid: true,
		},
		{
			name:      "empty description",
			desc:      "   \t\n  ",
			body:      "# Valid",
			wantValid: false,
		},
		{
			name:      "description over 1024 chars",
			desc:      strings.Repeat("x", 1025),
			body:      "# Valid",
			wantValid: false,
		},
		{
			name:      "empty body",
			desc:      "Valid description.",
			body:      "   \n  ",
			wantValid: false,
		},
		{
			name:      "empty profile string",
			desc:      "Valid description.",
			body:      "# Valid",
			profiles:  []string{"core", ""},
			wantValid: false,
		},
		{
			name:      "path traversal profile",
			desc:      "Valid description.",
			body:      "# Valid",
			profiles:  []string{"../secrets"},
			wantValid: false,
		},
		{
			name:      "slash in profile",
			desc:      "Valid description.",
			body:      "# Valid",
			profiles:  []string{"core/sub"},
			wantValid: false,
		},
		{
			name:      "uppercase in profile",
			desc:      "Valid description.",
			body:      "# Valid",
			profiles:  []string{"Core"},
			wantValid: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := &Skill{
				Frontmatter: Frontmatter{
					Name:        "test-skill",
					Description: tc.desc,
					Profiles:    tc.profiles,
				},
				Body:     tc.body,
				DirName:  "test-skill",
				FilePath: "skills/test-skill/SKILL.md",
			}

			errs := ValidateSkill(s)
			if tc.wantValid && len(errs) > 0 {
				t.Fatalf("expected valid skill, got errors: %v", errs)
			}
			if !tc.wantValid && len(errs) == 0 {
				t.Fatal("expected validation errors, got none")
			}
		})
	}
}

func TestValidateBrainDir(t *testing.T) {
	t.Run("valid brain directory", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Team Brain\n\nFollow standards.\n")
		writeTestFile(t, filepath.Join(dir, "STYLE.md"), "# Personal Coding Style\n\n- Prefer early returns.\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha skill.\nprofiles: [core]\n---\n\n# Alpha\n")

		brain, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("ValidateBrainDir() unexpected error: %v", err)
		}
		if len(errs) > 0 {
			t.Fatalf("expected no validation errors, got: %v", errs)
		}
		if len(brain.Skills) != 1 || brain.Skills[0].Name != "alpha" {
			t.Fatalf("unexpected skills: %+v", brain.Skills)
		}
		if !strings.Contains(brain.StyleMD, "Prefer early returns.") {
			t.Fatalf("expected STYLE.md to be loaded, got: %q", brain.StyleMD)
		}
		combined := brain.CombinedInstructions()
		if !strings.Contains(combined, "# Team Brain") || !strings.Contains(combined, "Prefer early returns.") {
			t.Fatalf("CombinedInstructions() missing expected content:\n%s", combined)
		}
	})

	t.Run("missing AGENTS.md", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha skill.\n---\n\n# Alpha\n")

		_, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) == 0 {
			t.Fatal("expected validation error for missing AGENTS.md")
		}
	})

	t.Run("missing skills directory", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Team Brain\n")

		_, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) == 0 {
			t.Fatal("expected validation error for missing skills directory")
		}
	})

	t.Run("skill directory missing SKILL.md", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Team Brain\n")
		if err := os.MkdirAll(filepath.Join(dir, "skills", "empty-skill"), 0o755); err != nil {
			t.Fatal(err)
		}

		_, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) == 0 {
			t.Fatal("expected validation error for missing SKILL.md")
		}
	})

	t.Run("duplicate skill name rejected", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Team Brain\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: First.\n---\n\n# First\n")
		writeTestFile(t, filepath.Join(dir, "skills", "beta", "SKILL.md"), "---\nname: alpha\ndescription: Duplicate.\n---\n\n# Second\n")

		_, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) == 0 {
			t.Fatal("expected validation error for duplicate skill name")
		}
	})

	t.Run("oversized AGENTS.md rejected", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), strings.Repeat("a", MaxMarkdownBytes+1))
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Ok.\n---\n\n# Ok\n")

		_, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) == 0 {
			t.Fatal("expected validation error for oversized AGENTS.md")
		}
	})

	t.Run("symlinked AGENTS.md rejected", func(t *testing.T) {
		dir := t.TempDir()
		secret := filepath.Join(t.TempDir(), "secret.md")
		writeTestFile(t, secret, "# Secret\n")
		if err := os.Symlink(secret, filepath.Join(dir, "AGENTS.md")); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Ok.\n---\n\n# Ok\n")

		_, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) == 0 {
			t.Fatal("expected validation error for symlinked AGENTS.md")
		}
	})

	t.Run("CombinedInstructions edge cases", func(t *testing.T) {
		var nilBrain *Brain
		if nilBrain.CombinedInstructions() != "" {
			t.Fatal("expected empty string for nil brain")
		}
		onlyStyle := &Brain{StyleMD: "# Style\n"}
		if got := onlyStyle.CombinedInstructions(); got != "# Style\n" {
			t.Fatalf("unexpected onlyStyle output: %q", got)
		}
		onlyAgents := &Brain{AgentsMD: "# Agents\n"}
		if got := onlyAgents.CombinedInstructions(); got != "# Agents\n" {
			t.Fatalf("unexpected onlyAgents output: %q", got)
		}
	})

	t.Run("non-existent brain dir returns error", func(t *testing.T) {
		_, _, err := ValidateBrainDir(filepath.Join(t.TempDir(), "missing"))
		if err == nil {
			t.Fatal("expected error for non-existent directory")
		}
	})

	t.Run("valid projects directory accepted", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
		writeTestFile(t, filepath.Join(dir, "projects", "my-app", "STATUS.md"), "# Project Status: my-app\n")

		brain, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) > 0 {
			t.Fatalf("expected no validation errors, got: %v", errs)
		}
		if len(brain.ProjectNames) != 1 || brain.ProjectNames[0] != "my-app" {
			t.Fatalf("ProjectNames = %v, want [my-app]", brain.ProjectNames)
		}
	})

	t.Run("invalid project slug and symlinked doc rejected", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
		if err := os.MkdirAll(filepath.Join(dir, "projects", "BAD_SLUG"), 0o755); err != nil {
			t.Fatal(err)
		}

		_, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) == 0 {
			t.Fatal("expected validation error for invalid project slug")
		}
	})

	t.Run("reserved relic markers rejected in AGENTS.md, STYLE.md, and project docs", func(t *testing.T) {
		cases := []struct {
			name      string
			files     map[string]string
			wantField string
		}{
			{
				name: "end marker in AGENTS.md",
				files: map[string]string{
					"AGENTS.md":               "# Brain\n<!-- relic:end -->\nCANARY\n",
					"skills/alpha/SKILL.md":   "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
				},
				wantField: "AGENTS.md",
			},
			{
				name: "start marker in AGENTS.md",
				files: map[string]string{
					"AGENTS.md":               "# Brain\n<!-- relic:start -->\n",
					"skills/alpha/SKILL.md":   "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
				},
				wantField: "AGENTS.md",
			},
			{
				name: "end marker in STYLE.md",
				files: map[string]string{
					"AGENTS.md":               "# Brain\n",
					"STYLE.md":                "# Style\n<!-- relic:end -->\nCANARY\n",
					"skills/alpha/SKILL.md":   "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
				},
				wantField: "STYLE.md",
			},
			{
				name: "start marker in STYLE.md",
				files: map[string]string{
					"AGENTS.md":               "# Brain\n",
					"STYLE.md":                "# Style\n<!-- relic:start -->\n",
					"skills/alpha/SKILL.md":   "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
				},
				wantField: "STYLE.md",
			},
			{
				name: "end marker in project STATUS.md",
				files: map[string]string{
					"AGENTS.md":                  "# Brain\n",
					"skills/alpha/SKILL.md":      "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n",
					"projects/my-app/STATUS.md":  "# Status\n<!-- relic:end -->\nCANARY\n",
				},
				wantField: "projects",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				for rel, content := range tc.files {
					writeTestFile(t, filepath.Join(dir, filepath.FromSlash(rel)), content)
				}
				_, errs, err := ValidateBrainDir(dir)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if len(errs) == 0 {
					t.Fatalf("expected validation error for %s, got none", tc.name)
				}
				found := false
				for _, ve := range errs {
					if ve.Field == tc.wantField && strings.Contains(ve.Message, "reserved Relic markers") {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("expected reserved Relic markers validation error on field %q, got: %v", tc.wantField, errs)
				}
			})
		}
	})
	t.Run("missing optional STYLE.md and project docs accepted", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
		if err := os.MkdirAll(filepath.Join(dir, "projects", "my-app"), 0o755); err != nil {
			t.Fatal(err)
		}

		brain, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) > 0 {
			t.Fatalf("expected no validation errors, got: %v", errs)
		}
		if brain.StyleMD != "" {
			t.Fatalf("expected empty StyleMD when STYLE.md is missing, got %q", brain.StyleMD)
		}
		if len(brain.ProjectNames) != 1 || brain.ProjectNames[0] != "my-app" {
			t.Fatalf("ProjectNames = %v, want [my-app]", brain.ProjectNames)
		}
	})

	t.Run("directory paths rejected for AGENTS.md, STYLE.md, and project docs", func(t *testing.T) {
		cases := []struct {
			name        string
			setup       func(t *testing.T, dir string)
			wantField   string
			wantMessage string
		}{
			{
				name: "AGENTS.md is a directory",
				setup: func(t *testing.T, dir string) {
					if err := os.MkdirAll(filepath.Join(dir, "AGENTS.md"), 0o755); err != nil {
						t.Fatal(err)
					}
					writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
				},
				wantField:   "AGENTS.md",
				wantMessage: "AGENTS.md must be a file, not a directory",
			},
			{
				name: "STYLE.md is a directory",
				setup: func(t *testing.T, dir string) {
					writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n")
					if err := os.MkdirAll(filepath.Join(dir, "STYLE.md"), 0o755); err != nil {
						t.Fatal(err)
					}
					writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
				},
				wantField:   "STYLE.md",
				wantMessage: "STYLE.md must be a file, not a directory",
			},
			{
				name: "project PLAN.md is a directory",
				setup: func(t *testing.T, dir string) {
					writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n")
					writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
					if err := os.MkdirAll(filepath.Join(dir, "projects", "my-app", "PLAN.md"), 0o755); err != nil {
						t.Fatal(err)
					}
				},
				wantField:   "projects",
				wantMessage: "PLAN.md must be a file, not a directory",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				tc.setup(t, dir)

				_, errs, err := ValidateBrainDir(dir)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				found := false
				for _, ve := range errs {
					if ve.Field == tc.wantField && ve.Message == tc.wantMessage {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("expected error field=%q message=%q, got: %v", tc.wantField, tc.wantMessage, errs)
				}
			})
		}
	})

	t.Run("oversized project doc rejected", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
		writeTestFile(t, filepath.Join(dir, "projects", "my-app", "STATUS.md"), strings.Repeat("a", MaxMarkdownBytes+1))

		_, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		found := false
		for _, ve := range errs {
			if ve.Field == "projects" && strings.Contains(ve.Message, "STATUS.md exceeds maximum size") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected oversized STATUS.md error, got: %v", errs)
		}
	})

	t.Run("symlinked project doc rejected", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
		projDir := filepath.Join(dir, "projects", "my-app")
		if err := os.MkdirAll(projDir, 0o755); err != nil {
			t.Fatal(err)
		}
		secret := filepath.Join(t.TempDir(), "secret.md")
		writeTestFile(t, secret, "# Secret\n")
		if err := os.Symlink(secret, filepath.Join(projDir, "DECISIONS.md")); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}

		_, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		found := false
		for _, ve := range errs {
			if ve.Field == "projects" && ve.Message == "DECISIONS.md must not be a symlink" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected symlinked DECISIONS.md error, got: %v", errs)
		}
	})

	t.Run("BOM and CRLF inputs normalized across AGENTS.md, STYLE.md, and project docs", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "\uFEFF# Team Brain\r\n\r\nLine 2.\r\n")
		writeTestFile(t, filepath.Join(dir, "STYLE.md"), "\uFEFF# Style\r\n- Rule 1\r\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
		writeTestFile(t, filepath.Join(dir, "projects", "my-app", "STATUS.md"), "\uFEFF# Status\r\nAll good.\r\n")

		brain, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) > 0 {
			t.Fatalf("expected no validation errors, got: %v", errs)
		}
		if brain.AgentsMD != "# Team Brain\n\nLine 2.\n" {
			t.Fatalf("AgentsMD = %q, want normalized LF without BOM", brain.AgentsMD)
		}
		if brain.StyleMD != "# Style\n- Rule 1\n" {
			t.Fatalf("StyleMD = %q, want normalized LF without BOM", brain.StyleMD)
		}
	})

	t.Run("normalized content preserved when content checks fail", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "\uFEFF# Brain\r\n<!-- relic:start -->\r\n")
		writeTestFile(t, filepath.Join(dir, "STYLE.md"), "\uFEFF# Style\r\n<!-- relic:end -->\r\n")
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")

		brain, errs, err := ValidateBrainDir(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) != 2 {
			t.Fatalf("expected 2 validation errors, got %d: %v", len(errs), errs)
		}
		if brain.AgentsMD != "# Brain\n<!-- relic:start -->\n" {
			t.Fatalf("AgentsMD = %q, want normalized content preserved", brain.AgentsMD)
		}
		if brain.StyleMD != "# Style\n<!-- relic:end -->\n" {
			t.Fatalf("StyleMD = %q, want normalized content preserved", brain.StyleMD)
		}
	})
}

func TestValidateMarkdownFile(t *testing.T) {
	t.Run("optional missing file returns empty content and nil error", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "STYLE.md")
		content, valErr := validateMarkdownFile(path, "STYLE.md", "STYLE.md", false, false)
		if valErr != nil {
			t.Fatalf("expected nil ValidationError, got: %v", valErr)
		}
		if content != "" {
			t.Fatalf("expected empty content, got %q", content)
		}
	})

	t.Run("required missing file returns missing or unreadable error", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "AGENTS.md")
		content, valErr := validateMarkdownFile(path, "AGENTS.md", "AGENTS.md", true, true)
		if valErr == nil {
			t.Fatal("expected ValidationError for missing required file")
		}
		if content != "" {
			t.Fatalf("expected empty content, got %q", content)
		}
		if valErr.File != path || valErr.Field != "AGENTS.md" || !strings.HasPrefix(valErr.Message, "missing or unreadable AGENTS.md:") {
			t.Fatalf("unexpected ValidationError: %+v", valErr)
		}
	})

	t.Run("BOM and CRLF normalized before empty and marker checks", func(t *testing.T) {
		dir := t.TempDir()

		emptyPath := filepath.Join(dir, "empty.md")
		writeTestFile(t, emptyPath, "\uFEFF\r\n   \r\n")
		content, valErr := validateMarkdownFile(emptyPath, "AGENTS.md", "AGENTS.md", true, true)
		if valErr == nil || valErr.Message != "AGENTS.md must not be empty" {
			t.Fatalf("expected empty file error, got: %+v", valErr)
		}
		if content != "\n   \n" {
			t.Fatalf("content = %q, want normalized content", content)
		}

		docPath := filepath.Join(dir, "STATUS.md")
		writeTestFile(t, docPath, "\uFEFF# Status\r\nLine 2\rLine 3\r\n")
		content, valErr = validateMarkdownFile(docPath, "projects", "STATUS.md", false, false)
		if valErr != nil {
			t.Fatalf("unexpected ValidationError: %v", valErr)
		}
		if content != "# Status\nLine 2\nLine 3\n" {
			t.Fatalf("content = %q, want normalized LF without BOM", content)
		}
	})
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
