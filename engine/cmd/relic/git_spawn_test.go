package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func installGitCountWrapper(t *testing.T) (logPath string, reset func()) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell PATH git wrapper regression test runs on Unix")
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("LookPath(git): %v", err)
	}
	wrapperDir := t.TempDir()
	logPath = filepath.Join(wrapperDir, "git.log")
	wrapperPath := filepath.Join(wrapperDir, "git")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + logPath + "'\nexec '" + realGit + "' \"$@\"\n"
	if err := os.WriteFile(wrapperPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", wrapperDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logPath, func() {
		_ = os.Remove(logPath)
	}
}

func readGitSpawns(t *testing.T, logPath string) []string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestGitSpawnRegression_HandoffSave(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	projDir := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "README.md"), []byte("# proj\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	initGitRepo(t, projDir)

	logPath, reset := installGitCountWrapper(t)
	reset()

	var stdout, stderr bytes.Buffer
	code := run([]string{"handoff", "save", "--dir", projDir, "--goal", "Reduce git spawns"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("handoff save failed (code %d): %s", code, stderr.String())
	}

	spawns := readGitSpawns(t, logPath)
	if len(spawns) > 1 {
		t.Fatalf("relic handoff save spawned %d git processes (want <= 1):\n%s", len(spawns), strings.Join(spawns, "\n"))
	}
}

func TestGitSpawnRegression_SyncProjectExclude(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	projDir := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "README.md"), []byte("# proj\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	initGitRepo(t, projDir)
	runTestGit(t, projDir, "remote", "add", "origin", "https://github.com/example/demo-app.git")

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(projDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	logPath, reset := installGitCountWrapper(t)
	reset()

	stdout.Reset()
	stderr.Reset()
	code := run([]string{"sync", "--project", "--exclude"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("sync --project --exclude failed (code %d): %s", code, stderr.String())
	}

	spawns := readGitSpawns(t, logPath)
	if len(spawns) > 2 {
		t.Fatalf("relic sync --project --exclude spawned %d git processes (want <= 2):\n%s", len(spawns), strings.Join(spawns, "\n"))
	}
}

func TestGitSpawnRegression_MCPSaveProjectContext(t *testing.T) {
	t.Setenv("RELIC_HOME", t.TempDir())

	brainDir := filepath.Join(t.TempDir(), "brain")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init failed: %s", stderr.String())
	}
	initGitRepo(t, brainDir)
	if code := run([]string{"use", brainDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("use failed: %s", stderr.String())
	}

	projDir := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "README.md"), []byte("# proj\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	initGitRepo(t, projDir)
	runTestGit(t, projDir, "remote", "add", "origin", "https://github.com/example/demo-app.git")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	server := newMCPServer("", "", true)
	go func() { _ = server.Run(ctx, serverTransport) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect error: %v", err)
	}
	defer session.Close()

	logPath, reset := installGitCountWrapper(t)
	reset()

	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "save_project_context",
		Arguments: map[string]any{
			"project_dir": projDir,
			"goal":        "Ship batched git metadata",
			"next_steps":  []string{"Verify spawn counts"},
			"agent":       "test",
		},
	})
	if err != nil {
		t.Fatalf("save_project_context error: %v", err)
	}
	text := firstMCPText(res)
	if !strings.Contains(text, "created a local git commit") || !strings.Contains(text, "relic push") {
		t.Fatalf("unexpected save_project_context response: %q", text)
	}

	spawns := readGitSpawns(t, logPath)
	if len(spawns) > 6 {
		t.Fatalf("MCP save_project_context spawned %d git processes (want <= 6):\n%s", len(spawns), strings.Join(spawns, "\n"))
	}
}
