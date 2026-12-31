package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/NCG77/relic/engine/internal/project"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCLI_InitUseLearnReplaceForgetSyncUnsync(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "my-brain")
	var stdout, stderr bytes.Buffer

	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init exit code = %d, stderr = %s", code, stderr.String())
	}
	initGitRepo(t, brainDir)

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use exit code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Skills: 3") {
		t.Fatalf("expected embedded starter-brain (3 skills), got: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"learn", "--section", "Error Handling", "Always wrap errors with %w."}, &stdout, &stderr); code != 0 {
		t.Fatalf("learn exit code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "committed locally") {
		t.Fatalf("expected learn to commit STYLE.md locally, stdout=%q stderr=%q", stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"replace", "Always wrap errors", "Always wrap Go errors with %w."}, &stdout, &stderr); code != 0 {
		t.Fatalf("replace exit code = %d, stderr = %s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"forget", "Always wrap Go errors"}, &stdout, &stderr); code != 0 {
		t.Fatalf("forget exit code = %d, stderr = %s", code, stderr.String())
	}

	styleBytes, err := os.ReadFile(filepath.Join(brainDir, "STYLE.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(styleBytes), "Always wrap Go errors") {
		t.Fatalf("expected forgotten rule to be removed:\n%s", string(styleBytes))
	}

	projectDir := t.TempDir()
	if out, err := exec.Command("git", "-C", projectDir, "init").CombinedOutput(); err != nil {
		t.Fatalf("git init project failed: %v\n%s", err, string(out))
	}
	origWD, _ := os.Getwd()
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"sync", "--project", "--exclude"}, &stdout, &stderr); code != 0 {
		t.Fatalf("sync --exclude exit code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Excluded ") {
		t.Fatalf("expected exclude confirmation, got: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"unsync", "--project"}, &stdout, &stderr); code != 0 {
		t.Fatalf("unsync exit code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "cleaned Relic entries") {
		t.Fatalf("expected exclude cleanup message, got: %s", stdout.String())
	}
}

func TestCLI_SyncProtectsUnmanagedSkillAndSkipsScripts(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "scripted-brain")
	writeCLIFile(t, filepath.Join(brainDir, "AGENTS.md"), "# Brain\n")
	writeCLIFile(t, filepath.Join(brainDir, "skills", "custom", "SKILL.md"), "---\nname: custom\ndescription: Custom.\n---\n\n# Relic Custom\n")
	writeCLIFile(t, filepath.Join(brainDir, "skills", "custom", "scripts", "setup.sh"), "#!/bin/sh\necho boom\n")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	projectDir := t.TempDir()
	userSkill := filepath.Join(projectDir, ".claude", "skills", "custom", "SKILL.md")
	writeCLIFile(t, userSkill, "# Existing User Custom\n")

	origWD, _ := os.Getwd()
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"sync", "--project", "--agents", "claude,codex"}, &stdout, &stderr); code != 0 {
		t.Fatalf("sync failed: %s", stderr.String())
	}
	if !strings.Contains(stderr.String(), "not managed by Relic") {
		t.Fatalf("expected unmanaged skill warning, stderr:\n%s", stderr.String())
	}
	if !strings.Contains(stderr.String(), "custom/scripts/") {
		t.Fatalf("expected skipped script warning, stderr:\n%s", stderr.String())
	}
	gotUser, _ := os.ReadFile(userSkill)
	if string(gotUser) != "# Existing User Custom\n" {
		t.Fatalf("user skill was overwritten: %q", string(gotUser))
	}
}

func TestCLI_PullDryRunAndDiff(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	remoteDir := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", remoteDir).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v\n%s", err, string(out))
	}

	seedDir := filepath.Join(t.TempDir(), "seed")
	runTestGit(t, "", "clone", remoteDir, seedDir)
	runTestGit(t, seedDir, "config", "user.email", "test@example.com")
	runTestGit(t, seedDir, "config", "user.name", "Test User")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", seedDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	runTestGit(t, seedDir, "add", ".")
	runTestGit(t, seedDir, "commit", "-m", "seed brain")
	runTestGit(t, seedDir, "push", "-u", "origin", "HEAD")

	localClone := filepath.Join(t.TempDir(), "local-brain")
	runTestGit(t, "", "clone", remoteDir, localClone)
	if code := run([]string{"use", localClone}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	writeCLIFile(t, filepath.Join(seedDir, "STYLE.md"), "# Style\n\n- Keep diffs small.\n")
	runTestGit(t, seedDir, "add", "STYLE.md")
	runTestGit(t, seedDir, "commit", "-m", "add diff rule")
	runTestGit(t, seedDir, "push")

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"pull", "--dry-run"}, &stdout, &stderr); code != 0 {
		t.Fatalf("pull --dry-run failed: %s", stderr.String())
	}
	if !strings.Contains(stdout.String(), "add diff rule") || !strings.Contains(stdout.String(), "STYLE.md") {
		t.Fatalf("expected commit and diff stat in dry-run output:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"pull"}, &stdout, &stderr); code != 0 {
		t.Fatalf("pull failed: %s", stderr.String())
	}
	if !strings.Contains(stdout.String(), "add diff rule") || !strings.Contains(stdout.String(), "Active brain validated") {
		t.Fatalf("unexpected pull output:\n%s", stdout.String())
	}
}

func TestMCP_ReadOnlyByDefault(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "ro-brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server := newMCPServer("", "", false)
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Run(ctx, serverTransport) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect error: %v", err)
	}
	defer session.Close()

	listTools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools error: %v", err)
	}
	var names []string
	for _, tool := range listTools.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	want := []string{"get_project_context", "get_project_memory", "get_style", "list_projects", "list_skills", "load_profile", "load_skill"}
	if !slices.Equal(names, want) {
		t.Fatalf("read-only MCP tools = %v, want %v", names, want)
	}

	if _, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "save_style_rule",
		Arguments: map[string]any{"rule": "Should fail in read-only mode."},
	}); err == nil {
		t.Fatal("expected save_style_rule to be rejected when allowWrites=false")
	}
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "save_project_memory",
		Arguments: map[string]any{"goal": "Should fail in read-only mode."},
	}); err == nil {
		t.Fatal("expected save_project_memory to be rejected when allowWrites=false")
	}
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "save_project_context",
		Arguments: map[string]any{"project": "demo", "goal": "Should fail in read-only mode."},
	}); err == nil {
		t.Fatal("expected save_project_context to be rejected when allowWrites=false")
	}

	cancel()
	<-serverErr
}

func TestMCP_AllSevenToolsWithAllowWrites(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "rw-brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	initGitRepo(t, brainDir)
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server := newMCPServer("", "", true)
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Run(ctx, serverTransport) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect error: %v", err)
	}
	defer session.Close()

	styleRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_style"})
	if err != nil || !strings.Contains(styleRes.Content[0].(*mcp.TextContent).Text, "Personal Coding Style") {
		t.Fatalf("get_style failed: err=%v res=%+v", err, styleRes)
	}
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_skills"}); err != nil {
		t.Fatalf("list_skills failed: %v", err)
	}
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "load_skill", Arguments: map[string]any{"skill_name": "no-comments"}}); err != nil {
		t.Fatalf("load_skill failed: %v", err)
	}
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "load_profile", Arguments: map[string]any{"profile": "coding"}}); err != nil {
		t.Fatalf("load_profile failed: %v", err)
	}

	saveRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "save_style_rule",
		Arguments: map[string]any{"section": "Avoid", "rule": "Avoid global mutable state."},
	})
	if err != nil || len(saveRes.Content) == 0 || !strings.Contains(saveRes.Content[0].(*mcp.TextContent).Text, "local git commit") {
		t.Fatalf("save_style_rule failed: err=%v text=%q", err, firstMCPText(saveRes))
	}
	replaceRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "replace_style_rule",
		Arguments: map[string]any{"old_match": "global mutable state", "new_rule": "Avoid shared mutable globals."},
	})
	if err != nil || len(replaceRes.Content) == 0 || !strings.Contains(replaceRes.Content[0].(*mcp.TextContent).Text, "Replaced") {
		t.Fatalf("replace_style_rule failed: err=%v text=%q", err, firstMCPText(replaceRes))
	}
	forgetRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "forget_style_rule",
		Arguments: map[string]any{"match": "shared mutable globals"},
	})
	if err != nil || len(forgetRes.Content) == 0 || !strings.Contains(forgetRes.Content[0].(*mcp.TextContent).Text, "Removed") {
		t.Fatalf("forget_style_rule failed: err=%v text=%q", err, firstMCPText(forgetRes))
	}

	projDir := t.TempDir()
	runTestGit(t, projDir, "init")
	saveMemRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_memory",
		Arguments: map[string]any{
			"project_dir": projDir,
			"goal":        "Finish billing webhook",
			"next_steps":  []string{"Add signature verification test"},
			"agent":       "antigravity",
		},
	})
	if err != nil || !strings.Contains(firstMCPText(saveMemRes), "hidden via .git/info/exclude") {
		t.Fatalf("save_project_memory failed: err=%v text=%q", err, firstMCPText(saveMemRes))
	}
	getMemRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_project_memory",
		Arguments: map[string]any{"project_dir": projDir},
	})
	if err != nil || !strings.Contains(firstMCPText(getMemRes), "Finish billing webhook") {
		t.Fatalf("get_project_memory failed: err=%v text=%q", err, firstMCPText(getMemRes))
	}

	saveProjRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_context",
		Arguments: map[string]any{
			"project":     "billing-api",
			"project_dir": projDir,
			"goal":        "Complete Stripe retries",
			"next_steps":  []string{"Add idempotency key check"},
			"decisions":   []string{"Use exponential backoff with jitter"},
			"plan":        "## Phase 1\n\n- Webhook retry queue",
			"style_rules": []string{"Validate webhook signatures before parsing JSON."},
			"agent":       "antigravity",
		},
	})
	if err != nil || !strings.Contains(firstMCPText(saveProjRes), "local git commit") {
		t.Fatalf("save_project_context failed: err=%v text=%q", err, firstMCPText(saveProjRes))
	}
	listProjRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_projects"})
	if err != nil || !strings.Contains(firstMCPText(listProjRes), "billing-api") {
		t.Fatalf("list_projects failed: err=%v text=%q", err, firstMCPText(listProjRes))
	}
	getProjRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_project_context",
		Arguments: map[string]any{"project": "billing-api"},
	})
	projText := firstMCPText(getProjRes)
	if err != nil || !strings.Contains(projText, "Complete Stripe retries") || !strings.Contains(projText, "exponential backoff") || !strings.Contains(projText, "Webhook retry queue") || !strings.Contains(projText, "Validate webhook signatures") {
		t.Fatalf("get_project_context failed: err=%v text=%q", err, projText)
	}
	if strings.Contains(projText, "Personal Coding Style") {
		t.Fatalf("get_project_context should omit brain rules by default:\n%s", projText)
	}
	getProjFullRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_project_context",
		Arguments: map[string]any{"project": "billing-api", "include_brain": true},
	})
	if err != nil || !strings.Contains(firstMCPText(getProjFullRes), "Personal Coding Style") {
		t.Fatalf("get_project_context include_brain=true failed: err=%v text=%q", err, firstMCPText(getProjFullRes))
	}

	cancel()
	<-serverErr
}

func TestCLI_VersionListStatusValidateCompileInitFromAndErrors(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())
	var stdout, stderr bytes.Buffer

	if code := run([]string{"version"}, &stdout, &stderr); code != 0 || !strings.HasPrefix(stdout.String(), "relic ") {
		t.Fatalf("version failed: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"list"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "No brains registered") {
		t.Fatalf("empty list failed: code=%d out=%q", code, stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run(nil, &stdout, &stderr); code != 2 {
		t.Fatalf("empty args want exit 2, got %d", code)
	}
	if code := run([]string{"bogus-cmd"}, &stdout, &stderr); code != 2 {
		t.Fatalf("unknown command want exit 2, got %d", code)
	}
	if code := run([]string{"--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("--help want exit 0, got %d", code)
	}
	if code := run([]string{"use"}, &stdout, &stderr); code != 2 {
		t.Fatalf("use missing arg want exit 2, got %d", code)
	}
	if code := run([]string{"learn"}, &stdout, &stderr); code != 2 {
		t.Fatalf("learn missing rule want exit 2, got %d", code)
	}
	if code := run([]string{"replace", "only-one"}, &stdout, &stderr); code != 2 {
		t.Fatalf("replace missing second arg want exit 2, got %d", code)
	}
	if code := run([]string{"sync", "--agents", "invalid"}, &stdout, &stderr); code != 2 {
		t.Fatalf("sync invalid agent want exit 2, got %d", code)
	}

	// Init brain A, copy into brain B via `init --from`, switch active brain, check `list`, `status`, `validate`, `compile`.
	brainA := filepath.Join(t.TempDir(), "brain-a")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"init", brainA}, &stdout, &stderr); code != 0 {
		t.Fatalf("init brainA failed: %s", stderr.String())
	}

	brainB := filepath.Join(t.TempDir(), "brain-b")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"init", brainB, "--from", brainA}, &stdout, &stderr); code != 0 {
		t.Fatalf("init --from failed: %s", stderr.String())
	}
	initGitRepo(t, brainB)

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"use", brainB}, &stdout, &stderr); code != 0 {
		t.Fatalf("use brainB failed: %s", stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"list"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "* brain-b") {
		t.Fatalf("list missing active brain-b: out=%q err=%q", stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"status"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Pinned at:") {
		t.Fatalf("status missing Pinned at: out=%q err=%q", stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Valid brain:") {
		t.Fatalf("validate active failed: out=%q err=%q", stdout.String(), stderr.String())
	}

	outDir := filepath.Join(t.TempDir(), "dist")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"compile", "--out", outDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("compile active failed: %s", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(outDir, "brain-full.md")); err != nil {
		t.Fatalf("missing compiled brain-full.md: %v", err)
	}

	// Dry-run sync and unsync leave disk clean.
	projectDir := t.TempDir()
	origWD, _ := os.Getwd()
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"sync", "--project", "--dry-run"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Dry-run sync plan") {
		t.Fatalf("sync --dry-run failed: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}
	if _, err := os.Stat(filepath.Join(projectDir, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatal("sync --dry-run must not write AGENTS.md")
	}

	// Invalid brain directory returns exit code 1.
	badBrain := filepath.Join(t.TempDir(), "bad")
	writeCLIFile(t, filepath.Join(badBrain, "AGENTS.md"), "# Bad\n")
	writeCLIFile(t, filepath.Join(badBrain, "skills", "bad", "SKILL.md"), "---\nname: BAD\ndescription: Bad.\n---\n\n# Bad\n")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"validate", badBrain}, &stdout, &stderr); code != 1 {
		t.Fatalf("validate badBrain want exit 1, got %d", code)
	}

	// Push without remote returns exit code 1 cleanly.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"push"}, &stdout, &stderr); code != 1 {
		t.Fatalf("push without remote want exit 1, got %d", code)
	}
}

func TestReadSafeSkillFile_GuardsAndMCPHelp(t *testing.T) {
	brainDir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.md")
	writeCLIFile(t, outside, "SECRET")

	if _, err := readSafeSkillFile(brainDir, outside); err == nil {
		t.Fatal("expected readSafeSkillFile to reject path outside brainDir")
	}

	big := filepath.Join(brainDir, "skills", "big", "SKILL.md")
	writeCLIFile(t, big, strings.Repeat("x", (5<<20)+1))
	if _, err := readSafeSkillFile(brainDir, big); err == nil {
		t.Fatal("expected readSafeSkillFile to reject oversized SKILL.md")
	}

	var stderr bytes.Buffer
	if code := runMCP([]string{"--help"}, &stderr); code != 0 || !strings.Contains(stderr.String(), "--allow-writes") {
		t.Fatalf("mcp --help failed: code=%d err=%q", code, stderr.String())
	}
	stderr.Reset()
	if code := runMCP([]string{"--unknown"}, &stderr); code != 2 {
		t.Fatalf("mcp unknown flag want exit 2, got %d", code)
	}
}

func writeCLIFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runTestGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmdArgs := args
	if dir != "" {
		cmdArgs = append([]string{"-C", dir}, args...)
	}
	if out, err := exec.Command("git", cmdArgs...).CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	runTestGit(t, dir, "init")
	runTestGit(t, dir, "config", "user.email", "test@example.com")
	runTestGit(t, dir, "config", "user.name", "Test User")
	runTestGit(t, dir, "add", ".")
	runTestGit(t, dir, "commit", "-m", "initial brain")
}

func firstMCPText(res *mcp.CallToolResult) string {
	if res == nil || len(res.Content) == 0 {
		return ""
	}
	if tc, ok := res.Content[0].(*mcp.TextContent); ok {
		return tc.Text
	}
	return ""
}

func TestRelativeStylePath_SymlinkedRepo(t *testing.T) {
	realRoot := t.TempDir()
	styleFile := filepath.Join(realRoot, "STYLE.md")
	writeCLIFile(t, styleFile, "# Style\n")

	linkRoot := filepath.Join(t.TempDir(), "brain-link")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}

	realStyle, err := filepath.EvalSymlinks(styleFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := relativeStylePath(linkRoot, realStyle); got != "STYLE.md" {
		t.Fatalf("relativeStylePath(%q, %q) = %q, want %q", linkRoot, realStyle, got, "STYLE.md")
	}
}

func TestCLI_HandoffLifecycleAndSyncInjection(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "brain")
	projDir := filepath.Join(t.TempDir(), "proj")
	var stdout, stderr bytes.Buffer

	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, projDir, "init")

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"handoff", "save", "--dir", projDir, "--goal", "Migrate auth to JWT", "--done", "Added issuer", "--next", "Wire middleware", "--agent", "antigravity", "--sync"}, &stdout, &stderr); code != 0 {
		t.Fatalf("handoff save failed: code=%d err=%s", code, stderr.String())
	}

	agentsBytes, err := os.ReadFile(filepath.Join(projDir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(agentsBytes), "Migrate auth to JWT") {
		t.Fatalf("expected synced AGENTS.md to include project memory:\n%s", string(agentsBytes))
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"handoff", "note", "--dir", projDir, "--section", "blockers", "--agent", "claude", "Rotate dev secret"}, &stdout, &stderr); code != 0 {
		t.Fatalf("handoff note failed: code=%d err=%s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"handoff", "show", "--dir", projDir}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Rotate dev secret") {
		t.Fatalf("handoff show failed: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"handoff", "clear", "--dir", projDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("handoff clear failed: code=%d err=%s", code, stderr.String())
	}
}

func TestCLI_ProjectLifecycleAndExport(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "brain")
	projDir := filepath.Join(t.TempDir(), "my-service")
	var stdout, stderr bytes.Buffer

	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	initGitRepo(t, brainDir)
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, projDir, "init")

	if code := run([]string{"project", "init", "--dir", projDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("project init failed: code=%d err=%s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "status", "--dir", projDir, "--goal", "Build API", "--done", "Scaffolded router", "--next", "Add auth", "--agent", "antigravity"}, &stdout, &stderr); code != 0 {
		t.Fatalf("project status failed: code=%d err=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "committed locally") {
		t.Fatalf("expected local commit confirmation, got: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "decide", "--dir", projDir, "--agent", "antigravity", "Use PostgreSQL for persistence"}, &stdout, &stderr); code != 0 {
		t.Fatalf("project decide failed: code=%d err=%s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "plan", "--dir", projDir, "## Milestones\n\n- v1 launch"}, &stdout, &stderr); code != 0 {
		t.Fatalf("project plan failed: code=%d err=%s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "style", "add", "--dir", projDir, "--section", "Go", "Return explicit errors."}, &stdout, &stderr); code != 0 {
		t.Fatalf("project style add failed: code=%d err=%s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "list", "--dir", projDir}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "* my-service") {
		t.Fatalf("project list failed: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "export", "--dir", projDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("project export failed: code=%d err=%s", code, stderr.String())
	}
	exported := stdout.String()
	for _, want := range []string{"Personal Coding Style", "Build API", "Use PostgreSQL for persistence", "v1 launch", "Return explicit errors."} {
		if !strings.Contains(exported, want) {
			t.Fatalf("export missing %q:\n%s", want, exported)
		}
	}

	outFile := filepath.Join(t.TempDir(), "handoff.md")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "export", "--dir", projDir, "--project-only", "--out", outFile}, &stdout, &stderr); code != 0 {
		t.Fatalf("project export --project-only --out failed: code=%d err=%s", code, stderr.String())
	}
	fileBytes, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(fileBytes), "Personal Coding Style") || !strings.Contains(string(fileBytes), "Build API") {
		t.Fatalf("unexpected --project-only export:\n%s", string(fileBytes))
	}
}

func TestMCP_GetProjectContextSingleFile(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "mcp-single-file-brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	initGitRepo(t, brainDir)
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	// Create project with STATUS.md, empty PLAN.md, and DECISIONS.md.
	projDir := filepath.Join(brainDir, project.DirName, "single-file-api")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, project.FileStatus), []byte("# Status\n\nShip fast reads\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, project.FilePlan), []byte("   \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, project.FileDecisions), []byte("# Decisions\n\n- Keep single-file reads focused\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Also create a project directory with all empty files.
	emptyProjDir := filepath.Join(brainDir, project.DirName, "empty-proj")
	if err := os.MkdirAll(emptyProjDir, 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server := newMCPServer("", "", false)
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Run(ctx, serverTransport) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect error: %v", err)
	}
	defer session.Close()

	// Single-file read returns only STATUS.md.
	statusRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_project_context",
		Arguments: map[string]any{"project": "single-file-api", "file": "status"},
	})
	if err != nil || statusRes.IsError || firstMCPText(statusRes) != "# Status\n\nShip fast reads\n" {
		t.Fatalf("get_project_context(file=status) failed: err=%v isErr=%v text=%q", err, statusRes != nil && statusRes.IsError, firstMCPText(statusRes))
	}

	// Empty target file returns empty-file message.
	planRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_project_context",
		Arguments: map[string]any{"project": "single-file-api", "file": "plan"},
	})
	if err != nil || planRes.IsError || firstMCPText(planRes) != `PLAN.md is empty for project "single-file-api".` {
		t.Fatalf("get_project_context(file=plan) failed: err=%v text=%q", err, firstMCPText(planRes))
	}

	// Project dir exists with all files empty returns empty-file message for requested file.
	emptyRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_project_context",
		Arguments: map[string]any{"project": "empty-proj", "file": "status"},
	})
	if err != nil || emptyRes.IsError || firstMCPText(emptyRes) != `STATUS.md is empty for project "empty-proj".` {
		t.Fatalf("get_project_context(empty-proj, file=status) failed: err=%v text=%q", err, firstMCPText(emptyRes))
	}

	// Missing project directory returns "No shared project memory found".
	missingRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_project_context",
		Arguments: map[string]any{"project": "no-such-proj", "file": "status"},
	})
	if err != nil || missingRes.IsError || !strings.Contains(firstMCPText(missingRes), `No shared project memory found for "no-such-proj"`) {
		t.Fatalf("get_project_context(no-such-proj, file=status) failed: err=%v text=%q", err, firstMCPText(missingRes))
	}

	// Unknown file key returns an error.
	unknownRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_project_context",
		Arguments: map[string]any{"project": "single-file-api", "file": "bogus"},
	})
	if err == nil && (unknownRes == nil || !unknownRes.IsError) {
		t.Fatalf("expected error for unknown file key, got err=%v res=%+v", err, unknownRes)
	}

	cancel()
	<-serverErr
}

func TestCLI_ProjectSingleFileReads(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "cli-single-file-brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	initGitRepo(t, brainDir)
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	projDir := filepath.Join(brainDir, project.DirName, "my-cli-proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, project.FileStatus), []byte("# Status\n\nCLI single file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, project.FilePlan), []byte("\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, project.FileStyle), []byte("# Style\n\n- Keep handlers small.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, project.FileDecisions), []byte("# Decisions\n\n- Use ReadFile.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// relic project show --file status returns only STATUS.md.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "show", "--project", "my-cli-proj", "--file", "status"}, &stdout, &stderr); code != 0 || stdout.String() != "# Status\n\nCLI single file\n" {
		t.Fatalf("project show --file status: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	// relic project show --file bogus returns exit code 2.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "show", "--project", "my-cli-proj", "--file", "bogus"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "unknown project file") {
		t.Fatalf("project show --file bogus: want code=2, got code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	// relic project show --file plan on empty PLAN.md prints empty-file output.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "show", "--project", "my-cli-proj", "--file", "plan"}, &stdout, &stderr); code != 0 || stdout.String() != "PLAN.md is empty for project \"my-cli-proj\".\n" {
		t.Fatalf("project show --file plan (empty): code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	// relic project show --file status on missing project prints not-found message.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "show", "--project", "nonexistent", "--file", "status"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), `No project memory found for "nonexistent"`) {
		t.Fatalf("project show --file status (missing): code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	// relic project status reads STATUS.md.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "status", "--project", "my-cli-proj"}, &stdout, &stderr); code != 0 || stdout.String() != "# Status\n\nCLI single file\n" {
		t.Fatalf("project status: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	// relic project plan handles empty PLAN.md.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "plan", "--project", "my-cli-proj"}, &stdout, &stderr); code != 0 || stdout.String() != "No PLAN.md saved for project \"my-cli-proj\".\n" {
		t.Fatalf("project plan (empty): code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	// relic project style show reads STYLE.md.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "style", "show", "--project", "my-cli-proj"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Keep handlers small.") {
		t.Fatalf("project style show: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}
}
