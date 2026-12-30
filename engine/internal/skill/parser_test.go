package skill

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParse_LFAndCRLF(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{
			name: "LF line endings",
			content: "---\n" +
				"name: code-review\n" +
				"description: Review diffs for correctness and clarity.\n" +
				"license: MIT\n" +
				"profiles: [core, review]\n" +
				"disable-model-invocation: true\n" +
				"---\n\n" +
				"# Code Review\n\nInspect changes carefully.\n",
		},
		{
			name: "CRLF line endings with UTF-8 BOM",
			content: "\uFEFF---\r\n" +
				"name: code-review\r\n" +
				"description: Review diffs for correctness and clarity.\r\n" +
				"license: MIT\r\n" +
				"profiles: [core, review]\r\n" +
				"disable-model-invocation: true\r\n" +
				"---\r\n\r\n" +
				"# Code Review\r\n\r\nInspect changes carefully.\r\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.content, "code-review", "skills/code-review/SKILL.md")
			if err != nil {
				t.Fatalf("Parse() unexpected error: %v", err)
			}

			if got.Name != "code-review" {
				t.Errorf("Name = %q, want %q", got.Name, "code-review")
			}
			if got.Description != "Review diffs for correctness and clarity." {
				t.Errorf("Description = %q", got.Description)
			}
			if got.License != "MIT" {
				t.Errorf("License = %q, want %q", got.License, "MIT")
			}
			if len(got.Profiles) != 2 || got.Profiles[0] != "core" || got.Profiles[1] != "review" {
				t.Errorf("Profiles = %v, want [core review]", got.Profiles)
			}
			if !got.DisableModelInvocation {
				t.Errorf("DisableModelInvocation = false, want true")
			}
			if got.DirName != "code-review" {
				t.Errorf("DirName = %q, want %q", got.DirName, "code-review")
			}
			wantBody := "# Code Review\n\nInspect changes carefully."
			if got.Body != wantBody {
				t.Errorf("Body = %q, want %q", got.Body, wantBody)
			}
		})
	}
}

func TestParse_Errors(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{
			name:    "missing leading delimiter",
			content: "name: foo\n---\n# Body\n",
		},
		{
			name:    "missing closing delimiter",
			content: "---\nname: foo\ndescription: bar\n# Body\n",
		},
		{
			name:    "invalid yaml syntax",
			content: "---\nname: [unclosed\n---\n# Body\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse(tc.content, "foo", "SKILL.md"); err == nil {
				t.Fatal("expected parse error, got nil")
			}
		})
	}
}

func TestParseFile(t *testing.T) {
	tmp := t.TempDir()
	skillDir := filepath.Join(tmp, "skills", "my-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}

	skillPath := filepath.Join(skillDir, "SKILL.md")
	content := "---\r\nname: my-skill\r\ndescription: Helps with tasks.\r\n---\r\n\r\n# My Skill\r\n"
	if err := os.WriteFile(skillPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := ParseFile(skillPath)
	if err != nil {
		t.Fatalf("ParseFile() error: %v", err)
	}
	if got.DirName != "my-skill" {
		t.Errorf("DirName = %q, want %q", got.DirName, "my-skill")
	}
	if got.FilePath != skillPath {
		t.Errorf("FilePath = %q, want %q", got.FilePath, skillPath)
	}
	if got.Body != "# My Skill" {
		t.Errorf("Body = %q, want %q", got.Body, "# My Skill")
	}
}
