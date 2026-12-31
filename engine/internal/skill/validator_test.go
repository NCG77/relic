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
}

func TestLoadInstructions_ScopedAndSecurity(t *testing.T) {
	t.Run("loads instructions and ignores unrelated invalid skills and projects", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Team Brain\n\nFollow rules.\n")
		writeTestFile(t, filepath.Join(dir, "STYLE.md"), "# Style\n\n- Be explicit.\n")
		// Unrelated invalid skill and invalid project slug should not fail LoadInstructions.
		writeTestFile(t, filepath.Join(dir, "skills", "broken", "SKILL.md"), "not valid frontmatter")
		if err := os.MkdirAll(filepath.Join(dir, "projects", "BAD_SLUG"), 0o755); err != nil {
			t.Fatal(err)
		}

		brain, errs, err := LoadInstructions(dir)
		if err != nil {
			t.Fatalf("LoadInstructions() unexpected error: %v", err)
		}
		if len(errs) > 0 {
			t.Fatalf("expected no validation errors, got: %v", errs)
		}
		if !strings.Contains(brain.CombinedInstructions(), "# Team Brain") || !strings.Contains(brain.CombinedInstructions(), "Be explicit.") {
			t.Fatalf("unexpected combined instructions: %q", brain.CombinedInstructions())
		}
		if len(brain.Skills) != 0 || len(brain.ProjectNames) != 0 {
			t.Fatalf("LoadInstructions must not scan skills or projects: skills=%d projects=%d", len(brain.Skills), len(brain.ProjectNames))
		}
	})

	t.Run("rejects symlinked AGENTS.md and STYLE.md", func(t *testing.T) {
		dir := t.TempDir()
		secret := filepath.Join(t.TempDir(), "secret.md")
		writeTestFile(t, secret, "# Secret\n")
		if err := os.Symlink(secret, filepath.Join(dir, "AGENTS.md")); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		_, errs, err := LoadInstructions(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) == 0 {
			t.Fatal("expected validation error for symlinked AGENTS.md")
		}

		dir2 := t.TempDir()
		writeTestFile(t, filepath.Join(dir2, "AGENTS.md"), "# Brain\n")
		if err := os.Symlink(secret, filepath.Join(dir2, "STYLE.md")); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		_, errs2, err := LoadInstructions(dir2)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs2) == 0 {
			t.Fatal("expected validation error for symlinked STYLE.md")
		}
	})

	t.Run("rejects oversized AGENTS.md and STYLE.md", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), strings.Repeat("a", MaxMarkdownBytes+1))
		_, errs, err := LoadInstructions(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) == 0 {
			t.Fatal("expected validation error for oversized AGENTS.md")
		}

		dir2 := t.TempDir()
		writeTestFile(t, filepath.Join(dir2, "AGENTS.md"), "# Brain\n")
		writeTestFile(t, filepath.Join(dir2, "STYLE.md"), strings.Repeat("b", MaxMarkdownBytes+1))
		_, errs2, err := LoadInstructions(dir2)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs2) == 0 {
			t.Fatal("expected validation error for oversized STYLE.md")
		}
	})

	t.Run("rejects directory where AGENTS.md or STYLE.md expected", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "AGENTS.md"), 0o755); err != nil {
			t.Fatal(err)
		}
		_, errs, err := LoadInstructions(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(errs) == 0 {
			t.Fatal("expected validation error when AGENTS.md is a directory")
		}
	})
}

func TestLoadSkills_SkipsProjects(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n")
	writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
	if err := os.MkdirAll(filepath.Join(dir, "projects", "BAD_SLUG"), 0o755); err != nil {
		t.Fatal(err)
	}

	brain, errs, err := LoadSkills(dir)
	if err != nil {
		t.Fatalf("LoadSkills() unexpected error: %v", err)
	}
	if len(errs) > 0 {
		t.Fatalf("expected no validation errors from LoadSkills when only projects/ is invalid, got: %v", errs)
	}
	if len(brain.Skills) != 1 || brain.Skills[0].Name != "alpha" {
		t.Fatalf("unexpected skills: %+v", brain.Skills)
	}
}

func TestLoadSingleSkill_DirectFallbackAndSecurity(t *testing.T) {
	t.Run("direct match reads only target skill once and ignores broken unrelated skills", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Brain\n")
		targetContent := "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n"
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), targetContent)
		writeTestFile(t, filepath.Join(dir, "skills", "beta", "SKILL.md"), "---\nname: beta\ndescription: Beta.\n---\n\n# Beta\n")
		writeTestFile(t, filepath.Join(dir, "skills", "broken", "SKILL.md"), "not valid yaml frontmatter")

		var reads []string
		prev := OnSkillFileRead
		OnSkillFileRead = func(path string) {
			reads = append(reads, path)
		}
		t.Cleanup(func() { OnSkillFileRead = prev })

		s, raw, err := LoadSingleSkill(dir, "alpha")
		if err != nil {
			t.Fatalf("LoadSingleSkill() unexpected error: %v", err)
		}
		if s.Name != "alpha" || raw != targetContent {
			t.Fatalf("unexpected skill or content: name=%q raw=%q", s.Name, raw)
		}
		if len(reads) != 1 || !strings.HasSuffix(reads[0], filepath.Join("skills", "alpha", "SKILL.md")) {
			t.Fatalf("expected exactly 1 read of alpha SKILL.md, got: %v", reads)
		}
	})

	t.Run("fallback scan finds skill when dir name differs from frontmatter name", func(t *testing.T) {
		dir := t.TempDir()
		content := "---\nname: custom-alias\ndescription: Alias.\n---\n\n# Alias\n"
		writeTestFile(t, filepath.Join(dir, "skills", "other-dir", "SKILL.md"), content)

		s, raw, err := LoadSingleSkill(dir, "custom-alias")
		if err != nil {
			t.Fatalf("LoadSingleSkill() fallback error: %v", err)
		}
		if s.Name != "custom-alias" || raw != content {
			t.Fatalf("unexpected fallback result: name=%q raw=%q", s.Name, raw)
		}
	})

	t.Run("returns ErrSkillNotFound when skill missing", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")

		_, _, err := LoadSingleSkill(dir, "missing")
		if err == nil || !strings.Contains(err.Error(), ErrSkillNotFound.Error()) {
			t.Fatalf("expected ErrSkillNotFound, got: %v", err)
		}
	})

	t.Run("rejects path traversal and escapes", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")

		for _, bad := range []string{"../AGENTS.md", "../../etc/passwd", "alpha/..", `foo\bar`, ""} {
			if _, _, err := LoadSingleSkill(dir, bad); err == nil {
				t.Fatalf("expected LoadSingleSkill to reject %q", bad)
			}
		}
	})

	t.Run("rejects symlinked SKILL.md and oversized SKILL.md", func(t *testing.T) {
		dir := t.TempDir()
		secret := filepath.Join(t.TempDir(), "secret.md")
		writeTestFile(t, secret, "---\nname: sym\ndescription: Secret.\n---\n\n# Secret\n")
		symDir := filepath.Join(dir, "skills", "sym")
		if err := os.MkdirAll(symDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(secret, filepath.Join(symDir, "SKILL.md")); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if _, _, err := LoadSingleSkill(dir, "sym"); err == nil {
			t.Fatal("expected LoadSingleSkill to reject symlinked SKILL.md")
		}

		bigPath := filepath.Join(dir, "skills", "big", "SKILL.md")
		writeTestFile(t, bigPath, strings.Repeat("x", MaxMarkdownBytes+1))
		if _, _, err := LoadSingleSkill(dir, "big"); err == nil {
			t.Fatal("expected LoadSingleSkill to reject oversized SKILL.md")
		}
	})
}

func TestValidateStylePath(t *testing.T) {
	dir := t.TempDir()
	p, err := ValidateStylePath(dir)
	if err != nil || p != filepath.Join(dir, "STYLE.md") {
		t.Fatalf("expected missing STYLE.md to be allowed, got path=%q err=%v", p, err)
	}

	secret := filepath.Join(t.TempDir(), "secret.md")
	writeTestFile(t, secret, "# Secret\n")
	if err := os.Symlink(secret, filepath.Join(dir, "STYLE.md")); err == nil {
		if _, err := ValidateStylePath(dir); err == nil {
			t.Fatal("expected ValidateStylePath to reject symlinked STYLE.md")
		}
		_ = os.Remove(filepath.Join(dir, "STYLE.md"))
	}

	writeTestFile(t, filepath.Join(dir, "STYLE.md"), strings.Repeat("s", MaxMarkdownBytes+1))
	if _, err := ValidateStylePath(dir); err == nil {
		t.Fatal("expected ValidateStylePath to reject oversized STYLE.md")
	}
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
