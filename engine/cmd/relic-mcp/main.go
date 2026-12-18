// Command relic-mcp serves a Streamable HTTP MCP server on /mcp and a health check on
// GET /healthz, proxying Relic's public /u/<username>/{llms.txt,full,<profile>} endpoints.
// Configure upstream base URL and listen port via RELIC_API_URL and PORT.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultAPIURL = "http://localhost:3000"
	defaultPort   = "8080"
	maxBodyBytes  = 10 << 20 // 10 MiB
)

type listSkillsInput struct {
	Username string `json:"username" jsonschema:"The Relic username whose skills index should be listed"`
}

type loadSkillInput struct {
	Username  string `json:"username" jsonschema:"The Relic username whose brain contains the skill"`
	SkillName string `json:"skill_name" jsonschema:"The exact name of the skill to load"`
}

type loadProfileInput struct {
	Username string `json:"username" jsonschema:"The Relic username whose profile should be loaded"`
	Profile  string `json:"profile" jsonschema:"The profile name to load (e.g. work, personal)"`
}

type relicClient struct {
	baseURL    string
	httpClient *http.Client
}

// newRelicClient constructs an HTTP client targeting baseURL (defaulting to defaultAPIURL).
func newRelicClient(baseURL string) *relicClient {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		trimmed = defaultAPIURL
	}
	return &relicClient{
		baseURL: trimmed,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

func (c *relicClient) fetch(ctx context.Context, pathSegments ...string) (string, error) {
	escaped := make([]string, len(pathSegments))
	for i, seg := range pathSegments {
		escaped[i] = url.PathEscape(seg)
	}
	endpoint := c.baseURL + "/" + strings.Join(escaped, "/")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("build request for %s: %w", endpoint, err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("request %s failed: %w", endpoint, err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return "", fmt.Errorf("read response from %s: %w", endpoint, err)
	}
	if int64(len(bodyBytes)) > maxBodyBytes {
		return "", fmt.Errorf("response from %s exceeded %d bytes", endpoint, maxBodyBytes)
	}

	body := string(bodyBytes)
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(body)
		if len(msg) > 200 {
			msg = msg[:200] + "..."
		}
		if resp.StatusCode == http.StatusNotFound {
			if msg != "" {
				return "", fmt.Errorf("not found (HTTP 404) at %s: %s", endpoint, msg)
			}
			return "", fmt.Errorf("not found (HTTP 404) at %s", endpoint)
		}
		if msg != "" {
			return "", fmt.Errorf("unexpected HTTP status %d from %s: %s", resp.StatusCode, endpoint, msg)
		}
		return "", fmt.Errorf("unexpected HTTP status %d from %s", resp.StatusCode, endpoint)
	}

	return body, nil
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: text},
		},
	}
}

// extractSkillSection extracts the Markdown section for skillName from a compiled
// brain-full.md document, from "## Skill: `<skillName>`" up to the "\n---\n"
// separator preceding the next "## Skill:" heading, or EOF.
func extractSkillSection(fullMarkdown, skillName string) (string, bool) {
	normalized := strings.ReplaceAll(fullMarkdown, "\r\n", "\n")
	heading := fmt.Sprintf("## Skill: `%s`", skillName)

	startIdx := findHeadingLine(normalized, heading)
	if startIdx < 0 {
		return "", false
	}

	restStart := startIdx + len(heading)
	rest := normalized[restStart:]

	// Locate the next "## Skill:" heading on its own line.
	nextHeadingOffset := strings.Index(rest, "\n## Skill:")
	if nextHeadingOffset < 0 {
		return strings.TrimRight(normalized[startIdx:], " \t\n"), true
	}

	section := normalized[startIdx : restStart+nextHeadingOffset]
	trimmed := strings.TrimRight(section, " \t\n")
	if strings.HasSuffix(trimmed, "\n---") {
		trimmed = strings.TrimSuffix(trimmed, "\n---")
		trimmed = strings.TrimRight(trimmed, " \t\n")
	}
	return trimmed, true
}

func findHeadingLine(doc, heading string) int {
	offset := 0
	for {
		idx := strings.Index(doc[offset:], heading)
		if idx < 0 {
			return -1
		}
		absIdx := offset + idx
		atLineStart := absIdx == 0 || doc[absIdx-1] == '\n'
		after := absIdx + len(heading)
		atLineEnd := after == len(doc) || doc[after] == '\n'
		if atLineStart && atLineEnd {
			return absIdx
		}
		offset = absIdx + len(heading)
	}
}

// newMCPServer registers the list_skills, load_skill, and load_profile MCP tools backed by client.
func newMCPServer(client *relicClient) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "relic-mcp",
		Version: "0.1.0",
	}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_skills",
		Description: "List the available skills and profiles in a Relic user's brain index (llms.txt).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listSkillsInput) (*mcp.CallToolResult, any, error) {
		username := strings.TrimSpace(in.Username)
		if username == "" {
			return nil, nil, errors.New("username must not be empty")
		}
		content, err := client.fetch(ctx, "u", username, "llms.txt")
		if err != nil {
			return nil, nil, err
		}
		return textResult(content), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "load_skill",
		Description: "Load the full Markdown instructions for a specific skill from a Relic user's compiled brain.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in loadSkillInput) (*mcp.CallToolResult, any, error) {
		username := strings.TrimSpace(in.Username)
		if username == "" {
			return nil, nil, errors.New("username must not be empty")
		}
		skillName := strings.TrimSpace(in.SkillName)
		if skillName == "" {
			return nil, nil, errors.New("skill_name must not be empty")
		}
		full, err := client.fetch(ctx, "u", username, "full")
		if err != nil {
			return nil, nil, err
		}
		section, ok := extractSkillSection(full, skillName)
		if !ok {
			return nil, nil, fmt.Errorf("skill %q not found in user %q's brain", skillName, username)
		}
		return textResult(section), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "load_profile",
		Description: "Load the compiled Markdown bundle for a specific profile from a Relic user's brain.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in loadProfileInput) (*mcp.CallToolResult, any, error) {
		username := strings.TrimSpace(in.Username)
		if username == "" {
			return nil, nil, errors.New("username must not be empty")
		}
		profile := strings.TrimSpace(in.Profile)
		if profile == "" {
			return nil, nil, errors.New("profile must not be empty")
		}
		content, err := client.fetch(ctx, "u", username, profile)
		if err != nil {
			return nil, nil, err
		}
		return textResult(content), nil, nil
	})

	return server
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	apiURL := os.Getenv("RELIC_API_URL")
	if strings.TrimSpace(apiURL) == "" {
		apiURL = defaultAPIURL
	}
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = defaultPort
	}

	client := newRelicClient(apiURL)
	mcpServer := newMCPServer(client)

	mcpHandler := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
		return mcpServer
	}, nil)

	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpHandler)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting relic-mcp server", "addr", srv.Addr, "relic_api_url", client.baseURL)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("server error", "err", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		logger.Info("shutting down relic-mcp server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", "err", err)
			os.Exit(1)
		}
	}
}
