package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/skill"
)

func TestCompile_GeneratesOutputsAndProfiles(t *testing.T) {
	brainDir := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "compiled")

	writeFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Acme Brain\n\nShip reliable software.\n\n## Rules\n\n- Keep functions focused.\n")
	writeFile(t, filepath.Join(brainDir, "STYLE.md"), "# Personal Coding Style\n\n- Use explicit errors.\n")

	writeFile(t, filepath.Join(brainDir, "skills", "alpha-skill", "SKILL.md"), "---\n"+
		"name: alpha-skill\n"+
		"description: Alpha workflow for core and review.\n"+
		"profiles: [core, review]\n"+
		"---\n\n"+
		"# Alpha Skill\n\nApply alpha rules.\n")

	writeFile(t, filepath.Join(brainDir, "skills", "beta-skill", "SKILL.md"), "---\n"+
		"name: beta-skill\n"+
		"description: Beta workflow for docs only.\n"+
		"profiles: [docs]\n"+
		"---\n\n"+
		"# Beta Skill\n\nWrite clear docs.\n")

	writeFile(t, filepath.Join(brainDir, "skills", "manual-deploy", "SKILL.md"), "---\n"+
		"name: manual-deploy\n"+
		"description: Deploy production manually when requested.\n"+
		"profiles: [core, ops]\n"+
		"disable-model-invocation: true\n"+
		"---\n\n"+
		"# Manual Deploy\n\nNever run automatically.\n")

	res, err := Compile(brainDir, outDir)
	if err != nil {
		t.Fatalf("Compile() unexpected error: %v", err)
	}

	brainFullBytes, err := os.ReadFile(res.BrainFull)
	if err != nil {
		t.Fatalf("read brain-full.md: %v", err)
	}
	brainFull := string(brainFullBytes)

	if !strings.Contains(brainFull, "# Acme Brain") {
		t.Error("brain-full.md missing AGENTS.md content")
	}
	if !strings.Contains(brainFull, "Use explicit errors.") {
		t.Error("brain-full.md missing STYLE.md content")
	}
	if !strings.Contains(brainFull, "# Alpha Skill") || !strings.Contains(brainFull, "# Beta Skill") {
		t.Error("brain-full.md missing active skills")
	}
	if strings.Contains(brainFull, "# Manual Deploy") {
		t.Error("brain-full.md must exclude disable-model-invocation skills")
	}

	llmsBytes, err := os.ReadFile(res.LLMsTxt)
	if err != nil {
		t.Fatalf("read llms.txt: %v", err)
	}
	llmsTxt := string(llmsBytes)

	for _, want := range []string{
		"# Acme Brain",
		"> Ship reliable software.",
		"[brain-full.md](brain-full.md)",
		"[alpha-skill](skills/alpha-skill/SKILL.md)",
		"[beta-skill](skills/beta-skill/SKILL.md)",
		"[manual-deploy](skills/manual-deploy/SKILL.md)",
		"manual-only",
		"[core](profiles/core.md)",
		"[docs](profiles/docs.md)",
		"[review](profiles/review.md)",
	} {
		if !strings.Contains(llmsTxt, want) {
			t.Errorf("llms.txt missing %q\ngot:\n%s", want, llmsTxt)
		}
	}

	if _, exists := res.ProfileFiles["ops"]; exists {
		t.Error("ops profile should not be emitted when only manual-only skills belong to it")
	}

	coreBytes, err := os.ReadFile(res.ProfileFiles["core"])
	if err != nil {
		t.Fatalf("read core profile: %v", err)
	}
	coreProfile := string(coreBytes)
	if !strings.Contains(coreProfile, "# Acme Brain") || !strings.Contains(coreProfile, "Use explicit errors.") || !strings.Contains(coreProfile, "# Alpha Skill") {
		t.Error("core profile missing AGENTS.md, STYLE.md, or alpha-skill")
	}
	if strings.Contains(coreProfile, "# Beta Skill") || strings.Contains(coreProfile, "# Manual Deploy") {
		t.Error("core profile should not contain beta-skill or manual-deploy")
	}

	docsBytes, err := os.ReadFile(res.ProfileFiles["docs"])
	if err != nil {
		t.Fatalf("read docs profile: %v", err)
	}
	docsProfile := string(docsBytes)
	if !strings.Contains(docsProfile, "# Beta Skill") || strings.Contains(docsProfile, "# Alpha Skill") {
		t.Error("docs profile has unexpected skill contents")
	}
}

func TestCompile_DefaultOutDirIsDist(t *testing.T) {
	workDir := t.TempDir()
	brainDir := filepath.Join(workDir, "brain")
	writeFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Default Out\n\nSummary.\n")
	writeFile(t, filepath.Join(brainDir, "skills", "one", "SKILL.md"), "---\nname: one\ndescription: One skill.\n---\n\n# One\n")

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(workDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
	})

	res, err := Compile(brainDir, "")
	if err != nil {
		t.Fatalf("Compile() error: %v", err)
	}
	if res.OutDir != "dist" {
		t.Errorf("OutDir = %q, want %q", res.OutDir, "dist")
	}
	if _, err := os.Stat(filepath.Join(workDir, "dist", "brain-full.md")); err != nil {
		t.Errorf("expected dist/brain-full.md to exist: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workDir, "dist", "llms.txt")); err != nil {
		t.Errorf("expected dist/llms.txt to exist: %v", err)
	}
}

func TestCompile_RejectsInvalidBrain(t *testing.T) {
	brainDir := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "dist")
	writeFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Brain\n")
	writeFile(t, filepath.Join(brainDir, "skills", "bad", "SKILL.md"), "---\nname: wrong-name\ndescription: Mismatch.\n---\n\n# Bad\n")

	if _, err := Compile(brainDir, outDir); err == nil {
		t.Fatal("expected Compile() to fail on invalid brain")
	}
	if _, err := os.Stat(outDir); !os.IsNotExist(err) {
		t.Fatalf("expected output dir %q not to be created on validation failure", outDir)
	}
}

func TestCompile_GeneratesProjectBundles(t *testing.T) {
	brainDir := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "dist")
	writeFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Acme Brain\n\nStandards.\n")
	writeFile(t, filepath.Join(brainDir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
	writeFile(t, filepath.Join(brainDir, "projects", "demo-app", "STATUS.md"), "# Project Status: demo-app\n\nFinish billing.\n")

	res, err := Compile(brainDir, outDir)
	if err != nil {
		t.Fatalf("Compile() error: %v", err)
	}
	projPath, ok := res.ProjectFiles["demo-app"]
	if !ok {
		t.Fatalf("expected ProjectFiles[demo-app], got %+v", res.ProjectFiles)
	}
	projBytes, err := os.ReadFile(projPath)
	if err != nil {
		t.Fatal(err)
	}
	projText := string(projBytes)
	if !strings.Contains(projText, "# Acme Brain") || !strings.Contains(projText, "Finish billing.") {
		t.Fatalf("compiled project bundle missing brain or project content:\n%s", projText)
	}
	llmsBytes, err := os.ReadFile(res.LLMsTxt)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(llmsBytes), "[demo-app](projects/demo-app.md)") {
		t.Fatalf("llms.txt missing project link:\n%s", string(llmsBytes))
	}
}

func TestCompileBrain_ReusesValidatedBrainAndProjectNames(t *testing.T) {
	brainDir := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "dist")
	writeFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Acme Brain\n\nStandards.\n")
	writeFile(t, filepath.Join(brainDir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
	writeFile(t, filepath.Join(brainDir, "projects", "demo-app", "STATUS.md"), "# Project Status: demo-app\n\nShip v1.\n")

	brain, valErrs, err := skill.ValidateBrainDir(brainDir)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("ValidateBrainDir() failed: err=%v valErrs=%v", err, valErrs)
	}

	validateCalls := 0
	prev := skill.OnValidateBrainDir
	skill.OnValidateBrainDir = func(string) { validateCalls++ }
	t.Cleanup(func() { skill.OnValidateBrainDir = prev })

	res, err := CompileBrain(brain, outDir)
	if err != nil {
		t.Fatalf("CompileBrain() error: %v", err)
	}
	if validateCalls != 0 {
		t.Fatalf("expected CompileBrain to perform 0 ValidateBrainDir calls, got %d", validateCalls)
	}
	if _, ok := res.ProjectFiles["demo-app"]; !ok {
		t.Fatalf("expected demo-app in ProjectFiles, got %+v", res.ProjectFiles)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
