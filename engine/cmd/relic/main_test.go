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

func TestCLI_HandoffAndProjectMergeReplaceAndPlanGuard(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "brain")
	projDir := filepath.Join(t.TempDir(), "guard-svc")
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

	// Usage text documents merge-by-default and --replace.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"handoff", "--help"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "--replace") {
		t.Fatalf("handoff --help missing --replace: code=%d out=%q", code, stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "--help"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "--replace") || !strings.Contains(stdout.String(), "PLAN.md") {
		t.Fatalf("project --help missing expected notes: code=%d out=%q", code, stdout.String())
	}

	// 1. Handoff save merges partial updates by default and supports --replace.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{
		"handoff", "save", "--dir", projDir,
		"--goal", "Old goal",
		"--decision", "Use Go",
		"--done", "Scaffolded CLI",
		"--next", "Add merge logic",
		"--blocker", "Need fixtures",
		"--agent", "antigravity",
	}, &stdout, &stderr); code != 0 {
		t.Fatalf("initial handoff save failed: code=%d err=%s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"handoff", "save", "--dir", projDir, "--goal", "New goal"}, &stdout, &stderr); code != 0 {
		t.Fatalf("partial handoff save failed: code=%d err=%s", code, stderr.String())
	}

	memData, err := os.ReadFile(filepath.Join(projDir, ".relic", "memory.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"New goal", "Use Go", "Scaffolded CLI", "Add merge logic", "Need fixtures"} {
		if !strings.Contains(string(memData), want) {
			t.Fatalf("partial handoff save missing %q:\n%s", want, string(memData))
		}
	}
	if strings.Contains(string(memData), "Old goal") {
		t.Fatalf("expected Old goal to be replaced:\n%s", string(memData))
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"handoff", "save", "--dir", projDir, "--replace", "--goal", "Clean slate"}, &stdout, &stderr); code != 0 {
		t.Fatalf("replace handoff save failed: code=%d err=%s", code, stderr.String())
	}
	memData, err = os.ReadFile(filepath.Join(projDir, ".relic", "memory.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(memData), "Clean slate") || strings.Contains(string(memData), "Use Go") || strings.Contains(string(memData), "Need fixtures") {
		t.Fatalf("handoff save --replace did not overwrite snapshot:\n%s", string(memData))
	}

	// 2. Project status merges partial updates by default and supports --replace.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "init", "--dir", projDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("project init failed: code=%d err=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{
		"project", "status", "--dir", projDir,
		"--goal", "Build parser",
		"--decision", "Zero deps",
		"--done", "Added lexer",
		"--next", "Write parser",
		"--blocker", "Edge cases",
	}, &stdout, &stderr); code != 0 {
		t.Fatalf("initial project status failed: code=%d err=%s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "status", "--dir", projDir, "--next", "Ship PR"}, &stdout, &stderr); code != 0 {
		t.Fatalf("partial project status failed: code=%d err=%s", code, stderr.String())
	}
	statusPath := filepath.Join(brainDir, "projects", "guard-svc", "STATUS.md")
	statusData, err := os.ReadFile(statusPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Build parser", "Zero deps", "Added lexer", "Ship PR", "Edge cases"} {
		if !strings.Contains(string(statusData), want) {
			t.Fatalf("partial project status missing %q:\n%s", want, string(statusData))
		}
	}
	if strings.Contains(string(statusData), "Write parser") {
		t.Fatalf("expected old Next Steps to be replaced:\n%s", string(statusData))
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "status", "--dir", projDir, "--replace"}, &stdout, &stderr); code != 2 {
		t.Fatalf("project status --replace without fields want exit 2, got %d", code)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "status", "--dir", projDir, "--replace", "--goal", "Fresh sprint"}, &stdout, &stderr); code != 0 {
		t.Fatalf("replace project status failed: code=%d err=%s", code, stderr.String())
	}
	statusData, err = os.ReadFile(statusPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(statusData), "Fresh sprint") || strings.Contains(string(statusData), "Zero deps") {
		t.Fatalf("project status --replace did not overwrite snapshot:\n%s", string(statusData))
	}

	// 3. Project plan allows first write over Init scaffold, then guards overwrites.
	planPath := filepath.Join(brainDir, "projects", "guard-svc", "PLAN.md")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "plan", "--dir", projDir, "## Phase 1\n\n- Initial roadmap"}, &stdout, &stderr); code != 0 {
		t.Fatalf("first project plan over Init scaffold failed: code=%d err=%s", code, stderr.String())
	}
	planBefore, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "plan", "--dir", projDir, "Accidental overwrite"}, &stdout, &stderr); code == 0 {
		t.Fatal("expected unflagged project plan on populated PLAN.md to fail")
	}
	if !strings.Contains(stderr.String(), "--append") || !strings.Contains(stderr.String(), "--replace") {
		t.Fatalf("expected stderr to mention --append and --replace, got: %q", stderr.String())
	}
	planAfterFail, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(planAfterFail) != string(planBefore) {
		t.Fatalf("PLAN.md was modified on rejected CLI overwrite:\n%s", string(planAfterFail))
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "plan", "--dir", projDir, "--append", "--replace", "Conflict"}, &stdout, &stderr); code != 2 {
		t.Fatalf("project plan --append --replace want exit 2, got %d (stderr=%q)", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "plan", "--dir", projDir, "--append", "## Phase 2\n\n- Follow-up"}, &stdout, &stderr); code != 0 {
		t.Fatalf("project plan --append failed: code=%d err=%s", code, stderr.String())
	}
	planAppended, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(planAppended), "Initial roadmap") || !strings.Contains(string(planAppended), "Follow-up") {
		t.Fatalf("unexpected appended PLAN.md:\n%s", string(planAppended))
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"project", "plan", "--dir", projDir, "--replace", "## New Plan\n\n- Replaced"}, &stdout, &stderr); code != 0 {
		t.Fatalf("project plan --replace failed: code=%d err=%s", code, stderr.String())
	}
	planReplaced, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(planReplaced), "Initial roadmap") || !strings.Contains(string(planReplaced), "Replaced") {
		t.Fatalf("unexpected replaced PLAN.md:\n%s", string(planReplaced))
	}
}

func TestMCP_MergeStatusReplaceAndPlanGuard(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "mcp-guard-brain")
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

	// Verify MCP tool schemas expose replace and plan_replace.
	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools error: %v", err)
	}
	schemaHasProp := func(tool *mcp.Tool, prop string) bool {
		m, ok := tool.InputSchema.(map[string]any)
		if !ok {
			return false
		}
		props, ok := m["properties"].(map[string]any)
		if !ok {
			return false
		}
		_, exists := props[prop]
		return exists
	}
	checkedMem, checkedCtx := false, false
	for _, tool := range listed.Tools {
		if tool.Name == "save_project_memory" {
			checkedMem = true
			if !schemaHasProp(tool, "replace") {
				t.Fatalf("save_project_memory schema missing 'replace' property: %#v", tool.InputSchema)
			}
		}
		if tool.Name == "save_project_context" {
			checkedCtx = true
			if !schemaHasProp(tool, "replace") || !schemaHasProp(tool, "plan_replace") {
				t.Fatalf("save_project_context schema missing 'replace' or 'plan_replace': %#v", tool.InputSchema)
			}
		}
	}
	if !checkedMem || !checkedCtx {
		t.Fatalf("expected both save_project_memory and save_project_context tools, got mem=%v ctx=%v", checkedMem, checkedCtx)
	}

	projDir := t.TempDir()
	runTestGit(t, projDir, "init")

	// 1. save_project_memory merges by default and supports replace: true.
	if res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_memory",
		Arguments: map[string]any{
			"project_dir": projDir,
			"goal":        "Initial MCP goal",
			"decisions":   []string{"Decision A"},
			"completed":   []string{"Done A"},
			"next_steps":  []string{"Next A"},
			"blockers":    []string{"Blocker A"},
			"agent":       "antigravity",
		},
	}); err != nil || (res != nil && res.IsError) {
		t.Fatalf("initial save_project_memory failed: err=%v text=%q", err, firstMCPText(res))
	}

	if res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_memory",
		Arguments: map[string]any{
			"project_dir": projDir,
			"goal":        "Updated MCP goal",
		},
	}); err != nil || (res != nil && res.IsError) {
		t.Fatalf("partial save_project_memory failed: err=%v text=%q", err, firstMCPText(res))
	}

	getMem, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_project_memory",
		Arguments: map[string]any{"project_dir": projDir},
	})
	if err != nil {
		t.Fatalf("get_project_memory failed: %v", err)
	}
	memText := firstMCPText(getMem)
	for _, want := range []string{"Updated MCP goal", "Decision A", "Done A", "Next A", "Blocker A"} {
		if !strings.Contains(memText, want) {
			t.Fatalf("merged project memory missing %q:\n%s", want, memText)
		}
	}

	if res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_memory",
		Arguments: map[string]any{
			"project_dir": projDir,
			"goal":        "Replaced MCP goal",
			"replace":     true,
		},
	}); err != nil || (res != nil && res.IsError) {
		t.Fatalf("replace save_project_memory failed: err=%v text=%q", err, firstMCPText(res))
	}
	getMem2, _ := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_project_memory",
		Arguments: map[string]any{"project_dir": projDir},
	})
	memText2 := firstMCPText(getMem2)
	if !strings.Contains(memText2, "Replaced MCP goal") || strings.Contains(memText2, "Decision A") {
		t.Fatalf("replace=true did not overwrite project memory:\n%s", memText2)
	}

	// 2. save_project_context merges STATUS.md by default, supports replace: true, and guards PLAN.md.
	if res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_context",
		Arguments: map[string]any{
			"project":          "mcp-svc",
			"project_dir":      projDir,
			"goal":             "Ship v1",
			"status_decisions": []string{"Use HTTP/2"},
			"completed":        []string{"Built handler"},
			"next_steps":       []string{"Add metrics"},
			"blockers":         []string{"None"},
			"plan":             "## Phase 1\n\n- Initial plan",
		},
	}); err != nil || (res != nil && res.IsError) {
		t.Fatalf("initial save_project_context failed: err=%v text=%q", err, firstMCPText(res))
	}

	// Partial status update preserves other STATUS.md sections.
	if res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_context",
		Arguments: map[string]any{
			"project":     "mcp-svc",
			"project_dir": projDir,
			"next_steps":  []string{"Ship PR"},
		},
	}); err != nil || (res != nil && res.IsError) {
		t.Fatalf("partial save_project_context failed: err=%v text=%q", err, firstMCPText(res))
	}
	statusRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_project_context",
		Arguments: map[string]any{"project": "mcp-svc", "file": "status"},
	})
	if err != nil {
		t.Fatalf("get_project_context status failed: %v", err)
	}
	statusText := firstMCPText(statusRes)
	for _, want := range []string{"Ship v1", "Use HTTP/2", "Built handler", "Ship PR", "None"} {
		if !strings.Contains(statusText, want) {
			t.Fatalf("merged STATUS.md missing %q:\n%s", want, statusText)
		}
	}

	// replace: true overwrites STATUS.md.
	if res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_context",
		Arguments: map[string]any{
			"project":     "mcp-svc",
			"project_dir": projDir,
			"goal":        "Ship v2",
			"replace":     true,
		},
	}); err != nil || (res != nil && res.IsError) {
		t.Fatalf("replace save_project_context failed: err=%v text=%q", err, firstMCPText(res))
	}
	statusRes2, _ := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_project_context",
		Arguments: map[string]any{"project": "mcp-svc", "file": "status"},
	})
	if !strings.Contains(firstMCPText(statusRes2), "Ship v2") || strings.Contains(firstMCPText(statusRes2), "Use HTTP/2") {
		t.Fatalf("replace=true did not overwrite STATUS.md:\n%s", firstMCPText(statusRes2))
	}

	// Unflagged plan write on populated PLAN.md fails.
	unflaggedPlanRes, callErr := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_context",
		Arguments: map[string]any{
			"project":     "mcp-svc",
			"project_dir": projDir,
			"plan":        "## Overwrite attempt",
		},
	})
	if callErr == nil && (unflaggedPlanRes == nil || !unflaggedPlanRes.IsError) {
		t.Fatalf("expected unflagged plan overwrite over MCP to fail, got: %q", firstMCPText(unflaggedPlanRes))
	}

	// Combining plan_append and plan_replace fails.
	conflictPlanRes, conflictErr := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_context",
		Arguments: map[string]any{
			"project":      "mcp-svc",
			"project_dir":  projDir,
			"plan":         "## Conflict",
			"plan_append":  true,
			"plan_replace": true,
		},
	})
	if conflictErr == nil && (conflictPlanRes == nil || !conflictPlanRes.IsError) {
		t.Fatalf("expected plan_append + plan_replace conflict to fail, got: %q", firstMCPText(conflictPlanRes))
	}

	// plan_replace: true overwrites PLAN.md.
	if res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_context",
		Arguments: map[string]any{
			"project":      "mcp-svc",
			"project_dir":  projDir,
			"plan":         "## Phase 2\n\n- Replaced via MCP",
			"plan_replace": true,
		},
	}); err != nil || (res != nil && res.IsError) {
		t.Fatalf("plan_replace=true failed: err=%v text=%q", err, firstMCPText(res))
	}
	planRes, _ := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_project_context",
		Arguments: map[string]any{"project": "mcp-svc", "file": "plan"},
	})
	if strings.Contains(firstMCPText(planRes), "Initial plan") || !strings.Contains(firstMCPText(planRes), "Replaced via MCP") {
		t.Fatalf("unexpected PLAN.md after plan_replace=true:\n%s", firstMCPText(planRes))
	}

	cancel()
	<-serverErr
}

func TestCopyBrainBlueprint_RejectsDestinationSymlinks(t *testing.T) {
	newSourceBrain := func(t *testing.T) string {
		t.Helper()
		src := filepath.Join(t.TempDir(), "src-brain")
		writeCLIFile(t, filepath.Join(src, "AGENTS.md"), "# Source Brain\n")
		writeCLIFile(t, filepath.Join(src, "STYLE.md"), "# Style\n\n- Be clear.\n")
		writeCLIFile(t, filepath.Join(src, "skills", "custom-skill", "SKILL.md"), "---\nname: custom-skill\ndescription: Custom skill.\n---\n\n# Custom Skill\n")
		writeCLIFile(t, filepath.Join(src, "skills", "custom-skill", "references", "guide.md"), "# Guide\n")
		return src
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

	assertNoFiles := func(t *testing.T, dir string) {
		t.Helper()
		var files []string
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !d.IsDir() {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %q: %v", dir, err)
		}
		if len(files) != 0 {
			t.Fatalf("expected zero files in %q, found %v", dir, files)
		}
	}

	t.Run("symlinked destDir", func(t *testing.T) {
		src := newSourceBrain(t)
		outsideDir := t.TempDir()
		destLink := filepath.Join(t.TempDir(), "target-link")
		symlinkOrSkip(t, outsideDir, destLink)

		for _, arg := range []string{destLink, destLink + string(os.PathSeparator)} {
			if _, err := copyBrainBlueprint(src, arg); err == nil || !strings.Contains(err.Error(), "symlink") {
				t.Fatalf("copyBrainBlueprint(%q) error = %v, want symlink error", arg, err)
			}
		}
		assertNoFiles(t, outsideDir)
	})

	t.Run("symlinked skills directory", func(t *testing.T) {
		src := newSourceBrain(t)
		outsideDir := t.TempDir()
		destDir := filepath.Join(t.TempDir(), "target")
		symlinkOrSkip(t, outsideDir, filepath.Join(destDir, "skills"))

		if _, err := copyBrainBlueprint(src, destDir); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("copyBrainBlueprint() error = %v, want symlink error", err)
		}
		assertNoFiles(t, outsideDir)
	})

	t.Run("symlinked skills subdir", func(t *testing.T) {
		src := newSourceBrain(t)
		outsideDir := t.TempDir()
		destDir := filepath.Join(t.TempDir(), "target")
		symlinkOrSkip(t, outsideDir, filepath.Join(destDir, "skills", "custom-skill"))

		if _, err := copyBrainBlueprint(src, destDir); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("copyBrainBlueprint() error = %v, want symlink error", err)
		}
		assertNoFiles(t, outsideDir)
	})

	t.Run("symlinked nested references subdir", func(t *testing.T) {
		src := newSourceBrain(t)
		outsideDir := t.TempDir()
		destDir := filepath.Join(t.TempDir(), "target")
		symlinkOrSkip(t, outsideDir, filepath.Join(destDir, "skills", "custom-skill", "references"))

		if _, err := copyBrainBlueprint(src, destDir); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("copyBrainBlueprint() error = %v, want symlink error", err)
		}
		assertNoFiles(t, outsideDir)
	})

	t.Run("symlinked destination file", func(t *testing.T) {
		src := newSourceBrain(t)
		outsideFile := filepath.Join(t.TempDir(), "canary.md")
		writeCLIFile(t, outsideFile, "CANARY\n")

		destDir := filepath.Join(t.TempDir(), "target")
		symlinkOrSkip(t, outsideFile, filepath.Join(destDir, "skills", "custom-skill", "SKILL.md"))

		if _, err := copyBrainBlueprint(src, destDir); err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("copyBrainBlueprint() error = %v, want symlink error", err)
		}
		got, err := os.ReadFile(outsideFile)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "CANARY\n" {
			t.Fatalf("canary modified: got %q", string(got))
		}
	})

	t.Run("CLI init and init --from reject symlinked skills directory", func(t *testing.T) {
		t.Setenv("RELIC_HOME", t.TempDir())
		src := newSourceBrain(t)

		outsideStarter := t.TempDir()
		targetStarter := filepath.Join(t.TempDir(), "target-starter")
		symlinkOrSkip(t, outsideStarter, filepath.Join(targetStarter, "skills"))

		var stdout, stderr bytes.Buffer
		if code := run([]string{"init", targetStarter}, &stdout, &stderr); code == 0 {
			t.Fatalf("expected non-zero exit code for relic init with symlinked skills, stdout=%q", stdout.String())
		}
		assertNoFiles(t, outsideStarter)

		outsideFrom := t.TempDir()
		targetFrom := filepath.Join(t.TempDir(), "target-from")
		symlinkOrSkip(t, outsideFrom, filepath.Join(targetFrom, "skills"))

		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"init", targetFrom, "--from", src}, &stdout, &stderr); code == 0 {
			t.Fatalf("expected non-zero exit code for relic init --from with symlinked skills, stdout=%q", stdout.String())
		}
		assertNoFiles(t, outsideFrom)
	})

	t.Run("normal copy skips existing regular files", func(t *testing.T) {
		src := newSourceBrain(t)
		destDir := filepath.Join(t.TempDir(), "target")
		writeCLIFile(t, filepath.Join(destDir, "AGENTS.md"), "# Keep Existing\n")

		created, err := copyBrainBlueprint(src, destDir)
		if err != nil {
			t.Fatalf("copyBrainBlueprint() error: %v", err)
		}
		if slices.Contains(created, "AGENTS.md") {
			t.Fatalf("expected existing AGENTS.md to be skipped, created=%v", created)
		}
		if !slices.Contains(created, "STYLE.md") || !slices.Contains(created, "skills/custom-skill/SKILL.md") {
			t.Fatalf("expected missing files to be created, created=%v", created)
		}
		got, err := os.ReadFile(filepath.Join(destDir, "AGENTS.md"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "# Keep Existing\n" {
			t.Fatalf("existing AGENTS.md overwritten: got %q", string(got))
		}
	})
}
