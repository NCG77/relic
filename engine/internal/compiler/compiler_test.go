package compiler

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/project"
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

func TestCompile_RejectsSymlinkedOutputs(t *testing.T) {
	const canaryContent = "ORIGINAL_INERT_CANARY_MARKER\n"

	newBrain := func(t *testing.T) string {
		t.Helper()
		brainDir := t.TempDir()
		writeFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Acme Brain\n\nStandards.\n")
		writeFile(t, filepath.Join(brainDir, "skills", "alpha", "SKILL.md"), "---\n"+
			"name: alpha\n"+
			"description: Alpha skill.\n"+
			"profiles: [core]\n"+
			"---\n\n# Alpha\n")
		writeFile(t, filepath.Join(brainDir, "projects", "demo-app", "STATUS.md"), "# Project Status: demo-app\n\nShip v1.\n")
		return brainDir
	}

	symlinkOrSkip := func(t *testing.T, target, link string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}
	}

	t.Run("symlinked dist directory", func(t *testing.T) {
		brainDir := newBrain(t)
		outsideDir := t.TempDir()
		canary := filepath.Join(outsideDir, "brain-full.md")
		writeFile(t, canary, canaryContent)

		workDir := t.TempDir()
		distLink := filepath.Join(workDir, "dist")
		symlinkOrSkip(t, outsideDir, distLink)

		for _, outArg := range []string{distLink, distLink + string(os.PathSeparator)} {
			if _, err := Compile(brainDir, outArg); err == nil || !strings.Contains(err.Error(), "symlink") {
				t.Fatalf("Compile(%q) error = %v, want symlink error", outArg, err)
			}
		}
		got, err := os.ReadFile(canary)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != canaryContent {
			t.Fatalf("canary modified: got %q, want %q", string(got), canaryContent)
		}
	})

	t.Run("dangling symlink dist directory", func(t *testing.T) {
		brainDir := newBrain(t)
		workDir := t.TempDir()
		danglingTarget := filepath.Join(t.TempDir(), "does-not-exist")
		distLink := filepath.Join(workDir, "dist")
		symlinkOrSkip(t, danglingTarget, distLink)

		if _, err := Compile(brainDir, distLink); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("Compile() error = %v, want symlink error", err)
		}
		if _, err := os.Stat(danglingTarget); !os.IsNotExist(err) {
			t.Fatalf("expected dangling target not to be created, stat err = %v", err)
		}
	})

	t.Run("symlinked intermediate directory in relative nested outDir", func(t *testing.T) {
		brainDir := newBrain(t)
		outsideDir := t.TempDir()
		workDir := t.TempDir()
		symlinkOrSkip(t, outsideDir, filepath.Join(workDir, "nested"))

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

		if _, err := Compile(brainDir, filepath.Join("nested", "sub", "dist")); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("Compile() error = %v, want symlink error", err)
		}
		if _, err := os.Stat(filepath.Join(outsideDir, "sub")); !os.IsNotExist(err) {
			t.Fatalf("expected outsideDir/sub not to be created, stat err = %v", err)
		}
	})

	t.Run("symlinked profiles directory", func(t *testing.T) {
		brainDir := newBrain(t)
		outsideDir := t.TempDir()
		canary := filepath.Join(outsideDir, "core.md")
		writeFile(t, canary, canaryContent)

		outDir := filepath.Join(t.TempDir(), "dist")
		symlinkOrSkip(t, outsideDir, filepath.Join(outDir, "profiles"))

		if _, err := Compile(brainDir, outDir); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("Compile() error = %v, want symlink error", err)
		}
		got, err := os.ReadFile(canary)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != canaryContent {
			t.Fatalf("canary modified: got %q, want %q", string(got), canaryContent)
		}
	})

	t.Run("symlinked projects directory", func(t *testing.T) {
		brainDir := newBrain(t)
		outsideDir := t.TempDir()
		canary := filepath.Join(outsideDir, "demo-app.md")
		writeFile(t, canary, canaryContent)

		outDir := filepath.Join(t.TempDir(), "dist")
		symlinkOrSkip(t, outsideDir, filepath.Join(outDir, "projects"))

		if _, err := Compile(brainDir, outDir); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("Compile() error = %v, want symlink error", err)
		}
		got, err := os.ReadFile(canary)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != canaryContent {
			t.Fatalf("canary modified: got %q, want %q", string(got), canaryContent)
		}
	})

	fileCases := []struct {
		name    string
		relPath string
	}{
		{name: "brain-full.md", relPath: "brain-full.md"},
		{name: "llms.txt", relPath: "llms.txt"},
		{name: "profiles/core.md", relPath: filepath.Join("profiles", "core.md")},
		{name: "projects/demo-app.md", relPath: filepath.Join("projects", "demo-app.md")},
	}

	for _, tc := range fileCases {
		t.Run("symlinked "+tc.name, func(t *testing.T) {
			brainDir := newBrain(t)
			outsideCanary := filepath.Join(t.TempDir(), "outside-canary.txt")
			writeFile(t, outsideCanary, canaryContent)

			outDir := filepath.Join(t.TempDir(), "dist")
			symlinkOrSkip(t, outsideCanary, filepath.Join(outDir, tc.relPath))

			if _, err := Compile(brainDir, outDir); err == nil || !strings.Contains(err.Error(), "symlink") {
				t.Fatalf("Compile() error = %v, want symlink error", err)
			}
			got, err := os.ReadFile(outsideCanary)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != canaryContent {
				t.Fatalf("canary %q modified: got %q, want %q", tc.name, string(got), canaryContent)
			}
		})
	}

	t.Run("dangling symlink output file", func(t *testing.T) {
		brainDir := newBrain(t)
		danglingTarget := filepath.Join(t.TempDir(), "should-not-exist.txt")
		outDir := filepath.Join(t.TempDir(), "dist")
		symlinkOrSkip(t, danglingTarget, filepath.Join(outDir, "brain-full.md"))

		if _, err := Compile(brainDir, outDir); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("Compile() error = %v, want symlink error", err)
		}
		if _, err := os.Stat(danglingTarget); !os.IsNotExist(err) {
			t.Fatalf("expected dangling target not to be created, stat err = %v", err)
		}
	})

	t.Run("directory blocking output file", func(t *testing.T) {
		brainDir := newBrain(t)
		outDir := filepath.Join(t.TempDir(), "dist")
		if err := os.MkdirAll(filepath.Join(outDir, "brain-full.md"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := Compile(brainDir, outDir); err == nil || !strings.Contains(err.Error(), "directory") {
			t.Fatalf("Compile() error = %v, want directory error", err)
		}
	})

	t.Run("regular file blocking output directory", func(t *testing.T) {
		brainDir := newBrain(t)
		outDir := filepath.Join(t.TempDir(), "dist")
		writeFile(t, outDir, "not a dir")
		if _, err := Compile(brainDir, outDir); err == nil || !strings.Contains(err.Error(), "not a directory") {
			t.Fatalf("Compile() error = %v, want not a directory error", err)
		}
	})

	t.Run("recompiling overwrites existing regular files", func(t *testing.T) {
		brainDir := newBrain(t)
		outDir := filepath.Join(t.TempDir(), "dist")
		if _, err := Compile(brainDir, outDir); err != nil {
			t.Fatalf("first Compile() error: %v", err)
		}
		res, err := Compile(brainDir, outDir)
		if err != nil {
			t.Fatalf("second Compile() error: %v", err)
		}
		data, err := os.ReadFile(res.BrainFull)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "# Acme Brain") {
			t.Fatalf("unexpected brain-full.md content after recompile:\n%s", string(data))
		}
	})
}

func TestCompile_RejectsReservedRelicMarkersInProjectDocs(t *testing.T) {
	cases := []struct {
		name    string
		docFile string
		marker  string
	}{
		{name: "STATUS.md end marker", docFile: "STATUS.md", marker: "<!-- relic:end -->"},
		{name: "PLAN.md start marker", docFile: "PLAN.md", marker: "<!-- relic:start -->"},
		{name: "DECISIONS.md end marker", docFile: "DECISIONS.md", marker: "<!-- relic:end -->"},
		{name: "STYLE.md start marker", docFile: "STYLE.md", marker: "<!-- relic:start -->"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			brainDir := t.TempDir()
			outDir := filepath.Join(t.TempDir(), "dist")
			writeFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Acme Brain\n\nStandards.\n")
			writeFile(t, filepath.Join(brainDir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")
			writeFile(t, filepath.Join(brainDir, "projects", "demo-app", tc.docFile), "# Doc\n"+tc.marker+"\nCANARY\n")

			_, err := Compile(brainDir, outDir)
			if err == nil {
				t.Fatalf("expected Compile() to reject reserved Relic marker in %s", tc.docFile)
			}
			if !strings.Contains(err.Error(), "reserved Relic markers") {
				t.Fatalf("expected reserved Relic markers error, got: %v", err)
			}
			if _, statErr := os.Stat(filepath.Join(outDir, "projects", "demo-app.md")); !os.IsNotExist(statErr) {
				t.Fatalf("expected projects/demo-app.md not to be written when %s contains reserved marker", tc.docFile)
			}
		})
	}
}

func TestCompile_ReadsEachProjectFileOnce(t *testing.T) {
	brainDir := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "dist")
	writeFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Acme Brain\n\nStandards.\n")
	writeFile(t, filepath.Join(brainDir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")

	statusPath := filepath.Join(brainDir, "projects", "demo-app", "STATUS.md")
	writeFile(t, statusPath, "# Status\n\nShip v1.\n")

	// On non-root Unix, make STATUS.md unreadable before Compile starts so any
	// eager read during ValidateBrainDir would fail before readProjectFunc runs.
	lockedForValidation := false
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		if err := os.Chmod(statusPath, 0o000); err == nil {
			lockedForValidation = true
			t.Cleanup(func() {
				_ = os.Chmod(statusPath, 0o644)
			})
		}
	}

	origRead := readProjectFunc
	t.Cleanup(func() {
		readProjectFunc = origRead
	})

	readCounts := make(map[string]int)
	readProjectFunc = func(dir, slug string) (*project.Context, bool, error) {
		readCounts[slug]++
		if lockedForValidation && slug == "demo-app" {
			if err := os.Chmod(statusPath, 0o644); err != nil {
				return nil, false, err
			}
		}
		return origRead(dir, slug)
	}

	res, err := Compile(brainDir, outDir)
	if err != nil {
		t.Fatalf("Compile() error: %v", err)
	}
	if readCounts["demo-app"] != 1 {
		t.Fatalf("expected demo-app to be read exactly once, got %d", readCounts["demo-app"])
	}
	if _, ok := res.ProjectFiles["demo-app"]; !ok {
		t.Fatalf("expected compiled project file for demo-app, got %+v", res.ProjectFiles)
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
