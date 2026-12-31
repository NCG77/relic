package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCLI_LayerManagementStatusValidateCompileSyncAndReadOnlyEnforcement(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	// Create primary personal brain.
	primaryDir := filepath.Join(t.TempDir(), "personal-brain")
	writeFile(t, filepath.Join(primaryDir, "AGENTS.md"), "# Personal Brain\n\nPersonal engineering standards.\n")
	writeFile(t, filepath.Join(primaryDir, "STYLE.md"), "# Personal Coding Style\n\n## General\n- Prefer early returns.\n")
	writeFile(t, filepath.Join(primaryDir, "skills", "review", "SKILL.md"), "---\nname: review\ndescription: Personal code review.\nprofiles: [review]\n---\n\n# Personal Review\n")
	initGitRepo(t, primaryDir)

	// Create overlay layer 1: team-pack (conflicts with 'review' and 'deploy').
	teamDir := filepath.Join(t.TempDir(), "team-pack")
	teamAgentsOrig := "# Team Pack\n\nTeam engineering rules.\n"
	teamStyleOrig := "# Team Style\n\n## Go\n- Always pass context.Context first.\n"
	writeFile(t, filepath.Join(teamDir, "AGENTS.md"), teamAgentsOrig)
	writeFile(t, filepath.Join(teamDir, "STYLE.md"), teamStyleOrig)
	writeFile(t, filepath.Join(teamDir, "skills", "review", "SKILL.md"), "---\nname: review\ndescription: Team code review.\nprofiles: [review]\n---\n\n# Team Review\n")
	writeFile(t, filepath.Join(teamDir, "skills", "deploy", "SKILL.md"), "---\nname: deploy\ndescription: Team deployment checklist.\nprofiles: [ops]\n---\n\n# Team Deploy\n")

	// Create overlay layer 2: go-pack (skills-only pack, conflicts with 'deploy').
	goPackDir := filepath.Join(t.TempDir(), "go-pack")
	writeFile(t, filepath.Join(goPackDir, "skills", "deploy", "SKILL.md"), "---\nname: deploy\ndescription: Generic deploy.\n---\n\n# Generic Deploy\n")
	writeFile(t, filepath.Join(goPackDir, "skills", "go-bench", "SKILL.md"), "---\nname: go-bench\ndescription: Go benchmark guide.\nprofiles: [coding]\n---\n\n# Go Bench\n")

	var stdout, stderr bytes.Buffer

	// Activate primary brain.
	if code := run([]string{"use", primaryDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: code=%d stderr=%s", code, stderr.String())
	}

	// Add team-pack via `relic layer add`.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"layer", "add", teamDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("layer add team-pack failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `Added read-only layer "team-pack"`) {
		t.Fatalf("unexpected layer add output: %s", stdout.String())
	}

	// Adding active primary brain as layer must fail.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"layer", "add", primaryDir}, &stdout, &stderr); code == 0 {
		t.Fatalf("expected error adding primary brain as overlay layer")
	}

	// Adding duplicate layer must fail.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"layer", "add", teamDir}, &stdout, &stderr); code == 0 {
		t.Fatalf("expected error adding duplicate overlay layer")
	}

	// Add go-pack via `pack` alias with custom alias name.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"pack", "add", goPackDir, "--name", "go-framework"}, &stdout, &stderr); code != 0 {
		t.Fatalf("pack add go-pack failed: code=%d stderr=%s", code, stderr.String())
	}

	// `relic layer list` shows deterministic precedence order.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"layer", "list"}, &stdout, &stderr); code != 0 {
		t.Fatalf("layer list failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "precedence: primary > team-pack > go-framework") {
		t.Fatalf("unexpected layer list output:\n%s", stdout.String())
	}

	// `relic status` surfaces layers, precedence, skill origins, and overrides.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"status"}, &stdout, &stderr); code != 0 {
		t.Fatalf("status failed: code=%d stderr=%s", code, stderr.String())
	}
	statusOut := stdout.String()
	for _, want := range []string{
		"Layers (2, read-only, precedence: primary > team-pack > go-framework):",
		"1 from overlay layer(s)",
		"review [review] (layer: primary, overrides: team-pack)",
		"deploy [ops] (layer: team-pack, overrides: go-framework)",
		"go-bench [coding] (layer: go-framework)",
		"Overrides (2):",
		"review: primary overrides team-pack",
		"deploy: team-pack overrides go-framework",
	} {
		if !strings.Contains(statusOut, want) {
			t.Fatalf("status output missing %q:\n%s", want, statusOut)
		}
	}

	// `relic validate` surfaces layer provenance and overrides.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate"}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate failed: code=%d stderr=%s", code, stderr.String())
	}
	valOut := stdout.String()
	for _, want := range []string{
		"2 overlay layer(s)",
		"Layers (precedence: primary > team-pack > go-framework):",
		"Skill origins (3):",
		"review (layer: primary, overrides: team-pack)",
		"deploy (layer: team-pack, overrides: go-framework)",
		"go-bench (layer: go-framework)",
	} {
		if !strings.Contains(valOut, want) {
			t.Fatalf("validate output missing %q:\n%s", want, valOut)
		}
	}

	// `relic validate --no-layers` ignores configured layers.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate", "--no-layers"}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate --no-layers failed: code=%d stderr=%s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "overlay layer") {
		t.Fatalf("expected --no-layers to omit overlay layers:\n%s", stdout.String())
	}

	// `relic compile` compiles composed brain and prints layer/override info.
	outDir := filepath.Join(t.TempDir(), "dist")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"compile", "--out", outDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("compile failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "2 overlay layer(s): team-pack, go-framework") || !strings.Contains(stdout.String(), "review: primary overrides team-pack") {
		t.Fatalf("unexpected compile output:\n%s", stdout.String())
	}

	// `relic sync --project` syncs composed instructions and skills.
	projectDir := t.TempDir()
	origWD, _ := os.Getwd()
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"sync", "--project", "--agents", "claude"}, &stdout, &stderr); code != 0 {
		t.Fatalf("sync failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "+ 2 layer(s)") {
		t.Fatalf("expected layer count in sync output:\n%s", stdout.String())
	}
	syncedClaude, err := os.ReadFile(filepath.Join(projectDir, "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(syncedClaude), "Always pass context.Context first.") || !strings.Contains(string(syncedClaude), "Prefer early returns.") {
		t.Fatalf("synced CLAUDE.md missing primary or overlay rules:\n%s", string(syncedClaude))
	}
	syncedDeploy, err := os.ReadFile(filepath.Join(projectDir, ".claude", "skills", "deploy", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(syncedDeploy), "# Team Deploy") {
		t.Fatalf("expected team-pack deploy to win over go-pack, got:\n%s", string(syncedDeploy))
	}

	// Read-only enforcement: write commands must target ONLY primary brain and never mutate overlay packs.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"learn", "Keep interfaces small."}, &stdout, &stderr); code != 0 {
		t.Fatalf("learn failed: code=%d stderr=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "init", "--project", "demo"}, &stdout, &stderr); code != 0 {
		t.Fatalf("project init failed: code=%d stderr=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"handoff", "save", "--goal", "Ship layers"}, &stdout, &stderr); code != 0 {
		t.Fatalf("handoff save failed: code=%d stderr=%s", code, stderr.String())
	}

	// Verify primary brain was updated.
	primaryStyle, err := os.ReadFile(filepath.Join(primaryDir, "STYLE.md"))
	if err != nil || !strings.Contains(string(primaryStyle), "Keep interfaces small.") {
		t.Fatalf("expected learn to update primary STYLE.md, got err=%v content=%q", err, string(primaryStyle))
	}
	if _, err := os.Stat(filepath.Join(primaryDir, "projects", "demo", "STATUS.md")); err != nil {
		t.Fatalf("expected project init in primary brain, got err=%v", err)
	}

	// Verify overlay packs were NEVER mutated.
	gotTeamAgents, _ := os.ReadFile(filepath.Join(teamDir, "AGENTS.md"))
	gotTeamStyle, _ := os.ReadFile(filepath.Join(teamDir, "STYLE.md"))
	if string(gotTeamAgents) != teamAgentsOrig || string(gotTeamStyle) != teamStyleOrig {
		t.Fatalf("overlay team-pack was mutated!")
	}
	if _, err := os.Stat(filepath.Join(teamDir, "projects")); !os.IsNotExist(err) {
		t.Fatalf("overlay team-pack must not receive projects/ directory")
	}
	if _, err := os.Stat(filepath.Join(goPackDir, "STYLE.md")); !os.IsNotExist(err) {
		t.Fatalf("overlay go-pack must not receive STYLE.md")
	}

	// `relic layer remove` and `relic layer clear`.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"layer", "remove", "team-pack"}, &stdout, &stderr); code != 0 {
		t.Fatalf("layer remove failed: code=%d stderr=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"layer", "clear"}, &stdout, &stderr); code != 0 {
		t.Fatalf("layer clear failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Cleared 1 configured overlay layer(s).") {
		t.Fatalf("unexpected layer clear output: %s", stdout.String())
	}
}

func TestCLI_ValidateExplicitDirWithCLILayerFlagAndSymlinkRejection(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	primaryDir := filepath.Join(t.TempDir(), "primary")
	writeFile(t, filepath.Join(primaryDir, "AGENTS.md"), "# Primary\n")
	writeFile(t, filepath.Join(primaryDir, "skills", "alpha", "SKILL.md"), "---\nname: alpha\ndescription: Primary alpha.\n---\n\n# Alpha\n")

	packDir := filepath.Join(t.TempDir(), "extra-pack")
	writeFile(t, filepath.Join(packDir, "skills", "beta", "SKILL.md"), "---\nname: beta\ndescription: Beta skill.\n---\n\n# Beta\n")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"validate", primaryDir, "--pack", packDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("validate with --pack failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "beta (layer: extra-pack)") {
		t.Fatalf("expected beta from extra-pack in validate output:\n%s", stdout.String())
	}

	// Symlinked layer directory passed to --layer must be rejected.
	linkDir := filepath.Join(t.TempDir(), "link-pack")
	if err := os.Symlink(packDir, linkDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate", primaryDir, "--layer", linkDir}, &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "symlink") {
		t.Fatalf("expected symlink error for --layer, code=%d stderr=%s", code, stderr.String())
	}
}

func TestMCP_ReadToolsServeComposedLayersWhileWritesTargetPrimaryOnly(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	primaryDir := filepath.Join(t.TempDir(), "primary")
	writeFile(t, filepath.Join(primaryDir, "AGENTS.md"), "# Primary\n\nPrimary rules.\n")
	writeFile(t, filepath.Join(primaryDir, "STYLE.md"), "# Primary Style\n\n## General\n- Primary rule.\n")
	writeFile(t, filepath.Join(primaryDir, "skills", "shared", "SKILL.md"), "---\nname: shared\ndescription: Primary shared.\nprofiles: [coding]\n---\n\n# Primary Shared\n")

	packDir := filepath.Join(t.TempDir(), "team-pack")
	packStyleOrig := "# Team Style\n\n## Go\n- Team rule.\n"
	writeFile(t, filepath.Join(packDir, "STYLE.md"), packStyleOrig)
	writeFile(t, filepath.Join(packDir, "skills", "shared", "SKILL.md"), "---\nname: shared\ndescription: Team shared.\n---\n\n# Team Shared\n")
	writeFile(t, filepath.Join(packDir, "skills", "pack-only", "SKILL.md"), "---\nname: pack-only\ndescription: Pack only skill.\nprofiles: [coding]\n---\n\n# Pack Only Body\n")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"use", primaryDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}
	if code := run([]string{"layer", "add", packDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("layer add failed: %s", stderr.String())
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	server := newMCPServer("", "", true)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverErr := make(chan error, 1)
	go func() {
		serverErr <- server.Run(ctx, serverTransport)
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect failed: %v", err)
	}
	defer session.Close()

	// get_style includes primary + overlay style rules.
	styleRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_style"})
	if err != nil {
		t.Fatalf("get_style failed: %v", err)
	}
	styleText := firstMCPText(styleRes)
	if !strings.Contains(styleText, "Primary rule.") || !strings.Contains(styleText, "Team rule.") {
		t.Fatalf("get_style missing composed rules:\n%s", styleText)
	}

	// list_skills shows layer provenance.
	listRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_skills"})
	if err != nil {
		t.Fatalf("list_skills failed: %v", err)
	}
	listText := firstMCPText(listRes)
	if !strings.Contains(listText, "layer: team-pack") || !strings.Contains(listText, "pack-only") {
		t.Fatalf("list_skills missing overlay skill/provenance:\n%s", listText)
	}

	// load_skill loads overlay skill safely from its LayerDir.
	loadRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "load_skill",
		Arguments: map[string]any{"skill_name": "pack-only"},
	})
	if err != nil {
		t.Fatalf("load_skill(pack-only) failed: %v", err)
	}
	if !strings.Contains(firstMCPText(loadRes), "# Pack Only Body") {
		t.Fatalf("unexpected load_skill output:\n%s", firstMCPText(loadRes))
	}

	// save_style_rule mutates ONLY primary STYLE.md, never overlay pack.
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "save_style_rule",
		Arguments: map[string]any{"rule": "Write table-driven tests."},
	}); err != nil {
		t.Fatalf("save_style_rule failed: %v", err)
	}
	gotPrimaryStyle, _ := os.ReadFile(filepath.Join(primaryDir, "STYLE.md"))
	gotPackStyle, _ := os.ReadFile(filepath.Join(packDir, "STYLE.md"))
	if !strings.Contains(string(gotPrimaryStyle), "Write table-driven tests.") {
		t.Fatalf("expected save_style_rule to update primary STYLE.md:\n%s", string(gotPrimaryStyle))
	}
	if string(gotPackStyle) != packStyleOrig {
		t.Fatalf("overlay pack STYLE.md was mutated:\n%s", string(gotPackStyle))
	}

	cancel()
	<-serverErr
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
