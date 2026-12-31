package targets

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBuiltinTargets(t *testing.T) {
	reg := Builtin()

	wantOrder := []string{"claude", "cursor", "codex", "antigravity"}
	if got := reg.DefaultNames(); !slices.Equal(got, wantOrder) {
		t.Fatalf("DefaultNames() = %v, want %v", got, wantOrder)
	}
	if got := reg.AllNames(); !slices.Equal(got, wantOrder) {
		t.Fatalf("AllNames() = %v, want %v", got, wantOrder)
	}

	// Alias lookup (case-insensitive)
	ag, ok := reg.Lookup("GEMINI")
	if !ok || ag.Name != "antigravity" {
		t.Fatalf("Lookup(GEMINI) = (%+v, %v), want antigravity", ag, ok)
	}

	// Verify built-in project targets
	projBase := filepath.Join(t.TempDir(), "proj")
	instrs, skillRoots, err := reg.Resolve(ScopeProject, projBase, nil, "")
	if err != nil {
		t.Fatalf("Resolve(project) error: %v", err)
	}
	wantProjInstr := []ResolvedInstruction{
		{Path: filepath.Join(projBase, "CLAUDE.md"), Format: FormatMarkdown},
		{Path: filepath.Join(projBase, ".cursor", "rules", "relic.mdc"), Format: FormatFrontmatter, Frontmatter: CursorRuleHeader},
		{Path: filepath.Join(projBase, "AGENTS.md"), Format: FormatMarkdown},
	}
	if !slices.Equal(instrs, wantProjInstr) {
		t.Fatalf("project instructions = %+v, want %+v", instrs, wantProjInstr)
	}
	wantProjSkills := []string{
		filepath.Join(projBase, ".claude", "skills"),
		filepath.Join(projBase, ".cursor", "skills"),
		filepath.Join(projBase, ".agents", "skills"),
	}
	if !slices.Equal(skillRoots, wantProjSkills) {
		t.Fatalf("project skillRoots = %v, want %v", skillRoots, wantProjSkills)
	}

	// Verify built-in global targets
	homeBase := filepath.Join(t.TempDir(), "home")
	gInstrs, gSkillRoots, err := reg.Resolve(ScopeGlobal, homeBase, nil, "")
	if err != nil {
		t.Fatalf("Resolve(global) error: %v", err)
	}
	wantGlobalInstr := []ResolvedInstruction{
		{Path: filepath.Join(homeBase, ".claude", "CLAUDE.md"), Format: FormatMarkdown},
		{Path: filepath.Join(homeBase, ".codex", "AGENTS.md"), Format: FormatMarkdown},
		{Path: filepath.Join(homeBase, ".gemini", "GEMINI.md"), Format: FormatMarkdown},
	}
	if !slices.Equal(gInstrs, wantGlobalInstr) {
		t.Fatalf("global instructions = %+v, want %+v", gInstrs, wantGlobalInstr)
	}
	wantGlobalSkills := []string{
		filepath.Join(homeBase, ".claude", "skills"),
		filepath.Join(homeBase, ".cursor", "skills"),
		filepath.Join(homeBase, ".agents", "skills"),
		filepath.Join(homeBase, ".gemini", "config", "skills"),
	}
	if !slices.Equal(gSkillRoots, wantGlobalSkills) {
		t.Fatalf("global skillRoots = %v, want %v", gSkillRoots, wantGlobalSkills)
	}
}

func TestResolve_SkipPathAndUnknownAgent(t *testing.T) {
	reg := Builtin()
	projBase := t.TempDir()
	skipAgentsMD := filepath.Join(projBase, "AGENTS.md")

	instrs, _, err := reg.Resolve(ScopeProject, projBase, []string{"codex", "gemini"}, skipAgentsMD)
	if err != nil {
		t.Fatalf("Resolve() error: %v", err)
	}
	if len(instrs) != 0 {
		t.Fatalf("expected AGENTS.md to be skipped, got: %+v", instrs)
	}

	if _, _, err := reg.Resolve(ScopeProject, projBase, []string{"nonexistent"}, ""); err == nil {
		t.Fatal("expected error for unknown agent")
	}
	if _, _, err := reg.Resolve(Scope("workspace"), projBase, nil, ""); err == nil {
		t.Fatal("expected error for unsupported scope")
	}
}

func TestLoadDefault_MissingConfigReturnsBuiltin(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())
	reg, err := LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault() error: %v", err)
	}
	want := []string{"claude", "cursor", "codex", "antigravity"}
	if got := reg.DefaultNames(); !slices.Equal(got, want) {
		t.Fatalf("DefaultNames() = %v, want %v", got, want)
	}
}

func TestLoadFile_CustomTargetsAndOverride(t *testing.T) {
	relicHome := t.TempDir()
	t.Setenv("RELIC_HOME", relicHome)

	yamlContent := `targets:
  - name: windsurf
    aliases: [codeium]
    project:
      instruction:
        path: .windsurfrules
      skills_dir: .windsurf/skills
    global:
      instruction:
        path: .codeium/windsurf/memories/global_rules.md
        format: markdown
      skills_dir: .codeium/windsurf/skills
  - name: cline
    default: false
    project:
      instruction:
        path: .clinerules/relic.md
        format: frontmatter
        frontmatter: |
          description: Relic rules for Cline
          alwaysApply: true
      skills_dir: .cline/skills
  - name: cursor-preset
    default: false
    project:
      instruction:
        path: .custom-cursor/relic.mdc
        format: cursor-mdc
  - name: antigravity
    aliases: [ag]
    project:
      instruction:
        path: AGENTS.md
      skills_dir: .agents/skills
    global:
      instruction:
        path: .gemini/CUSTOM.md
      skills_dir: .gemini/config/skills
`
	cfgPath := filepath.Join(relicHome, "targets.yaml")
	if err := os.WriteFile(cfgPath, []byte(yamlContent), 0o600); err != nil {
		t.Fatal(err)
	}

	reg, err := LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault() error: %v", err)
	}

	// windsurf defaults to true, cline & cursor-preset are opt-in (default: false)
	wantDefault := []string{"claude", "cursor", "codex", "antigravity", "windsurf"}
	if got := reg.DefaultNames(); !slices.Equal(got, wantDefault) {
		t.Fatalf("DefaultNames() = %v, want %v", got, wantDefault)
	}

	// ParseAgents resolves custom alias and opt-in target
	parsed, err := reg.ParseAgents("codeium, cline, ag, windsurf")
	if err != nil {
		t.Fatalf("ParseAgents() error: %v", err)
	}
	wantParsed := []string{"windsurf", "cline", "antigravity"}
	if !slices.Equal(parsed, wantParsed) {
		t.Fatalf("ParseAgents() = %v, want %v", parsed, wantParsed)
	}

	// Old antigravity alias "gemini" was replaced by override
	if _, ok := reg.Lookup("gemini"); ok {
		t.Fatal("expected replaced alias 'gemini' to be removed after override")
	}

	// Verify frontmatter normalization for cline and cursor-preset
	cline, ok := reg.Lookup("cline")
	if !ok {
		t.Fatal("expected cline target")
	}
	wantFM := "---\ndescription: Relic rules for Cline\nalwaysApply: true\n---"
	if cline.Project.Instruction.Frontmatter != wantFM {
		t.Fatalf("cline frontmatter = %q, want %q", cline.Project.Instruction.Frontmatter, wantFM)
	}

	preset, ok := reg.Lookup("cursor-preset")
	if !ok {
		t.Fatal("expected cursor-preset target")
	}
	if preset.Project.Instruction.Format != FormatFrontmatter || preset.Project.Instruction.Frontmatter != CursorRuleHeader {
		t.Fatalf("cursor-preset instruction = %+v", preset.Project.Instruction)
	}
}

func TestValidateRelativePath_RejectsTraversalAndEscapes(t *testing.T) {
	invalidPaths := []struct {
		name string
		path string
	}{
		{"empty", ""},
		{"absolute unix", "/etc/passwd"},
		{"absolute root file", "/CLAUDE.md"},
		{"windows drive slash", "C:/Windows/System32/rules.md"},
		{"windows drive relative", "c:rules.md"},
		{"backslash", `.cursor\rules\relic.mdc`},
		{"home tilde", "~/.claude/CLAUDE.md"},
		{"tilde only", "~"},
		{"leading dash", "-rf"},
		{"parent traversal", "../escape.md"},
		{"nested traversal", "a/../../escape.md"},
		{"dotdot only", ".."},
		{"dot root", "."},
		{"dot slash root", "./"},
		{"git config", ".git/config"},
		{"git hooks", ".git/hooks/pre-commit"},
		{"nested git", "sub/.git/HEAD"},
		{"nul byte", "rules\x00.md"},
		{"newline", "rules\n.md"},
		{"carriage return", "rules\r.md"},
	}

	for _, tc := range invalidPaths {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateRelativePath(tc.path); err == nil {
				t.Errorf("ValidateRelativePath(%q) succeeded, expected error", tc.path)
			}
		})
	}

	validPaths := []string{
		"CLAUDE.md",
		".cursor/rules/relic.mdc",
		".codeium/windsurf/memories/global_rules.md",
		".github/copilot-instructions.md",
	}
	for _, p := range validPaths {
		if err := ValidateRelativePath(p); err != nil {
			t.Errorf("ValidateRelativePath(%q) unexpected error: %v", p, err)
		}
	}
}

func TestValidateTarget_RejectsInvalidDefinitions(t *testing.T) {
	cases := []struct {
		name   string
		target Target
	}{
		{
			name:   "empty name",
			target: Target{Project: &ScopeSpec{SkillsDir: ".foo/skills"}},
		},
		{
			name:   "reserved name all",
			target: Target{Name: "all", Project: &ScopeSpec{SkillsDir: ".foo/skills"}},
		},
		{
			name:   "invalid chars in name",
			target: Target{Name: "bad/name", Project: &ScopeSpec{SkillsDir: ".foo/skills"}},
		},
		{
			name:   "leading dash name",
			target: Target{Name: "-agent", Project: &ScopeSpec{SkillsDir: ".foo/skills"}},
		},
		{
			name:   "alias duplicates target name",
			target: Target{Name: "windsurf", Aliases: []string{"windsurf"}, Project: &ScopeSpec{SkillsDir: ".w/skills"}},
		},
		{
			name:   "duplicate alias",
			target: Target{Name: "windsurf", Aliases: []string{"ws", "ws"}, Project: &ScopeSpec{SkillsDir: ".w/skills"}},
		},
		{
			name:   "reserved alias all",
			target: Target{Name: "windsurf", Aliases: []string{"all"}, Project: &ScopeSpec{SkillsDir: ".w/skills"}},
		},
		{
			name:   "no scopes",
			target: Target{Name: "empty"},
		},
		{
			name:   "empty project scope",
			target: Target{Name: "empty-scope", Project: &ScopeSpec{}},
		},
		{
			name: "unsupported format",
			target: Target{
				Name:    "badfmt",
				Project: &ScopeSpec{Instruction: &InstructionSpec{Path: "RULES.md", Format: "xml"}},
			},
		},
		{
			name: "frontmatter with markdown format",
			target: Target{
				Name: "fm-on-md",
				Project: &ScopeSpec{
					Instruction: &InstructionSpec{Path: "RULES.md", Format: FormatMarkdown, Frontmatter: "a: b"},
				},
			},
		},
		{
			name: "missing frontmatter with frontmatter format",
			target: Target{
				Name: "no-fm",
				Project: &ScopeSpec{
					Instruction: &InstructionSpec{Path: "RULES.mdc", Format: FormatFrontmatter},
				},
			},
		},
		{
			name: "reserved marker in frontmatter",
			target: Target{
				Name: "marker-fm",
				Project: &ScopeSpec{
					Instruction: &InstructionSpec{
						Path:        "RULES.mdc",
						Format:      FormatFrontmatter,
						Frontmatter: "description: <!-- relic:end -->",
					},
				},
			},
		},
		{
			name: "traversal in skills_dir",
			target: Target{
				Name:    "escape",
				Project: &ScopeSpec{SkillsDir: "../outside/skills"},
			},
		},
		{
			name: "absolute global instruction path",
			target: Target{
				Name:   "abs-global",
				Global: &ScopeSpec{Instruction: &InstructionSpec{Path: "/etc/rules.md"}},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateTarget(tc.target); err == nil {
				t.Errorf("ValidateTarget(%s) succeeded, expected error", tc.name)
			}
		})
	}
}

func TestRegistry_AliasCollisionsRejected(t *testing.T) {
	reg := Builtin()
	// Alias collides with built-in target name "claude"
	err := reg.Register(Target{
		Name:    "custom1",
		Aliases: []string{"claude"},
		Project: &ScopeSpec{SkillsDir: ".custom1/skills"},
	})
	if err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("expected alias collision error, got: %v", err)
	}

	// Name collides with built-in alias "gemini"
	err = reg.Register(Target{
		Name:    "gemini",
		Project: &ScopeSpec{SkillsDir: ".gemini/skills"},
	})
	if err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("expected name-vs-alias collision error, got: %v", err)
	}
}

func TestLoadFile_SecurityGuards(t *testing.T) {
	t.Run("rejects symlinked targets.yaml", func(t *testing.T) {
		dir := t.TempDir()
		realFile := filepath.Join(dir, "real.yaml")
		if err := os.WriteFile(realFile, []byte("targets: []\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		linkFile := filepath.Join(dir, "targets.yaml")
		if err := os.Symlink(realFile, linkFile); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
		if _, err := LoadFile(linkFile); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("expected symlink error, got: %v", err)
		}
	})

	t.Run("rejects directory", func(t *testing.T) {
		if _, err := LoadFile(t.TempDir()); err == nil {
			t.Fatal("expected error for directory path")
		}
	})

	t.Run("rejects unknown YAML fields", func(t *testing.T) {
		cfgPath := filepath.Join(t.TempDir(), "targets.yaml")
		badYAML := "targets:\n  - name: windsurf\n    project:\n      skill_dir: .windsurf/skills\n"
		if err := os.WriteFile(cfgPath, []byte(badYAML), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadFile(cfgPath); err == nil {
			t.Fatal("expected error for unknown YAML field skill_dir")
		}
	})

	t.Run("rejects duplicate targets in same file", func(t *testing.T) {
		cfgPath := filepath.Join(t.TempDir(), "targets.yaml")
		dupYAML := `targets:
  - name: windsurf
    project:
      skills_dir: .windsurf/skills
  - name: windsurf
    project:
      skills_dir: .windsurf2/skills
`
		if err := os.WriteFile(cfgPath, []byte(dupYAML), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadFile(cfgPath); err == nil || !strings.Contains(err.Error(), "duplicate") {
			t.Fatalf("expected duplicate target error, got: %v", err)
		}
	})

	t.Run("rejects oversized targets.yaml", func(t *testing.T) {
		cfgPath := filepath.Join(t.TempDir(), "targets.yaml")
		oversized := make([]byte, MaxConfigBytes+10)
		for i := range oversized {
			oversized[i] = ' '
		}
		if err := os.WriteFile(cfgPath, oversized, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadFile(cfgPath); err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("expected size limit error, got: %v", err)
		}
	})
}
