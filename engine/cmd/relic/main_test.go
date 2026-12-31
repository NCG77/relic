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

func TestCLI_PullDryRunDivergedAndProgress(t *testing.T) {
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
	runTestGit(t, localClone, "config", "user.email", "test@example.com")
	runTestGit(t, localClone, "config", "user.name", "Test User")
	if code := run([]string{"use", localClone}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	// Remote advances so branch is fast-forwardable.
	writeCLIFile(t, filepath.Join(seedDir, "STYLE.md"), "# Style\n\n- Remote rule.\n")
	runTestGit(t, seedDir, "add", "STYLE.md")
	runTestGit(t, seedDir, "commit", "-m", "remote update")
	runTestGit(t, seedDir, "push")

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"pull", "--dry-run"}, &stdout, &stderr); code != 0 {
		t.Fatalf("fast-forward pull --dry-run failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "Fetching updates") {
		t.Fatalf("expected progress message on stderr, got: %q", stderr.String())
	}
	if !strings.Contains(stdout.String(), "Run `relic pull` to apply these updates.") {
		t.Fatalf("expected fast-forward dry-run hint on stdout, got:\n%s", stdout.String())
	}

	// Make a diverging local commit.
	writeCLIFile(t, filepath.Join(localClone, "STYLE.md"), "# Style\n\n- Local rule.\n")
	runTestGit(t, localClone, "add", "STYLE.md")
	runTestGit(t, localClone, "commit", "-m", "local diverge")

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"pull", "--dry-run"}, &stdout, &stderr); code != 0 {
		t.Fatalf("diverged pull --dry-run failed: code=%d stderr=%s", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "Run `relic pull`") {
		t.Fatalf("diverged dry-run must not advise running `relic pull`, stdout:\n%s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "diverged") || !strings.Contains(stderr.String(), "pull --rebase") {
		t.Fatalf("expected divergence warning and rebase guidance on stderr, got:\n%s", stderr.String())
	}

	// Applying pull on diverged branch must exit 1 with classified hint.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"pull"}, &stdout, &stderr); code != 1 {
		t.Fatalf("expected exit 1 on diverged pull, got code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "hint:") {
		t.Fatalf("expected classified hint on stderr, got:\n%s", stderr.String())
	}
}

func TestCLI_PushGuardsRemoteAndReportsProgress(t *testing.T) {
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

	// Register a cached remote entry in config.json.
	cachedDir := filepath.Join(t.TempDir(), "cached-remote")
	runTestGit(t, "", "clone", remoteDir, cachedDir)
	cfg := &config.Config{
		ActiveBrain: "example/brain",
		Brains: map[string]config.BrainEntry{
			"example/brain": {
				Name:      "example/brain",
				Source:    "example/brain",
				CloneURL:  "https://github.com/example/brain.git",
				LocalPath: cachedDir,
				BrainDir:  cachedDir,
				IsRemote:  true,
			},
		},
	}
	if err := config.Save(cfg); err != nil {
		t.Fatalf("config.Save error: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"push"}, &stdout, &stderr); code != 1 {
		t.Fatalf("expected exit 1 when pushing cached remote brain, got code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "relic use <local-path>") {
		t.Fatalf("expected `relic use <local-path>` hint on stderr, got:\n%s", stderr.String())
	}
	if strings.Contains(stderr.String(), "Pushing ") {
		t.Fatalf("expected remote push guard to block before invoking git push, stderr:\n%s", stderr.String())
	}

	// Switch to a local clone and verify push reports progress on stderr and succeeds.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"use", seedDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use local failed: %s", stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"push"}, &stdout, &stderr); code != 0 {
		t.Fatalf("push local failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "Pushing ") {
		t.Fatalf("expected push progress on stderr, got: %q", stderr.String())
	}
	if !strings.Contains(stdout.String(), "Pushed ") || strings.Contains(stdout.String(), "Pushing ") {
		t.Fatalf("expected clean stdout with push confirmation, got: %q", stdout.String())
	}
}

func TestCLI_RemoteUseReportsProgress(t *testing.T) {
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

	// Redirect https://github.com/example/brain.git to the local bare repo via global git config.
	globalCfg := filepath.Join(t.TempDir(), "global.gitconfig")
	writeCLIFile(t, globalCfg, fmt.Sprintf("[url %q]\n\tinsteadOf = https://github.com/example/brain.git\n", filepath.ToSlash(remoteDir)))
	t.Setenv("GIT_CONFIG_GLOBAL", globalCfg)

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"use", "example/brain"}, &stdout, &stderr); code != 0 {
		t.Fatalf("remote use failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "Cloning https://github.com/example/brain...") {
		t.Fatalf("expected clone progress on stderr, got: %q", stderr.String())
	}
	if strings.Contains(stdout.String(), "Cloning ") {
		t.Fatalf("progress message leaked to stdout: %q", stdout.String())
	}

	// Second use without --refresh uses cache and should not emit network progress.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"use", "example/brain"}, &stdout, &stderr); code != 0 {
		t.Fatalf("cached use failed: code=%d stderr=%s", code, stderr.String())
	}
	if strings.Contains(stderr.String(), "Cloning ") || strings.Contains(stderr.String(), "Fetching updates") {
		t.Fatalf("unexpected network progress on cached use: %q", stderr.String())
	}

	// Use with --refresh emits fetch progress on stderr.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"use", "example/brain", "--refresh"}, &stdout, &stderr); code != 0 {
		t.Fatalf("refresh use failed: code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "Fetching updates for https://github.com/example/brain...") {
		t.Fatalf("expected refresh progress on stderr, got: %q", stderr.String())
	}
}

func TestCLI_NonZeroExitOnFailedPushCommitAndSync(t *testing.T) {
	// 1. Project command with --push when no remote is configured must exit 1.
	t.Run("project_push_missing_remote", func(t *testing.T) {
		t.Setenv("RELIC_HOME", t.TempDir())
		brainDir := filepath.Join(t.TempDir(), "brain")
		projDir := filepath.Join(t.TempDir(), "my-app")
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

		stdout.Reset()
		stderr.Reset()
		code := run([]string{"project", "note", "--dir", projDir, "--push", "Ship v1"}, &stdout, &stderr)
		if code != 1 {
			t.Fatalf("expected exit 1 on failed --push, got code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
		if !strings.Contains(stderr.String(), "Pushing ") || !strings.Contains(stderr.String(), "no remote or upstream branch") {
			t.Fatalf("expected push progress and classified missing-remote error on stderr, got:\n%s", stderr.String())
		}
	})

	// 2. Project command with --push on a cached remote brain must exit 1.
	t.Run("project_push_cached_remote", func(t *testing.T) {
		t.Setenv("RELIC_HOME", t.TempDir())
		brainDir := filepath.Join(t.TempDir(), "cached-brain")
		projDir := filepath.Join(t.TempDir(), "my-app")
		var stdout, stderr bytes.Buffer

		if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
			t.Fatalf("init failed: %s", stderr.String())
		}
		initGitRepo(t, brainDir)
		cfg := &config.Config{
			ActiveBrain: "example/brain",
			Brains: map[string]config.BrainEntry{
				"example/brain": {
					Name:      "example/brain",
					Source:    "example/brain",
					CloneURL:  "https://github.com/example/brain.git",
					LocalPath: brainDir,
					BrainDir:  brainDir,
					IsRemote:  true,
				},
			},
		}
		if err := config.Save(cfg); err != nil {
			t.Fatalf("config.Save error: %v", err)
		}
		if err := os.MkdirAll(projDir, 0o755); err != nil {
			t.Fatal(err)
		}
		runTestGit(t, projDir, "init")

		stdout.Reset()
		stderr.Reset()
		code := run([]string{"project", "note", "--dir", projDir, "--push", "Ship v2"}, &stdout, &stderr)
		if code != 1 {
			t.Fatalf("expected exit 1 on cached remote --push, got code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
		if !strings.Contains(stderr.String(), "relic use <local-path>") {
			t.Fatalf("expected `relic use <local-path>` hint on stderr, got:\n%s", stderr.String())
		}
	})

	// 3. Style mutation (`relic learn`) whose auto-commit fails (missing git identity) must exit 1.
	t.Run("style_learn_auto_commit_failure", func(t *testing.T) {
		t.Setenv("RELIC_HOME", t.TempDir())
		emptyCfg := filepath.Join(t.TempDir(), "empty.gitconfig")
		writeCLIFile(t, emptyCfg, "")
		t.Setenv("GIT_CONFIG_GLOBAL", emptyCfg)
		t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
		t.Setenv("GIT_AUTHOR_NAME", "")
		t.Setenv("GIT_AUTHOR_EMAIL", "")
		t.Setenv("GIT_COMMITTER_NAME", "")
		t.Setenv("GIT_COMMITTER_EMAIL", "")

		brainDir := filepath.Join(t.TempDir(), "brain")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
			t.Fatalf("init failed: %s", stderr.String())
		}
		runTestGit(t, brainDir, "init")
		if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
			t.Fatalf("use failed: %s", stderr.String())
		}

		stdout.Reset()
		stderr.Reset()
		code := run([]string{"learn", "Always check error returns."}, &stdout, &stderr)
		if code != 1 {
			t.Fatalf("expected exit 1 on failed auto-commit, got code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
		if !strings.Contains(stderr.String(), "git author identity is not configured") {
			t.Fatalf("expected missing-identity hint on stderr, got:\n%s", stderr.String())
		}
	})

	// 4. `relic handoff save --sync` when sync fails (no active brain) must exit 1.
	t.Run("handoff_sync_failure", func(t *testing.T) {
		t.Setenv("RELIC_HOME", t.TempDir())
		projDir := filepath.Join(t.TempDir(), "proj")
		if err := os.MkdirAll(projDir, 0o755); err != nil {
			t.Fatal(err)
		}
		runTestGit(t, projDir, "init")

		var stdout, stderr bytes.Buffer
		code := run([]string{"handoff", "save", "--dir", projDir, "--goal", "Test sync failure", "--sync"}, &stdout, &stderr)
		if code != 1 {
			t.Fatalf("expected exit 1 on failed handoff --sync, got code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
		}
		if !strings.Contains(stderr.String(), "sync failed") {
			t.Fatalf("expected sync failure message on stderr, got:\n%s", stderr.String())
		}
	})
}
