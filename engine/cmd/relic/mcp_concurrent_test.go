package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/NCG77/relic/engine/internal/keyedlock"
)

func TestMCP_ConcurrentWritesAndReads(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "concurrent-brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	initGitRepo(t, brainDir)
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	projDir := t.TempDir()
	runTestGit(t, projDir, "init")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server := newMCPServer("", "", true)
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Run(ctx, serverTransport) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "concurrent-test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect error: %v", err)
	}
	defer session.Close()

	// Seed one rule that we will later replace and forget concurrently with other writes.
	seedRule := "Temporary rule to replace concurrently."
	seedRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "save_style_rule",
		Arguments: map[string]any{"section": "General", "rule": seedRule},
	})
	if err != nil || seedRes.IsError {
		t.Fatalf("seed save_style_rule failed: err=%v text=%q", err, firstMCPText(seedRes))
	}

	const (
		styleWriters   = 8
		contextWriters = 8
		memoryWriters  = 6
		readers        = 6
	)

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []string
	)
	recordErr := func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		errs = append(errs, fmt.Sprintf(format, args...))
	}

	// Concurrent save_style_rule calls.
	for i := range styleWriters {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			rule := fmt.Sprintf("Concurrent style rule %02d must be preserved.", idx)
			res, callErr := session.CallTool(ctx, &mcp.CallToolParams{
				Name: "save_style_rule",
				Arguments: map[string]any{
					"section": "Concurrency",
					"rule":    rule,
				},
			})
			text := firstMCPText(res)
			if callErr != nil || (res != nil && res.IsError) {
				recordErr("save_style_rule[%d] failed: err=%v text=%q", idx, callErr, text)
				return
			}
			if strings.Contains(text, "git commit warning") {
				recordErr("save_style_rule[%d] hit git commit warning: %q", idx, text)
			}
		}(i)
	}

	// Concurrent replace_style_rule -> forget_style_rule sequence alongside other writes.
	wg.Add(1)
	go func() {
		defer wg.Done()
		repRes, repErr := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "replace_style_rule",
			Arguments: map[string]any{
				"old_match": "Temporary rule to replace concurrently",
				"new_rule":  "Replaced temporary rule for deletion.",
			},
		})
		if repErr != nil || (repRes != nil && repRes.IsError) {
			recordErr("replace_style_rule failed: err=%v text=%q", repErr, firstMCPText(repRes))
			return
		}
		if strings.Contains(firstMCPText(repRes), "git commit warning") {
			recordErr("replace_style_rule hit git commit warning: %q", firstMCPText(repRes))
			return
		}

		fgtRes, fgtErr := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "forget_style_rule",
			Arguments: map[string]any{"match": "Replaced temporary rule for deletion"},
		})
		if fgtErr != nil || (fgtRes != nil && fgtRes.IsError) {
			recordErr("forget_style_rule failed: err=%v text=%q", fgtErr, firstMCPText(fgtRes))
			return
		}
		if strings.Contains(firstMCPText(fgtRes), "git commit warning") {
			recordErr("forget_style_rule hit git commit warning: %q", firstMCPText(fgtRes))
		}
	}()

	// Concurrent save_project_context calls.
	for i := range contextWriters {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, callErr := session.CallTool(ctx, &mcp.CallToolParams{
				Name: "save_project_context",
				Arguments: map[string]any{
					"project":       "concurrent-app",
					"project_dir":   projDir,
					"decisions":     []string{fmt.Sprintf("Concurrent decision %02d recorded cleanly", idx)},
					"style_section": "Project Concurrency",
					"style_rules":   []string{fmt.Sprintf("Project style rule %02d must persist.", idx)},
					"agent":         "test-agent",
				},
			})
			text := firstMCPText(res)
			if callErr != nil || (res != nil && res.IsError) {
				recordErr("save_project_context[%d] failed: err=%v text=%q", idx, callErr, text)
				return
			}
			if strings.Contains(text, "git commit warning") {
				recordErr("save_project_context[%d] hit git commit warning: %q", idx, text)
			}
		}(i)
	}

	// Concurrent save_project_memory calls.
	for i := range memoryWriters {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, callErr := session.CallTool(ctx, &mcp.CallToolParams{
				Name: "save_project_memory",
				Arguments: map[string]any{
					"project_dir": projDir,
					"goal":        fmt.Sprintf("Concurrent memory goal %02d", idx),
					"next_steps":  []string{fmt.Sprintf("Verify step %02d", idx)},
					"agent":       "test-agent",
				},
			})
			text := firstMCPText(res)
			if callErr != nil || (res != nil && res.IsError) {
				recordErr("save_project_memory[%d] failed: err=%v text=%q", idx, callErr, text)
				return
			}
			if strings.Contains(text, "git exclude warning") {
				recordErr("save_project_memory[%d] hit git exclude warning: %q", idx, text)
			}
		}(i)
	}

	// Concurrent read-only tool calls running alongside writes.
	readCalls := []struct {
		name string
		args map[string]any
	}{
		{name: "get_style"},
		{name: "list_skills"},
		{name: "load_skill", args: map[string]any{"skill_name": "no-comments"}},
		{name: "load_profile", args: map[string]any{"profile": "coding"}},
		{name: "get_project_memory", args: map[string]any{"project_dir": projDir}},
		{name: "list_projects"},
		{name: "get_project_context", args: map[string]any{"project": "concurrent-app"}},
	}
	for i := range readers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := range readCalls {
				rc := readCalls[(idx+j)%len(readCalls)]
				res, callErr := session.CallTool(ctx, &mcp.CallToolParams{
					Name:      rc.name,
					Arguments: rc.args,
				})
				if callErr != nil || (res != nil && res.IsError) {
					recordErr("read %s[%d] failed: err=%v text=%q", rc.name, idx, callErr, firstMCPText(res))
				}
			}
		}(i)
	}

	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("concurrent MCP calls had %d error(s):\n%s", len(errs), strings.Join(errs, "\n"))
	}

	// Verify all global STYLE.md rules persisted and the forgotten rule is absent.
	styleBytes, err := os.ReadFile(filepath.Join(brainDir, "STYLE.md"))
	if err != nil {
		t.Fatalf("read STYLE.md: %v", err)
	}
	styleText := string(styleBytes)
	for i := range styleWriters {
		want := fmt.Sprintf("Concurrent style rule %02d must be preserved.", i)
		if !strings.Contains(styleText, want) {
			t.Errorf("STYLE.md missing rule %q", want)
		}
	}
	if strings.Contains(styleText, "Temporary rule to replace concurrently") || strings.Contains(styleText, "Replaced temporary rule for deletion") {
		t.Errorf("STYLE.md still contains forgotten rule:\n%s", styleText)
	}

	// Verify all project context decisions and style rules persisted.
	decisionsBytes, err := os.ReadFile(filepath.Join(brainDir, "projects", "concurrent-app", "DECISIONS.md"))
	if err != nil {
		t.Fatalf("read DECISIONS.md: %v", err)
	}
	decisionsText := string(decisionsBytes)
	for i := range contextWriters {
		want := fmt.Sprintf("Concurrent decision %02d recorded cleanly", i)
		if !strings.Contains(decisionsText, want) {
			t.Errorf("DECISIONS.md missing decision %q", want)
		}
	}

	projStyleBytes, err := os.ReadFile(filepath.Join(brainDir, "projects", "concurrent-app", "STYLE.md"))
	if err != nil {
		t.Fatalf("read project STYLE.md: %v", err)
	}
	projStyleText := string(projStyleBytes)
	for i := range contextWriters {
		want := fmt.Sprintf("Project style rule %02d must persist.", i)
		if !strings.Contains(projStyleText, want) {
			t.Errorf("project STYLE.md missing rule %q", want)
		}
	}

	// Verify project memory file exists and contains a complete snapshot.
	memBytes, err := os.ReadFile(filepath.Join(projDir, ".relic", "memory.md"))
	if err != nil {
		t.Fatalf("read .relic/memory.md: %v", err)
	}
	if !strings.Contains(string(memBytes), "Concurrent memory goal ") {
		t.Errorf("unexpected .relic/memory.md content:\n%s", string(memBytes))
	}

	// Verify git working tree is clean and no lock file remains.
	if status := runTestGitOutput(t, brainDir, "status", "--porcelain"); status != "" {
		t.Errorf("expected clean git status after concurrent MCP writes, got:\n%s", status)
	}
	if _, err := os.Stat(filepath.Join(brainDir, ".git", "index.lock")); !os.IsNotExist(err) {
		t.Errorf("unexpected .git/index.lock present after concurrent MCP writes: %v", err)
	}

	cancel()
	<-serverErr
}

func TestMCP_SaveProjectMemoryDoesNotBlockBehindBrainWrite(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "locked-brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	initGitRepo(t, brainDir)
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	projDir := t.TempDir()
	runTestGit(t, projDir, "init")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var writeLocks keyedlock.Locker
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server := newMCPServerWithLocks("", "", true, &writeLocks)
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Run(ctx, serverTransport) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "nonblocking-test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect error: %v", err)
	}
	defer session.Close()

	// Hold the canonical brain lock to simulate an active brain commit.
	unlockBrain := writeLocks.LockPath(brainDir)
	defer unlockBrain()

	// 1. A brain write (save_style_rule) must wait while the brain lock is held.
	brainDone := make(chan error, 1)
	go func() {
		res, callErr := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "save_style_rule",
			Arguments: map[string]any{
				"section": "General",
				"rule":    "Rule committed while disjoint project memory writes proceed.",
			},
		})
		if callErr != nil {
			brainDone <- callErr
			return
		}
		if res != nil && res.IsError {
			brainDone <- fmt.Errorf("save_style_rule error: %s", firstMCPText(res))
			return
		}
		brainDone <- nil
	}()

	// 2. save_project_memory on a disjoint project repo must complete immediately
	// without waiting for the brain lock.
	memDone := make(chan error, 1)
	go func() {
		res, callErr := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "save_project_memory",
			Arguments: map[string]any{
				"project_dir": projDir,
				"goal":        "Proceed without blocking behind brain commit",
				"agent":       "test-agent",
			},
		})
		if callErr != nil {
			memDone <- callErr
			return
		}
		if res != nil && res.IsError {
			memDone <- fmt.Errorf("save_project_memory error: %s", firstMCPText(res))
			return
		}
		memDone <- nil
	}()

	select {
	case memErr := <-memDone:
		if memErr != nil {
			t.Fatalf("save_project_memory failed: %v", memErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("save_project_memory blocked behind unrelated brain write")
	}

	// Verify save_style_rule is still waiting on the brain lock.
	select {
	case brainErr := <-brainDone:
		t.Fatalf("save_style_rule completed while brain lock was still held (err=%v)", brainErr)
	case <-time.After(50 * time.Millisecond):
	}

	// Release the brain lock and verify save_style_rule completes cleanly.
	unlockBrain()
	select {
	case brainErr := <-brainDone:
		if brainErr != nil {
			t.Fatalf("save_style_rule failed: %v", brainErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for save_style_rule to complete after releasing brain lock")
	}

	memBytes, err := os.ReadFile(filepath.Join(projDir, ".relic", "memory.md"))
	if err != nil {
		t.Fatalf("read .relic/memory.md: %v", err)
	}
	if !strings.Contains(string(memBytes), "Proceed without blocking behind brain commit") {
		t.Errorf("unexpected .relic/memory.md content:\n%s", string(memBytes))
	}

	if got := writeLocks.Len(); got != 0 {
		t.Errorf("writeLocks.Len() = %d after operations completed, want 0", got)
	}

	cancel()
	<-serverErr
}

func TestMCP_ConcurrentDisjointProjectMemories(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	const numRepos = 8
	repos := make([]string, numRepos)
	for i := range numRepos {
		dir := t.TempDir()
		runTestGit(t, dir, "init")
		repos[i] = dir
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server := newMCPServer("", "", true)
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Run(ctx, serverTransport) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "disjoint-memory-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect error: %v", err)
	}
	defer session.Close()

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []string
	)
	for i, dir := range repos {
		wg.Add(1)
		go func(idx int, projDir string) {
			defer wg.Done()
			res, callErr := session.CallTool(ctx, &mcp.CallToolParams{
				Name: "save_project_memory",
				Arguments: map[string]any{
					"project_dir": projDir,
					"goal":        fmt.Sprintf("Disjoint repo %02d goal", idx),
					"next_steps":  []string{fmt.Sprintf("Step %02d", idx)},
					"agent":       "test-agent",
				},
			})
			text := firstMCPText(res)
			if callErr != nil || (res != nil && res.IsError) {
				mu.Lock()
				errs = append(errs, fmt.Sprintf("repo[%d] failed: err=%v text=%q", idx, callErr, text))
				mu.Unlock()
				return
			}
			if strings.Contains(text, "git exclude warning") {
				mu.Lock()
				errs = append(errs, fmt.Sprintf("repo[%d] hit git exclude warning: %q", idx, text))
				mu.Unlock()
			}
		}(i, dir)
	}
	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("disjoint save_project_memory errors:\n%s", strings.Join(errs, "\n"))
	}

	for i, dir := range repos {
		data, readErr := os.ReadFile(filepath.Join(dir, ".relic", "memory.md"))
		if readErr != nil {
			t.Fatalf("read repo[%d] memory.md: %v", i, readErr)
		}
		want := fmt.Sprintf("Disjoint repo %02d goal", i)
		if !strings.Contains(string(data), want) {
			t.Errorf("repo[%d] memory.md missing %q", i, want)
		}
	}

	cancel()
	<-serverErr
}
