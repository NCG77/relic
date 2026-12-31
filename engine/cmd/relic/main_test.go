package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/NCG77/relic/engine/internal/config"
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

func TestMCP_ReadOnlyBlocksMutations(t *testing.T) {
	relicHome := t.TempDir()
	t.Setenv("RELIC_HOME", relicHome)

	// 1. Set up a bare upstream repo and a cached pinned remote brain.
	remoteDir := filepath.Join(t.TempDir(), "pinned-remote.git")
	runTestGit(t, "", "init", "--bare", remoteDir)

	seedDir := filepath.Join(t.TempDir(), "seed")
	runTestGit(t, "", "clone", remoteDir, seedDir)
	runTestGit(t, seedDir, "config", "user.email", "test@example.com")
	runTestGit(t, seedDir, "config", "user.name", "Test User")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", seedDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init seed failed: %s", stderr.String())
	}
	writeCLIFile(t, filepath.Join(seedDir, "projects", "demo", "STATUS.md"), "# Status\n\n- Goal: Pinned remote goal\n")
	runTestGit(t, seedDir, "add", ".")
	runTestGit(t, seedDir, "commit", "-m", "initial remote brain")
	runTestGit(t, seedDir, "push", "-u", "origin", "HEAD")

	cachedBrain := filepath.Join(relicHome, "brains", "octocat", "pinned-remote")
	runTestGit(t, "", "clone", remoteDir, cachedBrain)

	cfg := &config.Config{
		ActiveBrain: "octocat/pinned-remote",
		Brains: map[string]config.BrainEntry{
			"octocat/pinned-remote": {
				Name:      "octocat/pinned-remote",
				Source:    "https://github.com/octocat/pinned-remote",
				CloneURL:  remoteDir,
				LocalPath: cachedBrain,
				BrainDir:  cachedBrain,
				IsRemote:  true,
			},
		},
	}
	if err := config.Save(cfg); err != nil {
		t.Fatalf("config.Save failed: %v", err)
	}

	// Push an unreviewed upstream commit after pinning.
	writeCLIFile(t, filepath.Join(seedDir, "STYLE.md"), "# Style\n\n- UPSTREAM_UNREVIEWED_CHANGE\n")
	runTestGit(t, seedDir, "add", "STYLE.md")
	runTestGit(t, seedDir, "commit", "-m", "unreviewed upstream change")
	runTestGit(t, seedDir, "push")

	beforeSHA := runTestGitOutput(t, cachedBrain, "rev-parse", "HEAD")
	cfgPath, err := config.ConfigPath()
	if err != nil {
		t.Fatalf("config.ConfigPath failed: %v", err)
	}
	beforeCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config.json failed: %v", err)
	}

	// 2. Set up a local Git repo with two branches: main (active) and other-branch.
	targetRepo := filepath.Join(t.TempDir(), "target-repo")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"init", targetRepo}, &stdout, &stderr); code != 0 {
		t.Fatalf("init targetRepo failed: %s", stderr.String())
	}
	writeCLIFile(t, filepath.Join(targetRepo, "projects", "demo", "STATUS.md"), "# Status\n\n- Goal: Main branch goal\n")
	runTestGit(t, targetRepo, "init", "-b", "main")
	runTestGit(t, targetRepo, "config", "user.email", "test@example.com")
	runTestGit(t, targetRepo, "config", "user.name", "Test User")
	runTestGit(t, targetRepo, "add", ".")
	runTestGit(t, targetRepo, "commit", "-m", "main commit")

	runTestGit(t, targetRepo, "switch", "-c", "other-branch")
	writeCLIFile(t, filepath.Join(targetRepo, "STYLE.md"), "# Style\n\n- OTHER_BRANCH_MARKER\n")
	runTestGit(t, targetRepo, "add", "STYLE.md")
	runTestGit(t, targetRepo, "commit", "-m", "other-branch commit")
	runTestGit(t, targetRepo, "switch", "main")

	// 3. Start MCP server in default read-only mode (allowWrites=false).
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

	tools := []struct {
		name     string
		baseArgs map[string]any
	}{
		{name: "get_style", baseArgs: map[string]any{}},
		{name: "list_skills", baseArgs: map[string]any{}},
		{name: "load_skill", baseArgs: map[string]any{"skill_name": "no-comments"}},
		{name: "load_profile", baseArgs: map[string]any{"profile": "coding"}},
		{name: "list_projects", baseArgs: map[string]any{}},
		{name: "get_project_context", baseArgs: map[string]any{"project": "demo"}},
	}

	mergeArgs := func(base, extra map[string]any) map[string]any {
		out := make(map[string]any, len(base)+len(extra))
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}

	assertToolRejected := func(toolName string, args map[string]any, label string) {
		t.Helper()
		res, callErr := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      toolName,
			Arguments: args,
		})
		if callErr == nil && (res == nil || !res.IsError) {
			t.Fatalf("%s (%s): expected error in read-only mode, got success: %q", toolName, label, firstMCPText(res))
		}
		errMsg := ""
		if callErr != nil {
			errMsg = callErr.Error()
		} else {
			errMsg = firstMCPText(res)
		}
		if !strings.Contains(errMsg, "--allow-writes") {
			t.Fatalf("%s (%s): expected error mentioning --allow-writes, got: %q", toolName, label, errMsg)
		}
	}

	uncachedDir := filepath.Join(relicHome, "brains", "octocat", "uncached-brain")

	for _, tc := range tools {
		// Read active pinned remote brain succeeds without pulling upstream.
		res, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      tc.name,
			Arguments: mergeArgs(tc.baseArgs, nil),
		})
		if err != nil || (res != nil && res.IsError) {
			t.Fatalf("%s (active brain): unexpected error: err=%v text=%q", tc.name, err, firstMCPText(res))
		}
		if strings.Contains(firstMCPText(res), "UPSTREAM_UNREVIEWED_CHANGE") {
			t.Fatalf("%s (active brain): unexpectedly saw upstream commit content", tc.name)
		}

		// Read local brain directory without branch override succeeds.
		res, err = session.CallTool(ctx, &mcp.CallToolParams{
			Name:      tc.name,
			Arguments: mergeArgs(tc.baseArgs, map[string]any{"source": targetRepo}),
		})
		if err != nil || (res != nil && res.IsError) {
			t.Fatalf("%s (local source): unexpected error: err=%v text=%q", tc.name, err, firstMCPText(res))
		}
		if strings.Contains(firstMCPText(res), "OTHER_BRANCH_MARKER") {
			t.Fatalf("%s (local source): unexpectedly saw other-branch content", tc.name)
		}

		// Read already-cached remote brain without refresh succeeds.
		res, err = session.CallTool(ctx, &mcp.CallToolParams{
			Name:      tc.name,
			Arguments: mergeArgs(tc.baseArgs, map[string]any{"source": "octocat/pinned-remote"}),
		})
		if err != nil || (res != nil && res.IsError) {
			t.Fatalf("%s (cached remote): unexpected error: err=%v text=%q", tc.name, err, firstMCPText(res))
		}

		// Reject local Git branch override.
		assertToolRejected(tc.name, mergeArgs(tc.baseArgs, map[string]any{
			"source": targetRepo,
			"branch": "other-branch",
		}), "local branch override")

		// Reject refresh=true on active pinned remote brain.
		assertToolRejected(tc.name, mergeArgs(tc.baseArgs, map[string]any{
			"refresh": true,
		}), "refresh=true")

		// Reject uncached remote source.
		assertToolRejected(tc.name, mergeArgs(tc.baseArgs, map[string]any{
			"source": "octocat/uncached-brain",
		}), "uncached remote")
	}

	// Verify zero mutations occurred.
	if afterBranch := runTestGitOutput(t, targetRepo, "rev-parse", "--abbrev-ref", "HEAD"); afterBranch != "main" {
		t.Fatalf("targetRepo branch mutated: got %q, want %q", afterBranch, "main")
	}
	if afterSHA := runTestGitOutput(t, cachedBrain, "rev-parse", "HEAD"); afterSHA != beforeSHA {
		t.Fatalf("cachedBrain HEAD mutated: got %q, want %q", afterSHA, beforeSHA)
	}
	afterCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config.json after calls failed: %v", err)
	}
	if !bytes.Equal(beforeCfg, afterCfg) {
		t.Fatalf("config.json mutated in read-only mode:\nbefore:\n%s\nafter:\n%s", string(beforeCfg), string(afterCfg))
	}
	if _, err := os.Stat(uncachedDir); !os.IsNotExist(err) {
		t.Fatalf("uncached remote cache dir was created in read-only mode: %v", err)
	}

	cancel()
	<-serverErr

	// 4. Verify --allow-writes remains backward-compatible for local branch switching.
	rwCtx, rwCancel := context.WithCancel(context.Background())
	defer rwCancel()

	rwServerTransport, rwClientTransport := mcp.NewInMemoryTransports()
	rwServer := newMCPServer("", "", true)
	rwServerErr := make(chan error, 1)
	go func() { rwServerErr <- rwServer.Run(rwCtx, rwServerTransport) }()

	rwClient := mcp.NewClient(&mcp.Implementation{Name: "test-rw-client", Version: "1.0.0"}, nil)
	rwSession, err := rwClient.Connect(rwCtx, rwClientTransport, nil)
	if err != nil {
		t.Fatalf("rwClient.Connect error: %v", err)
	}
	defer rwSession.Close()

	rwRes, err := rwSession.CallTool(rwCtx, &mcp.CallToolParams{
		Name: "get_style",
		Arguments: map[string]any{
			"source": targetRepo,
			"branch": "other-branch",
		},
	})
	if err != nil || (rwRes != nil && rwRes.IsError) {
		t.Fatalf("allowWrites=true get_style with branch failed: err=%v text=%q", err, firstMCPText(rwRes))
	}
	if !strings.Contains(firstMCPText(rwRes), "OTHER_BRANCH_MARKER") {
		t.Fatalf("allowWrites=true expected OTHER_BRANCH_MARKER, got: %q", firstMCPText(rwRes))
	}
	if afterRWBranch := runTestGitOutput(t, targetRepo, "rev-parse", "--abbrev-ref", "HEAD"); afterRWBranch != "other-branch" {
		t.Fatalf("allowWrites=true expected branch switch to other-branch, got %q", afterRWBranch)
	}

	rwCancel()
	<-rwServerErr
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

	var stdout, stderr bytes.Buffer
	if code := runMCP([]string{"--help"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "--allow-writes") || stderr.Len() != 0 {
		t.Fatalf("mcp --help failed: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runMCP([]string{"--bad"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), `error: unknown flag "--bad"`) {
		t.Fatalf("mcp unknown flag want exit 2 with error prefix, got code=%d out=%q err=%q", code, stdout.String(), stderr.String())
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
	_ = runTestGitOutput(t, dir, args...)
}

func runTestGitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmdArgs := args
	if dir != "" {
		cmdArgs = append([]string{"-C", dir}, args...)
	}
	out, err := exec.Command("git", cmdArgs...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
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

func TestMCP_SaveProjectContext_BatchedDecisionsAndStyleRules(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "batch-brain")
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

	projDir := t.TempDir()
	runTestGit(t, projDir, "init")

	// Batched decisions and style rules including intra-batch duplicates.
	saveRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_context",
		Arguments: map[string]any{
			"project":       "batch-api",
			"project_dir":   projDir,
			"decisions":     []string{"Use gRPC for internal calls", "use grpc for internal calls", "Store sessions in Redis"},
			"style_section": "Go",
			"style_rules":   []string{"Wrap errors with %w.", "WRAP ERRORS WITH %W.", "Use context.Context as first parameter."},
			"agent":         "claude",
		},
	})
	if err != nil || !strings.Contains(firstMCPText(saveRes), "local git commit") {
		t.Fatalf("batched save_project_context failed: err=%v text=%q", err, firstMCPText(saveRes))
	}

	decisionsData, err := os.ReadFile(filepath.Join(brainDir, "projects", "batch-api", "DECISIONS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(decisionsData), "Use gRPC for internal calls") != 1 || !strings.Contains(string(decisionsData), "Store sessions in Redis") {
		t.Fatalf("unexpected DECISIONS.md:\n%s", string(decisionsData))
	}

	styleData, err := os.ReadFile(filepath.Join(brainDir, "projects", "batch-api", "STYLE.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(styleData), "Wrap errors with %w.") != 1 || !strings.Contains(string(styleData), "Use context.Context as first parameter.") {
		t.Fatalf("unexpected STYLE.md:\n%s", string(styleData))
	}

	// Re-submitting all duplicates should return a no-op message.
	dupRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_context",
		Arguments: map[string]any{
			"project":       "batch-api",
			"project_dir":   projDir,
			"decisions":     []string{"Use gRPC for internal calls"},
			"style_section": "Go",
			"style_rules":   []string{"Wrap errors with %w."},
		},
	})
	if err != nil || !strings.Contains(firstMCPText(dupRes), "No new changes needed") {
		t.Fatalf("all-duplicate save_project_context: err=%v text=%q", err, firstMCPText(dupRes))
	}

	// Submitting >40 style rules triggers budget warning from returned content.
	manyRules := make([]string, 42)
	for i := range manyRules {
		manyRules[i] = fmt.Sprintf("Follow project convention number %02d.", i+1)
	}
	budgetRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_context",
		Arguments: map[string]any{
			"project":       "batch-api",
			"project_dir":   projDir,
			"style_section": "Go",
			"style_rules":   manyRules,
		},
	})
	if err != nil || !strings.Contains(firstMCPText(budgetRes), "Budget warning:") {
		t.Fatalf("expected budget warning on >40 rules: err=%v text=%q", err, firstMCPText(budgetRes))
	}

	cancel()
	<-serverErr
}

func TestFlagSet_Parsing(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		wantPos   []string
		wantHelp  bool
		wantErr   string
		wantFlag  string
		wantBool  bool
		wantSlice []string
		wantSeen  map[string]bool
	}{
		{
			name:     "long and short forms with equals and space",
			args:     []string{"--name", "alpha", "-f=val", "--flag", "pos1"},
			wantPos:  []string{"pos1"},
			wantFlag: "alpha",
			wantBool: true,
			wantSeen: map[string]bool{"--name": true, "-n": true, "--file": true, "-f": true, "--flag": true},
		},
		{
			name:      "repeatable slice flag",
			args:      []string{"--item", "one", "--item=two", "pos"},
			wantPos:   []string{"pos"},
			wantSlice: []string{"one", "two"},
			wantSeen:  map[string]bool{"--item": true},
		},
		{
			name:     "help anywhere before double dash",
			args:     []string{"--name", "alpha", "--help", "pos"},
			wantHelp: true,
		},
		{
			name:     "short help before double dash",
			args:     []string{"pos", "-h"},
			wantHelp: true,
		},
		{
			name:     "double dash stops flag and help parsing",
			args:     []string{"--name=beta", "--", "--help", "-x", "--unknown"},
			wantPos:  []string{"--help", "-x", "--unknown"},
			wantFlag: "beta",
			wantSeen: map[string]bool{"--name": true, "--flag": false},
		},
		{
			name:    "unknown flag rejected",
			args:    []string{"--typo", "val"},
			wantErr: `unknown flag "--typo"`,
		},
		{
			name:    "missing value rejected",
			args:    []string{"--name"},
			wantErr: "flag --name requires a value",
		},
		{
			name:    "empty equals value rejected",
			args:    []string{"--name="},
			wantErr: "flag --name= requires a non-empty value",
		},
		{
			name:    "bool flag with value rejected",
			args:    []string{"--flag=true"},
			wantErr: "flag --flag does not take a value",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var nameVal, fileVal string
			var boolVal bool
			var items []string

			fs := newFlagSet()
			fs.String(&nameVal, "--name", "-n")
			fs.String(&fileVal, "--file", "-f")
			fs.Bool(&boolVal, "--flag")
			fs.StringSlice(&items, "--item")

			pos, help, err := fs.Parse(tc.args)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if help != tc.wantHelp {
				t.Fatalf("help = %v, want %v", help, tc.wantHelp)
			}
			if tc.wantHelp {
				return
			}
			if !slices.Equal(pos, tc.wantPos) {
				t.Fatalf("pos = %v, want %v", pos, tc.wantPos)
			}
			if nameVal != tc.wantFlag {
				t.Fatalf("nameVal = %q, want %q", nameVal, tc.wantFlag)
			}
			if boolVal != tc.wantBool {
				t.Fatalf("boolVal = %v, want %v", boolVal, tc.wantBool)
			}
			if !slices.Equal(items, tc.wantSlice) {
				t.Fatalf("items = %v, want %v", items, tc.wantSlice)
			}
			for k, want := range tc.wantSeen {
				if got := fs.Seen(k); got != want {
					t.Fatalf("Seen(%q) = %v, want %v", k, got, want)
				}
			}
		})
	}
}

func TestCLI_FlagParsingAndHarmonization(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "brain")
	projDir := filepath.Join(t.TempDir(), "demo-proj")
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

	// 1. project style with flags before subcommand adds rule to project "demo".
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "style", "--project", "demo", "add", "Keep diffs small."}, &stdout, &stderr); code != 0 {
		t.Fatalf("project style flags-before-subcommand failed: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}
	demoStyleBytes, err := os.ReadFile(filepath.Join(brainDir, "projects", "demo", "STYLE.md"))
	if err != nil {
		t.Fatalf("expected projects/demo/STYLE.md to be created: %v", err)
	}
	if !strings.Contains(string(demoStyleBytes), "Keep diffs small.") {
		t.Fatalf("expected rule in projects/demo/STYLE.md, got:\n%s", string(demoStyleBytes))
	}

	// Replace with and without --section/-s (testing explicit presence tracking).
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "style", "--project", "demo", "replace", "Keep diffs small.", "Keep pull requests focused."}, &stdout, &stderr); code != 0 {
		t.Fatalf("project style replace failed: code=%d err=%q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "style", "--project", "demo", "-s", "Review", "replace", "Keep pull requests focused.", "Keep PRs small."}, &stdout, &stderr); code != 0 {
		t.Fatalf("project style replace -s failed: code=%d err=%q", code, stderr.String())
	}
	demoStyleBytes, _ = os.ReadFile(filepath.Join(brainDir, "projects", "demo", "STYLE.md"))
	if !strings.Contains(string(demoStyleBytes), "## Review") || !strings.Contains(string(demoStyleBytes), "Keep PRs small.") {
		t.Fatalf("expected rule moved under Review section:\n%s", string(demoStyleBytes))
	}

	// 2. forget with -- allows queries starting with '-'.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"learn", "--", "-dash-prefixed rule"}, &stdout, &stderr); code != 0 {
		t.Fatalf("learn -- -dash-prefixed rule failed: code=%d err=%q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"forget", "--", "-dash-prefixed"}, &stdout, &stderr); code != 0 {
		t.Fatalf("forget -- -dash-prefixed failed: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	// 3. init --source works alongside legacy --from.
	copyViaSource := filepath.Join(t.TempDir(), "copy-source")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"init", copyViaSource, "--source", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init --source failed: code=%d err=%q", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(copyViaSource, "AGENTS.md")); err != nil {
		t.Fatalf("init --source did not copy AGENTS.md: %v", err)
	}

	// 4. project show --doc, --file, and -f all work.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "status", "--project", "demo", "--goal", "Ship CLI"}, &stdout, &stderr); code != 0 {
		t.Fatalf("project status write failed: code=%d err=%q", code, stderr.String())
	}
	for _, flag := range []string{"--doc", "--file", "-f"} {
		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"project", "show", "--project", "demo", flag, "status"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Ship CLI") {
			t.Fatalf("project show %s status failed: code=%d out=%q err=%q", flag, code, stdout.String(), stderr.String())
		}
	}

	// 5. sync/unsync --scope project|global alias works alongside --project/--global.
	origWD, _ := os.Getwd()
	if err := os.Chdir(projDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"sync", "--scope", "project", "--dry-run"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "scope: project") {
		t.Fatalf("sync --scope project failed: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"unsync", "--scope=project", "--dry-run"}, &stdout, &stderr); code != 0 {
		t.Fatalf("unsync --scope=project failed: code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}

	// 6. Table-driven error cases: every invalid flag, conflicting argument, or misplaced write flag exits 2 with "error: ".
	handoffDir := filepath.Join(t.TempDir(), "handoff-check")
	if err := os.MkdirAll(handoffDir, 0o755); err != nil {
		t.Fatal(err)
	}

	errorCases := []struct {
		name       string
		args       []string
		wantStderr string
	}{
		{
			name:       "project style list extra positional",
			args:       []string{"project", "style", "list", "extra"},
			wantStderr: "error:",
		},
		{
			name:       "project style default list with --push",
			args:       []string{"project", "style", "--push"},
			wantStderr: "error:",
		},
		{
			name:       "project style default list with --section",
			args:       []string{"project", "style", "--section", "Go"},
			wantStderr: "error:",
		},
		{
			name:       "project style show with --push",
			args:       []string{"project", "style", "show", "--push"},
			wantStderr: "error:",
		},
		{
			name:       "project style forget with --section",
			args:       []string{"project", "style", "forget", "--section", "Go", "rule"},
			wantStderr: "error:",
		},
		{
			name:       "forget unknown flag",
			args:       []string{"forget", "--unknown", "rule"},
			wantStderr: `error: unknown flag "--unknown"`,
		},
		{
			name:       "handoff save conflicting --goal and positional",
			args:       []string{"handoff", "save", "--dir", handoffDir, "--goal", "Ship", "stray"},
			wantStderr: "error:",
		},
		{
			name:       "project status --push without write flags",
			args:       []string{"project", "status", "--push"},
			wantStderr: "error:",
		},
		{
			name:       "project status --agent without write flags",
			args:       []string{"project", "status", "--agent", "claude"},
			wantStderr: "error:",
		},
		{
			name:       "project plan --push without content",
			args:       []string{"project", "plan", "--push"},
			wantStderr: "error:",
		},
		{
			name:       "project plan --append without content",
			args:       []string{"project", "plan", "--append"},
			wantStderr: "error:",
		},
		{
			name:       "project plan --file with positional text",
			args:       []string{"project", "plan", "--file", "plan.md", "inline"},
			wantStderr: "error:",
		},
		{
			name:       "mcp unknown flag",
			args:       []string{"mcp", "--bad"},
			wantStderr: `error: unknown flag "--bad"`,
		},
		{
			name:       "sync conflicting scopes",
			args:       []string{"sync", "--project", "--global"},
			wantStderr: "error: conflicting scope",
		},
		{
			name:       "sync conflicting --scope and --global",
			args:       []string{"sync", "--scope", "project", "--global"},
			wantStderr: "error: conflicting scope",
		},
		{
			name:       "sync invalid --scope",
			args:       []string{"sync", "--scope", "invalid"},
			wantStderr: "error: invalid scope",
		},
		{
			name:       "unsync conflicting scopes",
			args:       []string{"unsync", "--scope", "global", "--project"},
			wantStderr: "error: conflicting scope",
		},
		{
			name:       "list unknown flag",
			args:       []string{"list", "--bad"},
			wantStderr: `error: unknown flag "--bad"`,
		},
		{
			name:       "pull unknown flag",
			args:       []string{"pull", "--bad"},
			wantStderr: `error: unknown flag "--bad"`,
		},
		{
			name:       "push unknown flag",
			args:       []string{"push", "--bad"},
			wantStderr: `error: unknown flag "--bad"`,
		},
		{
			name:       "status unknown flag",
			args:       []string{"status", "--bad"},
			wantStderr: `error: unknown flag "--bad"`,
		},
		{
			name:       "validate unknown flag",
			args:       []string{"validate", "--bad"},
			wantStderr: `error: unknown flag "--bad"`,
		},
	}

	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			stderr.Reset()
			code := run(tc.args, &stdout, &stderr)
			if code != 2 {
				t.Fatalf("run(%v) exit code = %d, want 2 (stdout=%q, stderr=%q)", tc.args, code, stdout.String(), stderr.String())
			}
			if !strings.Contains(stderr.String(), tc.wantStderr) {
				t.Fatalf("run(%v) stderr = %q, want substring %q", tc.args, stderr.String(), tc.wantStderr)
			}
		})
	}

	// Verify handoff save wrote no file on conflict error.
	if _, err := os.Stat(filepath.Join(handoffDir, ".relic", "memory.md")); !os.IsNotExist(err) {
		t.Fatalf("expected handoff save conflict to write no file, got stat err=%v", err)
	}

	// 7. Every command --help writes to stdout and exits 0.
	helpCases := [][]string{
		{"--help"},
		{"init", "--help"},
		{"use", "--help"},
		{"list", "--help"},
		{"sync", "--help"},
		{"unsync", "--help"},
		{"handoff", "--help"},
		{"handoff", "save", "--help"},
		{"project", "--help"},
		{"project", "style", "--project", "demo", "--help"},
		{"learn", "--help"},
		{"forget", "--help"},
		{"replace", "--help"},
		{"pull", "--help"},
		{"push", "--help"},
		{"status", "--help"},
		{"validate", "--help"},
		{"compile", "--help"},
		{"mcp", "--help"},
	}
	for _, args := range helpCases {
		t.Run("help_"+strings.Join(args, "_"), func(t *testing.T) {
			stdout.Reset()
			stderr.Reset()
			code := run(args, &stdout, &stderr)
			if code != 0 {
				t.Fatalf("run(%v) exit code = %d, want 0 (stderr=%q)", args, code, stderr.String())
			}
			if stdout.Len() == 0 {
				t.Fatalf("run(%v) wrote nothing to stdout", args)
			}
			if stderr.Len() != 0 {
				t.Fatalf("run(%v) wrote unexpected stderr: %q", args, stderr.String())
			}
		})
	}
}
