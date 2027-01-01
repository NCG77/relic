package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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

func TestCompile_MirrorsSkillsAndResolvesAllLLMsTxtLinks(t *testing.T) {
	brainDir := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "dist")

	writeFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Starter Brain\n\nComplete static bundle.\n")
	writeFile(t, filepath.Join(brainDir, "STYLE.md"), "# Personal Coding Style\n\n- Keep functions small.\n")

	const summaryTemplate = "## Summary\n\n- What changed\n"
	const docStyle = "# Doc Style\n\nLead with purpose.\n"
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00}

	writeFile(t, filepath.Join(brainDir, "skills", "change-summary", "SKILL.md"), "---\n"+
		"name: change-summary\n"+
		"description: Summarize changes.\n"+
		"profiles: [review]\n"+
		"---\n\n# Change Summary\n\nUse assets/summary-template.md.\n")
	writeFile(t, filepath.Join(brainDir, "skills", "change-summary", "assets", "summary-template.md"), summaryTemplate)
	if err := os.WriteFile(filepath.Join(brainDir, "skills", "change-summary", "assets", "diagram.png"), pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(brainDir, "skills", "change-summary", "scripts", "run.sh"), "#!/bin/sh\necho hi\n")
	writeFile(t, filepath.Join(brainDir, "skills", "change-summary", "assets", "evil.py"), "print('blocked')\n")
	writeFile(t, filepath.Join(brainDir, "skills", "change-summary", "assets", "shebang.txt"), "#!/bin/sh\necho blocked\n")

	writeFile(t, filepath.Join(brainDir, "skills", "docs-over-comments", "SKILL.md"), "---\n"+
		"name: docs-over-comments\n"+
		"description: Write docs.\n"+
		"profiles: [docs]\n"+
		"---\n\n# Docs Over Comments\n\nFollow references/doc-style.md.\n")
	writeFile(t, filepath.Join(brainDir, "skills", "docs-over-comments", "references", "doc-style.md"), docStyle)

	writeFile(t, filepath.Join(brainDir, "skills", "manual-ops", "SKILL.md"), "---\n"+
		"name: manual-ops\n"+
		"description: Manual runbook.\n"+
		"disable-model-invocation: true\n"+
		"---\n\n# Manual Ops\n")

	writeFile(t, filepath.Join(brainDir, "projects", "demo", "STATUS.md"), "# Status\n\nReady.\n")

	res, err := Compile(brainDir, outDir)
	if err != nil {
		t.Fatalf("Compile() error: %v", err)
	}

	// Verify copied skill files and exact companion contents.
	gotTemplate, err := os.ReadFile(filepath.Join(outDir, "skills", "change-summary", "assets", "summary-template.md"))
	if err != nil {
		t.Fatalf("missing compiled summary-template.md: %v", err)
	}
	if string(gotTemplate) != summaryTemplate {
		t.Fatalf("summary-template.md = %q, want %q", string(gotTemplate), summaryTemplate)
	}
	gotDocStyle, err := os.ReadFile(filepath.Join(outDir, "skills", "docs-over-comments", "references", "doc-style.md"))
	if err != nil {
		t.Fatalf("missing compiled doc-style.md: %v", err)
	}
	if string(gotDocStyle) != docStyle {
		t.Fatalf("doc-style.md = %q, want %q", string(gotDocStyle), docStyle)
	}
	gotPNG, err := os.ReadFile(filepath.Join(outDir, "skills", "change-summary", "assets", "diagram.png"))
	if err != nil || string(gotPNG) != string(pngBytes) {
		t.Fatalf("compiled diagram.png mismatch: err=%v len=%d", err, len(gotPNG))
	}
	if _, err := os.Stat(filepath.Join(outDir, "skills", "manual-ops", "SKILL.md")); err != nil {
		t.Fatalf("expected manual-only skill to be mirrored for llms.txt link: %v", err)
	}

	// Verify blocked scripts and disallowed files were skipped.
	for _, blocked := range []string{
		filepath.Join(outDir, "skills", "change-summary", "scripts"),
		filepath.Join(outDir, "skills", "change-summary", "assets", "evil.py"),
		filepath.Join(outDir, "skills", "change-summary", "assets", "shebang.txt"),
	} {
		if _, err := os.Stat(blocked); !os.IsNotExist(err) {
			t.Errorf("blocked path %q must not be copied by Compile()", blocked)
		}
	}

	// Verify every Markdown link in llms.txt resolves to a real file in outDir.
	llmsData, err := os.ReadFile(res.LLMsTxt)
	if err != nil {
		t.Fatal(err)
	}
	linkCount := 0
	for _, line := range strings.Split(string(llmsData), "\n") {
		idx := strings.Index(line, "](")
		if idx < 0 {
			continue
		}
		rest := line[idx+2:]
		end := strings.Index(rest, ")")
		if end <= 0 {
			continue
		}
		target := rest[:end]
		linkCount++
		fullTarget := filepath.Join(outDir, filepath.FromSlash(target))
		info, statErr := os.Stat(fullTarget)
		if statErr != nil || info.IsDir() {
			t.Errorf("llms.txt link %q does not resolve to a file (err=%v)", target, statErr)
		}
	}
	if linkCount < 6 {
		t.Fatalf("expected at least 6 links in llms.txt, found %d:\n%s", linkCount, string(llmsData))
	}
}

func TestCompile_RejectsSymlinkInSkillSourceAndSkillsOutput(t *testing.T) {
	t.Run("symlink inside source skill directory", func(t *testing.T) {
		brainDir := t.TempDir()
		outDir := filepath.Join(t.TempDir(), "dist")
		writeFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Brain\n")
		writeFile(t, filepath.Join(brainDir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")

		outside := filepath.Join(t.TempDir(), "secret.md")
		writeFile(t, outside, "SECRET")
		if err := os.Symlink(outside, filepath.Join(brainDir, "skills", "alpha", "assets-link.md")); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}

		if _, err := Compile(brainDir, outDir); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("Compile() error = %v, want symlink error", err)
		}
		if _, err := os.Stat(outDir); !os.IsNotExist(err) {
			t.Fatalf("expected outDir not to be created when source skill contains symlink")
		}
	})

	t.Run("symlinked outDir/skills directory", func(t *testing.T) {
		brainDir := t.TempDir()
		outDir := filepath.Join(t.TempDir(), "dist")
		outsideDir := t.TempDir()
		writeFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Brain\n")
		writeFile(t, filepath.Join(brainDir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\n---\n\n# Alpha\n")

		if err := os.MkdirAll(outDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideDir, filepath.Join(outDir, "skills")); err != nil {
			t.Skipf("symlink creation unavailable: %v", err)
		}

		if _, err := Compile(brainDir, outDir); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("Compile() error = %v, want symlink error", err)
		}
		if _, err := os.Stat(filepath.Join(outsideDir, "alpha")); !os.IsNotExist(err) {
			t.Fatalf("expected outsideDir not to be written through symlinked skills/")
		}
	})
}

func TestCompile_PrunesStaleOutputsAndPreservesUserFiles(t *testing.T) {
	brainDir := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "dist")

	writeFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Acme Brain\n\nRules.\n")
	writeFile(t, filepath.Join(brainDir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Alpha.\nprofiles: [core, review]\n---\n\n# Alpha\n")
	writeFile(t, filepath.Join(brainDir, "skills", "alpha", "assets", "keep.md"), "keep\n")
	writeFile(t, filepath.Join(brainDir, "skills", "alpha", "old-assets", "drop.md"), "drop\n")
	writeFile(t, filepath.Join(brainDir, "skills", "beta", "SKILL.md"), "---\nname: beta\ndescription: Beta.\nprofiles: [docs]\n---\n\n# Beta\n")
	writeFile(t, filepath.Join(brainDir, "projects", "proj-a", "STATUS.md"), "# Proj A\n\nActive.\n")
	writeFile(t, filepath.Join(brainDir, "projects", "proj-b", "STATUS.md"), "# Proj B\n\nOld.\n")

	if _, err := Compile(brainDir, outDir); err != nil {
		t.Fatalf("first Compile() error: %v", err)
	}

	// Add user-created files outside Relic's managed output subdirectories.
	writeFile(t, filepath.Join(outDir, "CNAME"), "brain.example.com\n")
	writeFile(t, filepath.Join(outDir, "custom", "index.html"), "<h1>Custom</h1>\n")

	// Remove beta skill (and docs profile), proj-b project, and alpha/old-assets/drop.md.
	if err := os.RemoveAll(filepath.Join(brainDir, "skills", "beta")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(brainDir, "projects", "proj-b")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(brainDir, "skills", "alpha", "old-assets")); err != nil {
		t.Fatal(err)
	}

	if _, err := Compile(brainDir, outDir); err != nil {
		t.Fatalf("second Compile() error: %v", err)
	}

	for _, stale := range []string{
		filepath.Join(outDir, "profiles", "docs.md"),
		filepath.Join(outDir, "projects", "proj-b.md"),
		filepath.Join(outDir, "skills", "beta"),
		filepath.Join(outDir, "skills", "alpha", "old-assets"),
	} {
		if _, err := os.Stat(stale); !os.IsNotExist(err) {
			t.Errorf("stale output %q should have been pruned", stale)
		}
	}
	for _, kept := range []string{
		filepath.Join(outDir, "profiles", "core.md"),
		filepath.Join(outDir, "projects", "proj-a.md"),
		filepath.Join(outDir, "skills", "alpha", "SKILL.md"),
		filepath.Join(outDir, "skills", "alpha", "assets", "keep.md"),
		filepath.Join(outDir, "CNAME"),
		filepath.Join(outDir, "custom", "index.html"),
	} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("expected %q to be preserved: %v", kept, err)
		}
	}

	// Now remove all skills and projects (leaving an empty skills/ dir); empty managed subdirs should be removed while user files remain.
	if err := os.RemoveAll(filepath.Join(brainDir, "skills", "alpha")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(brainDir, "projects")); err != nil {
		t.Fatal(err)
	}

	if _, err := Compile(brainDir, outDir); err != nil {
		t.Fatalf("third Compile() error: %v", err)
	}
	for _, emptyDir := range []string{
		filepath.Join(outDir, "profiles"),
		filepath.Join(outDir, "projects"),
		filepath.Join(outDir, "skills"),
	} {
		if _, err := os.Stat(emptyDir); !os.IsNotExist(err) {
			t.Errorf("empty generated directory %q should have been removed", emptyDir)
		}
	}
	for _, userFile := range []string{
		filepath.Join(outDir, "CNAME"),
		filepath.Join(outDir, "custom", "index.html"),
	} {
		if _, err := os.Stat(userFile); err != nil {
			t.Errorf("user-created file %q must not be deleted: %v", userFile, err)
		}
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
