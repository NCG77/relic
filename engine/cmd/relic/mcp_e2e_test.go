package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var (
	relicBinOnce sync.Once
	relicBinDir  string
	relicBinPath string
	relicBinErr  error
)

func buildRelicBinary(t *testing.T) string {
	t.Helper()
	relicBinOnce.Do(func() {
		dir, err := os.MkdirTemp("", "relic-e2e-bin-*")
		if err != nil {
			relicBinErr = fmt.Errorf("create temp bin dir: %w", err)
			return
		}
		relicBinDir = dir
		name := "relic"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		bin := filepath.Join(dir, name)
		cmd := exec.Command("go", "build", "-o", bin, ".")
		out, err := cmd.CombinedOutput()
		if err != nil {
			relicBinErr = fmt.Errorf("go build relic failed: %w\n%s", err, string(out))
			return
		}
		relicBinPath = bin
	})
	if relicBinErr != nil {
		t.Fatalf("buildRelicBinary: %v", relicBinErr)
	}
	return relicBinPath
}

func envWithRelicHome(relicHome string) []string {
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "RELIC_HOME=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "RELIC_HOME="+relicHome)
}

func newRelicCmd(ctx context.Context, bin, relicHome string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = envWithRelicHome(relicHome)
	return cmd
}

func setupActiveStarterBrain(t *testing.T, withGit bool) (relicHome, brainDir string) {
	t.Helper()
	relicHome = t.TempDir()
	t.Setenv("RELIC_HOME", relicHome)

	brainDir = filepath.Join(t.TempDir(), "brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init brain failed: code=%d stderr=%s", code, stderr.String())
	}
	if withGit {
		initGitRepo(t, brainDir)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use brain failed: code=%d stderr=%s", code, stderr.String())
	}
	return relicHome, brainDir
}

func connectSubprocessMCP(t *testing.T, ctx context.Context, bin, relicHome string, mcpArgs ...string) (*mcp.ClientSession, *bytes.Buffer) {
	t.Helper()
	args := append([]string{"mcp"}, mcpArgs...)
	cmd := newRelicCmd(ctx, bin, relicHome, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	transport := &mcp.CommandTransport{
		Command:           cmd,
		TerminateDuration: 3 * time.Second,
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "e2e-test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		t.Fatalf("client.Connect(%v) failed: %v\nstderr:\n%s", args, err, stderr.String())
	}
	t.Cleanup(func() { _ = session.Close() })
	return session, &stderr
}

func assertMCPToolError(t *testing.T, res *mcp.CallToolResult, err error, wantSubstr string) {
	t.Helper()
	if err == nil && (res == nil || !res.IsError) {
		t.Fatalf("expected MCP tool error containing %q, got success: %q", wantSubstr, firstMCPText(res))
	}
	msg := ""
	if err != nil {
		msg = err.Error()
	} else {
		msg = firstMCPText(res)
	}
	if wantSubstr != "" && !strings.Contains(msg, wantSubstr) {
		t.Fatalf("MCP tool error = %q, want substring %q", msg, wantSubstr)
	}
}

func TestMCPSubprocess_CommandTransport_ReadOnlyAndAllowWrites(t *testing.T) {
	bin := buildRelicBinary(t)
	relicHome, brainDir := setupActiveStarterBrain(t, true)
	writeCLIFile(t, filepath.Join(brainDir, "projects", "demo", "STATUS.md"), "# Project Status: demo\n\n## Current Goal\n\nVerify stdio transport.\n")
	runTestGit(t, brainDir, "add", ".")
	runTestGit(t, brainDir, "commit", "-m", "add demo project")

	t.Run("read-only default mode", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		session, stderr := connectSubprocessMCP(t, ctx, bin, relicHome)

		listed, err := session.ListTools(ctx, nil)
		if err != nil {
			t.Fatalf("ListTools failed: %v\nstderr:\n%s", err, stderr.String())
		}
		var names []string
		for _, tool := range listed.Tools {
			names = append(names, tool.Name)
		}
		slices.Sort(names)
		wantReadOnly := []string{
			"get_project_context",
			"get_project_memory",
			"get_style",
			"list_projects",
			"list_skills",
			"load_profile",
			"load_skill",
		}
		if !slices.Equal(names, wantReadOnly) {
			t.Fatalf("read-only tools = %v, want %v", names, wantReadOnly)
		}

		styleRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_style"})
		if err != nil || styleRes.IsError || !strings.Contains(firstMCPText(styleRes), "Personal Coding Style") {
			t.Fatalf("get_style over stdio failed: err=%v text=%q", err, firstMCPText(styleRes))
		}

		skillRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "load_skill",
			Arguments: map[string]any{"skill_name": "no-comments"},
		})
		if err != nil || skillRes.IsError || !strings.Contains(firstMCPText(skillRes), "no-comments") {
			t.Fatalf("load_skill over stdio failed: err=%v text=%q", err, firstMCPText(skillRes))
		}

		projRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "get_project_context",
			Arguments: map[string]any{"project": "demo"},
		})
		if err != nil || projRes.IsError || !strings.Contains(firstMCPText(projRes), "Verify stdio transport.") {
			t.Fatalf("get_project_context over stdio failed: err=%v text=%q", err, firstMCPText(projRes))
		}

		// Write tools must not be callable in read-only mode.
		if _, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "save_style_rule",
			Arguments: map[string]any{"rule": "Should fail over stdio."},
		}); err == nil {
			t.Fatal("expected save_style_rule to fail in read-only stdio mode")
		}
	})

	t.Run("allow-writes mode", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		session, stderr := connectSubprocessMCP(t, ctx, bin, relicHome, "--allow-writes")

		listed, err := session.ListTools(ctx, nil)
		if err != nil {
			t.Fatalf("ListTools(--allow-writes) failed: %v\nstderr:\n%s", err, stderr.String())
		}
		var names []string
		for _, tool := range listed.Tools {
			names = append(names, tool.Name)
		}
		slices.Sort(names)
		wantAll := []string{
			"forget_style_rule",
			"get_project_context",
			"get_project_memory",
			"get_style",
			"list_projects",
			"list_skills",
			"load_profile",
			"load_skill",
			"replace_style_rule",
			"save_project_context",
			"save_project_memory",
			"save_style_rule",
		}
		if !slices.Equal(names, wantAll) {
			t.Fatalf("allow-writes tools = %v, want %v", names, wantAll)
		}

		saveRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "save_style_rule",
			Arguments: map[string]any{"section": "Testing & Tooling", "rule": "Always test stdio transport end-to-end."},
		})
		if err != nil || saveRes.IsError || !strings.Contains(firstMCPText(saveRes), "local git commit") {
			t.Fatalf("save_style_rule over stdio failed: err=%v text=%q", err, firstMCPText(saveRes))
		}

		styleRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_style"})
		if err != nil || styleRes.IsError || !strings.Contains(firstMCPText(styleRes), "Always test stdio transport end-to-end.") {
			t.Fatalf("get_style after save_style_rule missing new rule: err=%v text=%q", err, firstMCPText(styleRes))
		}
	})
}

func TestMCPSubprocess_CLIFlags(t *testing.T) {
	bin := buildRelicBinary(t)

	// Set up an isolated RELIC_HOME with NO active brain, plus a local git brain with two branches.
	relicHome := t.TempDir()
	repoBrain := filepath.Join(t.TempDir(), "branch-brain")
	writeCLIFile(t, filepath.Join(repoBrain, "AGENTS.md"), "# Branch Brain\n")
	writeCLIFile(t, filepath.Join(repoBrain, "STYLE.md"), "# Style\n\n- MAIN_BRANCH_RULE\n")
	writeCLIFile(t, filepath.Join(repoBrain, "skills", "demo", "SKILL.md"), "---\nname: demo\ndescription: Demo skill.\nprofiles:\n  - coding\n---\n\n# Demo\n")
	runTestGit(t, repoBrain, "init", "-b", "main")
	runTestGit(t, repoBrain, "config", "user.email", "test@example.com")
	runTestGit(t, repoBrain, "config", "user.name", "Test User")
	runTestGit(t, repoBrain, "add", ".")
	runTestGit(t, repoBrain, "commit", "-m", "main branch")

	runTestGit(t, repoBrain, "switch", "-c", "feature-x")
	writeCLIFile(t, filepath.Join(repoBrain, "STYLE.md"), "# Style\n\n- FEATURE_X_RULE\n")
	runTestGit(t, repoBrain, "add", "STYLE.md")
	runTestGit(t, repoBrain, "commit", "-m", "feature-x branch")

	runTestGit(t, repoBrain, "switch", "-c", "feature-y")
	writeCLIFile(t, filepath.Join(repoBrain, "STYLE.md"), "# Style\n\n- FEATURE_Y_RULE\n")
	runTestGit(t, repoBrain, "add", "STYLE.md")
	runTestGit(t, repoBrain, "commit", "-m", "feature-y branch")
	runTestGit(t, repoBrain, "switch", "main")

	t.Run("--source overrides active brain", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		session, _ := connectSubprocessMCP(t, ctx, bin, relicHome, "--source", repoBrain)
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_style"})
		if err != nil || res.IsError || !strings.Contains(firstMCPText(res), "MAIN_BRANCH_RULE") {
			t.Fatalf("--source get_style failed: err=%v text=%q", err, firstMCPText(res))
		}
	})

	t.Run("--branch rejected without --allow-writes", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		session, _ := connectSubprocessMCP(t, ctx, bin, relicHome, "--source="+repoBrain, "--branch", "feature-x")
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_style"})
		assertMCPToolError(t, res, err, "--allow-writes")
		if gotBranch := runTestGitOutput(t, repoBrain, "rev-parse", "--abbrev-ref", "HEAD"); gotBranch != "main" {
			t.Fatalf("branch mutated in read-only mode: got %q, want main", gotBranch)
		}
	})

	t.Run("--branch switches branch with --allow-writes", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		session, _ := connectSubprocessMCP(t, ctx, bin, relicHome, "--source", repoBrain, "--branch", "feature-x", "--allow-writes")
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_style"})
		if err != nil || res.IsError || !strings.Contains(firstMCPText(res), "FEATURE_X_RULE") {
			t.Fatalf("--branch feature-x get_style failed: err=%v text=%q", err, firstMCPText(res))
		}
	})

	t.Run("-b short flag switches branch with --allow-writes", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		session, _ := connectSubprocessMCP(t, ctx, bin, relicHome, "--source", repoBrain, "-b", "feature-y", "--allow-writes")
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_style"})
		if err != nil || res.IsError || !strings.Contains(firstMCPText(res), "FEATURE_Y_RULE") {
			t.Fatalf("-b feature-y get_style failed: err=%v text=%q", err, firstMCPText(res))
		}
	})

	t.Run("malformed flags exit with code 2 and zero stdout", func(t *testing.T) {
		cases := []struct {
			name string
			args []string
		}{
			{name: "missing --source value", args: []string{"mcp", "--source"}},
			{name: "empty --source= value", args: []string{"mcp", "--source="}},
			{name: "missing --branch value", args: []string{"mcp", "--branch"}},
			{name: "missing -b value", args: []string{"mcp", "-b"}},
			{name: "empty --branch= value", args: []string{"mcp", "--branch="}},
			{name: "empty -b= value", args: []string{"mcp", "-b="}},
			{name: "unknown flag", args: []string{"mcp", "--not-a-real-flag"}},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()

				cmd := newRelicCmd(ctx, bin, relicHome, tc.args...)
				var stdout, stderr bytes.Buffer
				cmd.Stdout = &stdout
				cmd.Stderr = &stderr
				err := cmd.Run()

				var exitErr *exec.ExitError
				if !errors.As(err, &exitErr) || exitErr.ExitCode() != 2 {
					t.Fatalf("args %v: got err=%v, want exit code 2 (stderr=%q)", tc.args, err, stderr.String())
				}
				if stdout.Len() != 0 {
					t.Fatalf("args %v: expected zero bytes on stdout, got %q", tc.args, stdout.String())
				}
				if stderr.Len() == 0 {
					t.Fatalf("args %v: expected error message on stderr", tc.args)
				}
			})
		}
	})

	t.Run("--help exits with code 0 and writes usage only to stderr", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		cmd := newRelicCmd(ctx, bin, relicHome, "mcp", "--help")
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("mcp --help failed: %v (stderr=%q)", err, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Fatalf("mcp --help wrote non-empty stdout: %q", stdout.String())
		}
		if !strings.Contains(stderr.String(), "Usage: relic mcp") {
			t.Fatalf("mcp --help stderr missing usage: %q", stderr.String())
		}
	})
}

func TestMCPSubprocess_StdoutFraming(t *testing.T) {
	bin := buildRelicBinary(t)
	relicHome, _ := setupActiveStarterBrain(t, false)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cmd := newRelicCmd(ctx, bin, relicHome, "mcp")
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe stdin: %v", err)
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		t.Fatalf("os.Pipe stdout: %v", err)
	}
	var stderr bytes.Buffer
	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		t.Fatalf("cmd.Start: %v", err)
	}
	_ = stdinR.Close()
	_ = stdoutW.Close()
	defer func() {
		_ = stdinW.Close()
		_ = stdoutR.Close()
	}()

	reader := bufio.NewReaderSize(stdoutR, 64*1024)
	var rawLines []string
	readLine := func() string {
		t.Helper()
		type res struct {
			line string
			err  error
		}
		ch := make(chan res, 1)
		go func() {
			line, err := reader.ReadString('\n')
			ch <- res{line: line, err: err}
		}()
		select {
		case r := <-ch:
			if r.err != nil {
				t.Fatalf("read stdout line failed: %v (stderr=%q)", r.err, stderr.String())
			}
			rawLines = append(rawLines, r.line)
			return r.line
		case <-ctx.Done():
			t.Fatalf("timed out waiting for stdout response: %v (stderr=%q)", ctx.Err(), stderr.String())
			return ""
		}
	}

	send := func(msg string) {
		t.Helper()
		if _, err := fmt.Fprintln(stdinW, msg); err != nil {
			t.Fatalf("write stdin %q: %v", msg, err)
		}
	}

	// Send initialize, wait for response, then send notifications/initialized.
	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"framing-test","version":"1.0.0"}}}`)
	readLine()
	send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)

	// Send valid and erroring requests, reading each response line as it arrives.
	requests := []string{
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get_style","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"load_skill","arguments":{"skill_name":""}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"load_skill","arguments":{"skill_name":"does-not-exist"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"nonexistent_tool","arguments":{}}}`,
	}
	for _, req := range requests {
		send(req)
		readLine()
	}

	// Close stdin and drain any remaining stdout bytes until EOF.
	if err := stdinW.Close(); err != nil {
		t.Fatalf("close stdin: %v", err)
	}
	var trailing bytes.Buffer
	if _, err := trailing.ReadFrom(reader); err != nil {
		t.Fatalf("drain stdout: %v", err)
	}
	if trailing.Len() != 0 {
		t.Fatalf("unexpected trailing bytes on stdout after final response: %q", trailing.String())
	}

	if err := cmd.Wait(); err != nil {
		t.Fatalf("relic mcp exited with error: %v\nstderr:\n%s", err, stderr.String())
	}

	seenIDs := make(map[int]bool)
	for i, rawLine := range rawLines {
		lineNum := i + 1
		if !strings.HasSuffix(rawLine, "\n") {
			t.Fatalf("stdout line %d missing trailing newline: %q", lineNum, rawLine)
		}
		trimmed := strings.TrimSuffix(strings.TrimSuffix(rawLine, "\n"), "\r")
		if len(strings.TrimSpace(trimmed)) == 0 {
			t.Fatalf("stdout line %d is blank/whitespace; expected strict newline-delimited JSON-RPC", lineNum)
		}
		var frame struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      *int            `json:"id"`
			Result  json.RawMessage `json:"result"`
			Error   json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal([]byte(trimmed), &frame); err != nil {
			t.Fatalf("stdout line %d is not valid JSON: %v\nline=%q", lineNum, err, trimmed)
		}
		if frame.JSONRPC != "2.0" {
			t.Fatalf("stdout line %d jsonrpc = %q, want \"2.0\"\nline=%q", lineNum, frame.JSONRPC, trimmed)
		}
		if frame.ID != nil {
			seenIDs[*frame.ID] = true
		}
	}

	for _, wantID := range []int{1, 2, 3, 4, 5, 6} {
		if !seenIDs[wantID] {
			t.Errorf("missing JSON-RPC response for id=%d; seen=%v", wantID, seenIDs)
		}
	}
}

func startAndHandshakeRawMCP(t *testing.T, ctx context.Context, bin, relicHome string) (*exec.Cmd, *os.File, *bufio.Scanner, *bytes.Buffer) {
	t.Helper()
	cmd := newRelicCmd(ctx, bin, relicHome, "mcp")
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe stdin: %v", err)
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		t.Fatalf("os.Pipe stdout: %v", err)
	}
	var stderr bytes.Buffer
	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		t.Fatalf("cmd.Start: %v", err)
	}
	// Close child-side descriptors in parent so EOF propagates cleanly.
	_ = stdinR.Close()
	_ = stdoutW.Close()
	t.Cleanup(func() {
		_ = stdinW.Close()
		_ = stdoutR.Close()
	})

	// Complete initialize handshake so we know signal handlers and stdio loop are active.
	initReq := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"shutdown-test","version":"1.0.0"}}}`
	if _, err := fmt.Fprintln(stdinW, initReq); err != nil {
		t.Fatalf("write initialize: %v", err)
	}

	scanner := bufio.NewScanner(stdoutR)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	ready := make(chan string, 1)
	go func() {
		if scanner.Scan() {
			ready <- scanner.Text()
		} else {
			close(ready)
		}
	}()

	select {
	case line, ok := <-ready:
		if !ok || !strings.Contains(line, `"jsonrpc":"2.0"`) {
			t.Fatalf("unexpected initialize response: ok=%v line=%q stderr=%q", ok, line, stderr.String())
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for initialize response: %v (stderr=%q)", ctx.Err(), stderr.String())
	}

	return cmd, stdinW, scanner, &stderr
}

func TestMCPSubprocess_CleanShutdown(t *testing.T) {
	bin := buildRelicBinary(t)
	relicHome, _ := setupActiveStarterBrain(t, false)

	t.Run("stdin EOF exits cleanly with code 0", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		cmd, stdinW, _, stderr := startAndHandshakeRawMCP(t, ctx, bin, relicHome)
		if err := stdinW.Close(); err != nil {
			t.Fatalf("close stdin: %v", err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatalf("expected exit code 0 on stdin EOF, got %v (stderr=%q)", err, stderr.String())
		}
	})

	for _, tc := range []struct {
		name string
		sig  os.Signal
	}{
		{name: "SIGINT exits cleanly with code 0", sig: syscall.SIGINT},
		{name: "SIGTERM exits cleanly with code 0", sig: syscall.SIGTERM},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if runtime.GOOS == "windows" {
				t.Skip("POSIX signal delivery (SIGINT/SIGTERM) is not supported on Windows")
			}

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			cmd, _, _, stderr := startAndHandshakeRawMCP(t, ctx, bin, relicHome)
			if err := cmd.Process.Signal(tc.sig); err != nil {
				t.Fatalf("send %v: %v", tc.sig, err)
			}
			if err := cmd.Wait(); err != nil {
				t.Fatalf("expected exit code 0 on %v, got %v (stderr=%q)", tc.sig, err, stderr.String())
			}
		})
	}
}

func TestReadSafeSkillFile_RejectsSymlink(t *testing.T) {
	brainDir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.md")
	writeCLIFile(t, outside, "TOP_SECRET_CONTENT")

	validSkill := filepath.Join(brainDir, "skills", "good", "SKILL.md")
	writeCLIFile(t, validSkill, "---\nname: good\ndescription: Good skill.\n---\n\n# Good\n")
	got, err := readSafeSkillFile(brainDir, validSkill)
	if err != nil || !strings.Contains(got, "# Good") {
		t.Fatalf("readSafeSkillFile(valid) = (%q, %v), want content containing # Good", got, err)
	}

	symlinkSkill := filepath.Join(brainDir, "skills", "sym", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(symlinkSkill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, symlinkSkill); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}

	if _, err := readSafeSkillFile(brainDir, symlinkSkill); err == nil || !strings.Contains(strings.ToLower(err.Error()), "symlink") {
		t.Fatalf("readSafeSkillFile(symlink) err = %v, want symlink rejection error", err)
	}
}

func TestMCP_ToolEdgeCases(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	// Primary active brain with git enabled, custom skills (profiles + disabled), and project data.
	activeBrain := filepath.Join(t.TempDir(), "edge-brain")
	writeCLIFile(t, filepath.Join(activeBrain, "AGENTS.md"), "# Edge Brain Rules\n\n- Be concise.\n")
	writeCLIFile(t, filepath.Join(activeBrain, "STYLE.md"), "# Personal Coding Style\n\n## General\n\n- Prefer explicit errors.\n")
	writeCLIFile(t, filepath.Join(activeBrain, "skills", "coding-skill", "SKILL.md"), "---\nname: coding-skill\ndescription: Active coding skill.\nprofiles:\n  - coding\n---\n\n# Coding Skill Body\n")
	writeCLIFile(t, filepath.Join(activeBrain, "skills", "disabled-coding", "SKILL.md"), "---\nname: disabled-coding\ndescription: Disabled coding skill.\nprofiles:\n  - coding\ndisable-model-invocation: true\n---\n\n# Disabled Coding Body\n")
	writeCLIFile(t, filepath.Join(activeBrain, "skills", "only-disabled", "SKILL.md"), "---\nname: only-disabled\ndescription: Only skill in manual profile.\nprofiles:\n  - manual\ndisable-model-invocation: true\n---\n\n# Manual Body\n")
	writeCLIFile(t, filepath.Join(activeBrain, "skills", "review-skill", "SKILL.md"), "---\nname: review-skill\ndescription: Review skill.\nprofiles:\n  - review\n---\n\n# Review Body\n")
	initGitRepo(t, activeBrain)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"use", activeBrain}, &stdout, &stderr); code != 0 {
		t.Fatalf("use activeBrain failed: %s", stderr.String())
	}

	// Empty/uninitialized brain directory (missing AGENTS.md and STYLE.md).
	emptyBrain := filepath.Join(t.TempDir(), "empty-brain")
	if err := os.MkdirAll(emptyBrain, 0o755); err != nil {
		t.Fatal(err)
	}

	// Brain with AGENTS.md only, no STYLE.md, and zero skills.
	minimalBrain := filepath.Join(t.TempDir(), "minimal-brain")
	writeCLIFile(t, filepath.Join(minimalBrain, "AGENTS.md"), "# Minimal Brain\n")
	if err := os.MkdirAll(filepath.Join(minimalBrain, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Brain whose STYLE.md exceeds the 40-rule soft budget.
	budgetBrain := filepath.Join(t.TempDir(), "budget-brain")
	writeCLIFile(t, filepath.Join(budgetBrain, "AGENTS.md"), "# Budget Brain\n")
	var styleBuilder strings.Builder
	styleBuilder.WriteString("# Personal Coding Style\n\n## General\n\n")
	for i := 1; i <= 45; i++ {
		fmt.Fprintf(&styleBuilder, "- Follow coding rule number %02d.\n", i)
	}
	writeCLIFile(t, filepath.Join(budgetBrain, "STYLE.md"), styleBuilder.String())
	if err := os.MkdirAll(filepath.Join(budgetBrain, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server := newMCPServer("", "", true)
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Run(ctx, serverTransport) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "edge-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect error: %v", err)
	}
	defer func() {
		_ = session.Close()
		cancel()
		<-serverErr
	}()

	t.Run("get_style empty brain, minimal brain, and budget warning", func(t *testing.T) {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "get_style",
			Arguments: map[string]any{"source": emptyBrain},
		})
		assertMCPToolError(t, res, err, "AGENTS.md")

		minRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "get_style",
			Arguments: map[string]any{"source": minimalBrain},
		})
		if err != nil || minRes.IsError || !strings.Contains(firstMCPText(minRes), "# Minimal Brain") || strings.Contains(firstMCPText(minRes), "Budget warning") {
			t.Fatalf("get_style(minimalBrain) unexpected result: err=%v text=%q", err, firstMCPText(minRes))
		}

		budgetRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "get_style",
			Arguments: map[string]any{"source": budgetBrain},
		})
		if err != nil || budgetRes.IsError || !strings.Contains(firstMCPText(budgetRes), "Budget warning:") {
			t.Fatalf("get_style(budgetBrain) expected Budget warning, got err=%v text=%q", err, firstMCPText(budgetRes))
		}
	})

	t.Run("list_skills empty skills and budget warning", func(t *testing.T) {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "list_skills",
			Arguments: map[string]any{"source": budgetBrain},
		})
		txt := firstMCPText(res)
		if err != nil || res.IsError || !strings.Contains(txt, "No skills found.") || !strings.Contains(txt, "Budget warning:") {
			t.Fatalf("list_skills(budgetBrain) unexpected result: err=%v text=%q", err, txt)
		}
	})

	t.Run("load_skill empty name, missing skill, and symlink rejection", func(t *testing.T) {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "load_skill",
			Arguments: map[string]any{"skill_name": "   "},
		})
		assertMCPToolError(t, res, err, "skill_name must not be empty")

		res, err = session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "load_skill",
			Arguments: map[string]any{"skill_name": "nonexistent-skill"},
		})
		assertMCPToolError(t, res, err, "not found")

		t.Run("symlinked SKILL.md", func(t *testing.T) {
			symBrain := filepath.Join(t.TempDir(), "sym-brain")
			writeCLIFile(t, filepath.Join(symBrain, "AGENTS.md"), "# Sym Brain\n")
			outside := filepath.Join(t.TempDir(), "outside-skill.md")
			writeCLIFile(t, outside, "---\nname: sym-skill\ndescription: Outside secret.\n---\n\nSECRET\n")
			symPath := filepath.Join(symBrain, "skills", "sym-skill", "SKILL.md")
			if err := os.MkdirAll(filepath.Dir(symPath), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, symPath); err != nil {
				t.Skipf("symlink creation unavailable: %v", err)
			}

			res, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name:      "load_skill",
				Arguments: map[string]any{"skill_name": "sym-skill", "source": symBrain},
			})
			assertMCPToolError(t, res, err, "symlink")
		})
	})

	t.Run("load_profile empty, unmatched, disabled-only, and filtered matching", func(t *testing.T) {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "load_profile",
			Arguments: map[string]any{"profile": "  "},
		})
		assertMCPToolError(t, res, err, "profile must not be empty")

		res, err = session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "load_profile",
			Arguments: map[string]any{"profile": "does-not-exist"},
		})
		assertMCPToolError(t, res, err, "no active skills match profile")

		// Profile whose only matching skill has disable-model-invocation: true must fail.
		res, err = session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "load_profile",
			Arguments: map[string]any{"profile": "manual"},
		})
		assertMCPToolError(t, res, err, "no active skills match profile")

		// Profile with both enabled and disabled skills returns only enabled skills for that profile.
		codingRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "load_profile",
			Arguments: map[string]any{"profile": "coding"},
		})
		txt := firstMCPText(codingRes)
		if err != nil || codingRes.IsError {
			t.Fatalf("load_profile(coding) failed: err=%v text=%q", err, txt)
		}
		if !strings.Contains(txt, "Coding Skill Body") {
			t.Fatalf("load_profile(coding) missing enabled skill:\n%s", txt)
		}
		if strings.Contains(txt, "Disabled Coding Body") {
			t.Fatalf("load_profile(coding) must exclude disable-model-invocation skill:\n%s", txt)
		}
		if strings.Contains(txt, "Review Body") {
			t.Fatalf("load_profile(coding) must exclude non-matching profile skill:\n%s", txt)
		}
	})

	t.Run("get_project_memory missing and list_projects empty", func(t *testing.T) {
		emptyProjDir := t.TempDir()
		memRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "get_project_memory",
			Arguments: map[string]any{"project_dir": emptyProjDir},
		})
		if err != nil || memRes.IsError || !strings.Contains(firstMCPText(memRes), "No project memory found") {
			t.Fatalf("get_project_memory(empty) unexpected: err=%v text=%q", err, firstMCPText(memRes))
		}

		listRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_projects"})
		if err != nil || listRes.IsError || !strings.Contains(firstMCPText(listRes), "No projects found in brain") {
			t.Fatalf("list_projects(empty) unexpected: err=%v text=%q", err, firstMCPText(listRes))
		}
	})

	t.Run("save_project_context empty payload and plan_append, and get_project_context single-file mode", func(t *testing.T) {
		projDir := t.TempDir()

		// Missing project returns friendly not-found message.
		missingRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "get_project_context",
			Arguments: map[string]any{"project": "missing-proj"},
		})
		if err != nil || missingRes.IsError || !strings.Contains(firstMCPText(missingRes), "No shared project memory found") {
			t.Fatalf("get_project_context(missing) unexpected: err=%v text=%q", err, firstMCPText(missingRes))
		}

		// Empty payload is rejected.
		emptyRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "save_project_context",
			Arguments: map[string]any{"project": "edge-proj", "project_dir": projDir},
		})
		assertMCPToolError(t, emptyRes, err, "provide at least one status field, decisions, plan, or style_rules to save")

		// Save initial plan and status (leaving decisions and style empty).
		save1, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "save_project_context",
			Arguments: map[string]any{
				"project":     "edge-proj",
				"project_dir": projDir,
				"goal":        "Initial goal",
				"plan":        "## Step 1\n\n- Build core",
			},
		})
		if err != nil || save1.IsError {
			t.Fatalf("initial save_project_context failed: err=%v text=%q", err, firstMCPText(save1))
		}

		// Append to plan using plan_append=true.
		save2, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "save_project_context",
			Arguments: map[string]any{
				"project":     "edge-proj",
				"project_dir": projDir,
				"plan":        "## Step 2\n\n- Add E2E tests",
				"plan_append": true,
			},
		})
		if err != nil || save2.IsError {
			t.Fatalf("plan_append save_project_context failed: err=%v text=%q", err, firstMCPText(save2))
		}

		// Single-file loading: plan has both Step 1 and Step 2, and does NOT include STATUS content.
		planRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "get_project_context",
			Arguments: map[string]any{"project": "edge-proj", "file": "plan"},
		})
		planTxt := firstMCPText(planRes)
		if err != nil || planRes.IsError || !strings.Contains(planTxt, "Build core") || !strings.Contains(planTxt, "Add E2E tests") || strings.Contains(planTxt, "Initial goal") {
			t.Fatalf("get_project_context(file=plan) unexpected: err=%v text=%q", err, planTxt)
		}

		// Single-file loading: status returns only STATUS.md.
		statusRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "get_project_context",
			Arguments: map[string]any{"project": "edge-proj", "file": "status"},
		})
		statusTxt := firstMCPText(statusRes)
		if err != nil || statusRes.IsError || !strings.Contains(statusTxt, "Initial goal") || strings.Contains(statusTxt, "Build core") {
			t.Fatalf("get_project_context(file=status) unexpected: err=%v text=%q", err, statusTxt)
		}

		// Single-file loading: empty file (decisions not yet written) returns empty notice.
		emptyFileRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "get_project_context",
			Arguments: map[string]any{"project": "edge-proj", "file": "decisions"},
		})
		if err != nil || emptyFileRes.IsError || !strings.Contains(firstMCPText(emptyFileRes), "DECISIONS.md is empty") {
			t.Fatalf("get_project_context(file=decisions empty) unexpected: err=%v text=%q", err, firstMCPText(emptyFileRes))
		}

		// Single-file loading: invalid file name returns error.
		badFileRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "get_project_context",
			Arguments: map[string]any{"project": "edge-proj", "file": "invalid-file"},
		})
		assertMCPToolError(t, badFileRes, err, "unknown project file")
	})

	t.Run("save_style_rule empty rule and duplicate rule", func(t *testing.T) {
		emptyRuleRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "save_style_rule",
			Arguments: map[string]any{"rule": "   "},
		})
		assertMCPToolError(t, emptyRuleRes, err, "rule must not be empty")

		dupRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "save_style_rule",
			Arguments: map[string]any{"rule": "Prefer explicit errors."},
		})
		if err != nil || dupRes.IsError || !strings.Contains(firstMCPText(dupRes), "Rule already exists") {
			t.Fatalf("save_style_rule(duplicate) unexpected: err=%v text=%q", err, firstMCPText(dupRes))
		}
	})
}

func TestMCPSubprocess_RejectsReservedRelicMarkers(t *testing.T) {
	bin := buildRelicBinary(t)
	relicHome, brainDir := setupActiveStarterBrain(t, true)

	gitRevCount := func() string {
		t.Helper()
		cmd := exec.Command("git", "-C", brainDir, "rev-list", "--count", "HEAD")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git rev-list failed: %v\n%s", err, string(out))
		}
		return strings.TrimSpace(string(out))
	}

	stylePath := filepath.Join(brainDir, "STYLE.md")
	initialStyle, err := os.ReadFile(stylePath)
	if err != nil {
		t.Fatal(err)
	}
	initialCommits := gitRevCount()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	session, _ := connectSubprocessMCP(t, ctx, bin, relicHome, "--allow-writes")

	markers := []string{"<!-- relic:start -->", "<!-- relic:end -->"}
	for _, marker := range markers {
		// save_style_rule with marker in rule and in section.
		res, callErr := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "save_style_rule",
			Arguments: map[string]any{"rule": marker, "section": "General"},
		})
		assertMCPToolError(t, res, callErr, "reserved Relic markers")

		res, callErr = session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "save_style_rule",
			Arguments: map[string]any{"rule": "Valid rule.", "section": "Bad " + marker},
		})
		assertMCPToolError(t, res, callErr, "reserved Relic markers")

		// replace_style_rule with marker in new_rule and in section.
		res, callErr = session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "replace_style_rule",
			Arguments: map[string]any{"old_match": "Prefer", "new_rule": "Bad " + marker},
		})
		assertMCPToolError(t, res, callErr, "reserved Relic markers")

		res, callErr = session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "replace_style_rule",
			Arguments: map[string]any{"old_match": "Prefer", "new_rule": "Valid replacement.", "section": "Bad " + marker},
		})
		assertMCPToolError(t, res, callErr, "reserved Relic markers")

		// save_project_context with marker in plan.
		res, callErr = session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "save_project_context",
			Arguments: map[string]any{"project": "demo", "plan": marker},
		})
		assertMCPToolError(t, res, callErr, "reserved Relic markers")

		// Multi-field save_project_context: valid goal + invalid plan must NOT partially write STATUS.md.
		res, callErr = session.CallTool(ctx, &mcp.CallToolParams{
			Name: "save_project_context",
			Arguments: map[string]any{
				"project": "demo",
				"goal":    "Valid goal that must not be written",
				"plan":    "Plan with " + marker,
			},
		})
		assertMCPToolError(t, res, callErr, "reserved Relic markers")

		// Multi-field save_project_context: valid goal + invalid style_rules must NOT partially write STATUS.md.
		res, callErr = session.CallTool(ctx, &mcp.CallToolParams{
			Name: "save_project_context",
			Arguments: map[string]any{
				"project":     "demo",
				"goal":        "Valid goal that must not be written",
				"style_rules": []string{"Valid rule.", "Bad " + marker},
			},
		})
		assertMCPToolError(t, res, callErr, "reserved Relic markers")

		// Multi-field save_project_context: valid goal + invalid agent must NOT partially write STATUS.md.
		res, callErr = session.CallTool(ctx, &mcp.CallToolParams{
			Name: "save_project_context",
			Arguments: map[string]any{
				"project": "demo",
				"goal":    "Valid goal that must not be written",
				"agent":   "claude " + marker,
			},
		})
		assertMCPToolError(t, res, callErr, "reserved Relic markers")
	}

	// Verify STYLE.md is untouched, projects/demo was never created, and no git commit occurred.
	afterStyle, err := os.ReadFile(stylePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterStyle) != string(initialStyle) {
		t.Fatalf("STYLE.md modified after rejected marker writes")
	}
	if _, statErr := os.Lstat(filepath.Join(brainDir, "projects", "demo")); !os.IsNotExist(statErr) {
		t.Fatalf("expected projects/demo not to exist after rejected writes, stat err=%v", statErr)
	}
	if gotCommits := gitRevCount(); gotCommits != initialCommits {
		t.Fatalf("git commit count changed from %s to %s after rejected writes", initialCommits, gotCommits)
	}

	// Subsequent read operations and `relic validate` must continue to succeed.
	styleRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_style"})
	if err != nil || styleRes.IsError || !strings.Contains(firstMCPText(styleRes), "Personal Coding Style") {
		t.Fatalf("get_style after rejected writes failed: err=%v text=%q", err, firstMCPText(styleRes))
	}
	projRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_project_context",
		Arguments: map[string]any{"project": "demo"},
	})
	if err != nil || projRes.IsError {
		t.Fatalf("get_project_context after rejected writes failed: err=%v text=%q", err, firstMCPText(projRes))
	}

	valCmd := newRelicCmd(ctx, bin, relicHome, "validate", brainDir)
	if out, valErr := valCmd.CombinedOutput(); valErr != nil {
		t.Fatalf("relic validate failed after rejected marker writes: %v\n%s", valErr, string(out))
	}

	// CLI write commands must also reject reserved markers with non-zero exit code.
	for _, cliArgs := range [][]string{
		{"learn", "<!-- relic:end -->"},
		{"project", "plan", "--project", "demo", "<!-- relic:start -->"},
		{"project", "status", "--project", "demo", "--goal", "<!-- relic:end -->"},
		{"project", "decide", "--project", "demo", "<!-- relic:start -->"},
		{"project", "note", "--project", "demo", "<!-- relic:end -->"},
	} {
		cmd := newRelicCmd(ctx, bin, relicHome, cliArgs...)
		out, cmdErr := cmd.CombinedOutput()
		if cmdErr == nil {
			t.Fatalf("expected CLI `relic %v` to fail on reserved marker, output:\n%s", cliArgs, string(out))
		}
		if !strings.Contains(string(out), "reserved Relic markers") {
			t.Fatalf("CLI `relic %v` output = %q, want substring %q", cliArgs, string(out), "reserved Relic markers")
		}
	}

	if gotCommits := gitRevCount(); gotCommits != initialCommits {
		t.Fatalf("git commit count changed from %s to %s after rejected CLI writes", initialCommits, gotCommits)
	}
}
