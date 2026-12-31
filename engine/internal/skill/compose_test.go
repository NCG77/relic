package skill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompose_MultiLayerPrecedenceAndOverrides(t *testing.T) {
	primaryDir := t.TempDir()
	writeTestFile(t, filepath.Join(primaryDir, "AGENTS.md"), "# Personal Brain\n\nPersonal standards.\n")
	writeTestFile(t, filepath.Join(primaryDir, "STYLE.md"), "# Personal Coding Style\n\n## General\n- Prefer small functions.\n")
	writeTestFile(t, filepath.Join(primaryDir, "skills", "shared", "SKILL.md"), "---\nname: shared\ndescription: Primary shared skill.\nprofiles: [coding]\n---\n\n# Primary Shared\n")
	writeTestFile(t, filepath.Join(primaryDir, "skills", "personal-only", "SKILL.md"), "---\nname: personal-only\ndescription: Only in primary.\n---\n\n# Personal Only\n")

	teamDir := filepath.Join(t.TempDir(), "team-pack")
	writeTestFile(t, filepath.Join(teamDir, "AGENTS.md"), "# Team Standards\n\nFollow team conventions.\n")
	writeTestFile(t, filepath.Join(teamDir, "STYLE.md"), "# Team Style\n\n## Go\n- Wrap errors with %w.\n")
	writeTestFile(t, filepath.Join(teamDir, "skills", "shared", "SKILL.md"), "---\nname: shared\ndescription: Team shared skill.\n---\n\n# Team Shared\n")
	writeTestFile(t, filepath.Join(teamDir, "skills", "deploy", "SKILL.md"), "---\nname: deploy\ndescription: Team deploy skill.\nprofiles: [ops]\n---\n\n# Team Deploy\n")

	frameworkDir := filepath.Join(t.TempDir(), "go-pack")
	// Skills-only pack (no AGENTS.md or STYLE.md).
	writeTestFile(t, filepath.Join(frameworkDir, "skills", "shared", "SKILL.md"), "---\nname: shared\ndescription: Framework shared skill.\n---\n\n# Framework Shared\n")
	writeTestFile(t, filepath.Join(frameworkDir, "skills", "deploy", "SKILL.md"), "---\nname: deploy\ndescription: Framework deploy skill.\n---\n\n# Framework Deploy\n")
	writeTestFile(t, filepath.Join(frameworkDir, "skills", "go-testing", "SKILL.md"), "---\nname: go-testing\ndescription: Go table-driven testing.\nprofiles: [coding]\n---\n\n# Go Testing\n")

	primary, valErrs, err := ValidateBrainDir(primaryDir)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("ValidateBrainDir(primary) failed: err=%v valErrs=%v", err, valErrs)
	}

	composed, compValErrs, err := Compose(primary, []LayerSpec{
		{Name: "team-pack", Dir: teamDir},
		{Name: "go-pack", Dir: frameworkDir},
	})
	if err != nil || len(compValErrs) > 0 {
		t.Fatalf("Compose() failed: err=%v valErrs=%v", err, compValErrs)
	}

	// Primary brain itself must remain unmutated.
	if len(primary.Layers) != 0 || len(primary.Skills) != 2 {
		t.Fatalf("primary brain was mutated: layers=%d skills=%d", len(primary.Layers), len(primary.Skills))
	}

	// Precedence order: primary > team-pack > go-pack.
	prec := composed.LayerPrecedence()
	if strings.Join(prec, " > ") != "primary > team-pack > go-pack" {
		t.Fatalf("LayerPrecedence() = %v", prec)
	}

	// Effective skills: deploy (team-pack), go-testing (go-pack), personal-only (primary), shared (primary).
	if len(composed.Skills) != 4 {
		t.Fatalf("expected 4 composed skills, got %d", len(composed.Skills))
	}
	byName := make(map[string]*Skill, len(composed.Skills))
	for _, s := range composed.Skills {
		byName[s.Name] = s
	}

	if got := byName["shared"]; got.LayerName != PrimaryLayerName || !strings.Contains(got.Body, "Primary Shared") {
		t.Fatalf("expected primary to win for 'shared', got layer=%q body=%q", got.LayerName, got.Body)
	}
	if got := byName["deploy"]; got.LayerName != "team-pack" || !strings.Contains(got.Body, "Team Deploy") {
		t.Fatalf("expected team-pack to win for 'deploy', got layer=%q body=%q", got.LayerName, got.Body)
	}
	if got := byName["go-testing"]; got.LayerName != "go-pack" || got.LayerDir != frameworkDir {
		t.Fatalf("expected go-pack to own 'go-testing', got layer=%q dir=%q", got.LayerName, got.LayerDir)
	}
	if got := byName["personal-only"]; got.LayerName != PrimaryLayerName {
		t.Fatalf("expected primary to own 'personal-only', got layer=%q", got.LayerName)
	}

	// Overrides recorded deterministically.
	if len(composed.Overrides) != 3 {
		t.Fatalf("expected 3 overrides, got %+v", composed.Overrides)
	}
	if got := strings.Join(composed.OverridesForSkill("shared"), ","); got != "go-pack,team-pack" {
		t.Fatalf("OverridesForSkill(shared) = %q, want go-pack,team-pack", got)
	}
	if got := strings.Join(composed.OverridesForSkill("deploy"), ","); got != "go-pack" {
		t.Fatalf("OverridesForSkill(deploy) = %q, want go-pack", got)
	}

	// CombinedInstructions merges primary + team-pack (and skips empty go-pack instructions).
	combined := composed.CombinedInstructions()
	if !strings.Contains(combined, "# Personal Brain") ||
		!strings.Contains(combined, "Prefer small functions.") ||
		!strings.Contains(combined, "## Overlay Layer: team-pack (read-only)") ||
		!strings.Contains(combined, "Follow team conventions.") ||
		!strings.Contains(combined, "Wrap errors with %w.") {
		t.Fatalf("CombinedInstructions() missing expected sections:\n%s", combined)
	}
	if strings.Contains(combined, "## Overlay Layer: go-pack") {
		t.Fatalf("expected skills-only go-pack not to emit empty overlay instruction block:\n%s", combined)
	}
	// Primary instructions must come before overlay instructions.
	if strings.Index(combined, "# Personal Brain") > strings.Index(combined, "## Overlay Layer: team-pack") {
		t.Fatalf("expected primary instructions before overlay layer:\n%s", combined)
	}
}

func TestValidateLayerDir_PartialPacksAndValidationErrors(t *testing.T) {
	t.Run("style-only pack is valid", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "STYLE.md"), "# Style Pack\n\n## General\n- Use gofmt.\n")
		layer, valErrs, err := ValidateLayerDir(dir)
		if err != nil || len(valErrs) > 0 {
			t.Fatalf("expected style-only layer to be valid: err=%v valErrs=%v", err, valErrs)
		}
		if !strings.Contains(layer.StyleMD, "Use gofmt.") {
			t.Fatalf("unexpected StyleMD: %q", layer.StyleMD)
		}
	})

	t.Run("agents-only pack is valid", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Agents Pack\n\nRules.\n")
		layer, valErrs, err := ValidateLayerDir(dir)
		if err != nil || len(valErrs) > 0 {
			t.Fatalf("expected agents-only layer to be valid: err=%v valErrs=%v", err, valErrs)
		}
		if !strings.Contains(layer.AgentsMD, "Rules.") {
			t.Fatalf("unexpected AgentsMD: %q", layer.AgentsMD)
		}
	})

	t.Run("empty directory fails validation", func(t *testing.T) {
		dir := t.TempDir()
		_, valErrs, err := ValidateLayerDir(dir)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(valErrs) == 0 || !strings.Contains(valErrs[0].Message, "at least one of AGENTS.md, STYLE.md, or skills/") {
			t.Fatalf("expected empty layer validation error, got %v", valErrs)
		}
	})

	t.Run("missing directory returns error", func(t *testing.T) {
		_, _, err := ValidateLayerDir(filepath.Join(t.TempDir(), "does-not-exist"))
		if err == nil {
			t.Fatal("expected error for missing layer directory")
		}
	})

	t.Run("reserved relic marker rejected", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "# Pack\n\n<!-- relic:start -->\n")
		_, valErrs, err := ValidateLayerDir(dir)
		if err != nil || len(valErrs) == 0 || !strings.Contains(valErrs[0].Message, "reserved Relic markers") {
			t.Fatalf("expected reserved marker error, got err=%v valErrs=%v", err, valErrs)
		}
	})

	t.Run("control characters in path rejected", func(t *testing.T) {
		if _, _, err := ValidateLayerDir("/tmp/bad\x00path"); err == nil {
			t.Fatal("expected error for NUL byte in layer path")
		}
	})
}

func TestValidateLayerDir_RejectsSymlinks(t *testing.T) {
	outside := t.TempDir()
	writeTestFile(t, filepath.Join(outside, "AGENTS.md"), "# Outside\n")
	writeTestFile(t, filepath.Join(outside, "SKILL.md"), "---\nname: evil\ndescription: Evil.\n---\n\n# Evil\n")

	t.Run("symlinked layer root rejected", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "link-layer")
		if err := os.Symlink(outside, link); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if _, _, err := ValidateLayerDir(link); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("expected symlink error for layer root, got %v", err)
		}
	})

	t.Run("symlinked skill directory rejected", func(t *testing.T) {
		layerDir := t.TempDir()
		skillsDir := filepath.Join(layerDir, "skills")
		if err := os.MkdirAll(skillsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(skillsDir, "evil")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		_, valErrs, err := ValidateLayerDir(layerDir)
		if err != nil || len(valErrs) == 0 || !strings.Contains(valErrs[0].Message, "symlink") {
			t.Fatalf("expected symlink validation error for skill dir, got err=%v valErrs=%v", err, valErrs)
		}
	})

	t.Run("symlinked AGENTS.md rejected", func(t *testing.T) {
		layerDir := t.TempDir()
		if err := os.Symlink(filepath.Join(outside, "AGENTS.md"), filepath.Join(layerDir, "AGENTS.md")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		_, valErrs, err := ValidateLayerDir(layerDir)
		if err != nil || len(valErrs) == 0 || !strings.Contains(valErrs[0].Message, "symlink") {
			t.Fatalf("expected symlink validation error for AGENTS.md, got err=%v valErrs=%v", err, valErrs)
		}
	})
}

func TestCompose_RejectsDuplicateAndSelfLayersAndDisambiguatesNames(t *testing.T) {
	primaryDir := t.TempDir()
	writeTestFile(t, filepath.Join(primaryDir, "AGENTS.md"), "# Primary\n")
	if err := os.MkdirAll(filepath.Join(primaryDir, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	primary, valErrs, err := ValidateBrainDir(primaryDir)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("ValidateBrainDir failed: %v %v", err, valErrs)
	}

	// Self-layer rejected.
	if _, _, err := Compose(primary, []LayerSpec{{Dir: primaryDir}}); err == nil || !strings.Contains(err.Error(), "primary brain") {
		t.Fatalf("expected error when composing primary as overlay, got %v", err)
	}

	// Duplicate layer rejected.
	packA := filepath.Join(t.TempDir(), "pack")
	writeTestFile(t, filepath.Join(packA, "STYLE.md"), "# Pack A\n")
	if _, _, err := Compose(primary, []LayerSpec{{Dir: packA}, {Dir: packA}}); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate layer error, got %v", err)
	}

	// Two distinct directories with the same basename get deterministic distinct names.
	packB := filepath.Join(t.TempDir(), "pack")
	writeTestFile(t, filepath.Join(packB, "STYLE.md"), "# Pack B\n")
	composed, compErrs, err := Compose(primary, []LayerSpec{{Dir: packA}, {Dir: packB}})
	if err != nil || len(compErrs) > 0 {
		t.Fatalf("Compose() error=%v valErrs=%v", err, compErrs)
	}
	if composed.Layers[0].Name != "pack" || composed.Layers[1].Name != "pack#2" {
		t.Fatalf("unexpected disambiguated layer names: %q, %q", composed.Layers[0].Name, composed.Layers[1].Name)
	}
}
