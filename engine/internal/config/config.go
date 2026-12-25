package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// BrainEntry describes a registered local or cloned GitHub brain repository.
type BrainEntry struct {
	Name      string `json:"name"`
	Source    string `json:"source"`
	LocalPath string `json:"local_path"`
	IsRemote  bool   `json:"is_remote"`
}

// Config stores the active brain pointer and known brain repositories.
type Config struct {
	ActiveBrain string                `json:"active_brain"`
	Brains      map[string]BrainEntry `json:"brains"`
}

// ParsedSource describes a resolved GitHub URL/slug or local filesystem brain path.
type ParsedSource struct {
	Name      string
	Source    string
	CloneURL  string
	LocalPath string
	IsRemote  bool
}

var githubSlugPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

// RelicHome returns the configuration and cache root (~/.relic or RELIC_HOME).
func RelicHome() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("RELIC_HOME")); custom != "" {
		return filepath.Abs(custom)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".relic"), nil
}

// ConfigPath returns the path to config.json inside RelicHome.
func ConfigPath() (string, error) {
	home, err := RelicHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "config.json"), nil
}

// Load reads config.json, returning an initialized empty Config if it does not exist yet.
func Load() (*Config, error) {
	path, err := ConfigPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Config{Brains: make(map[string]BrainEntry)}, nil
		}
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	if cfg.Brains == nil {
		cfg.Brains = make(map[string]BrainEntry)
	}
	return &cfg, nil
}

// Save writes cfg to config.json, creating RelicHome if needed.
func Save(cfg *Config) error {
	if cfg == nil {
		return errors.New("config cannot be nil")
	}
	if cfg.Brains == nil {
		cfg.Brains = make(map[string]BrainEntry)
	}
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write config %q: %w", path, err)
	}
	return nil
}

// ActiveEntry returns the currently active BrainEntry or an error if none is configured.
func ActiveEntry(cfg *Config) (*BrainEntry, error) {
	if cfg == nil || strings.TrimSpace(cfg.ActiveBrain) == "" {
		return nil, errors.New("no active brain configured; run `relic use <github-url-or-local-path>` first")
	}
	entry, ok := cfg.Brains[cfg.ActiveBrain]
	if !ok {
		return nil, fmt.Errorf("active brain %q not found in config; run `relic use <github-url-or-local-path>`", cfg.ActiveBrain)
	}
	return &entry, nil
}

// ParseSource resolves a GitHub URL, `owner/repo` slug, or local directory path.
func ParseSource(raw string) (*ParsedSource, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("source path or GitHub URL must not be empty")
	}

	if strings.HasPrefix(trimmed, "git@github.com:") {
		repoPath := strings.TrimPrefix(trimmed, "git@github.com:")
		return parseGitHubRepoPath(trimmed, repoPath)
	}

	if strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "http://") {
		u, err := url.Parse(trimmed)
		if err != nil {
			return nil, fmt.Errorf("invalid URL %q: %w", trimmed, err)
		}
		if !strings.EqualFold(u.Host, "github.com") {
			return nil, fmt.Errorf("unsupported git host %q (expected github.com)", u.Host)
		}
		return parseGitHubRepoPath(trimmed, strings.TrimPrefix(u.Path, "/"))
	}

	// Treat `owner/repo` as a GitHub slug unless that relative path already exists locally.
	if githubSlugPattern.MatchString(trimmed) {
		if _, err := os.Stat(trimmed); os.IsNotExist(err) {
			return parseGitHubRepoPath(trimmed, trimmed)
		}
	}

	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		return nil, fmt.Errorf("resolve local path %q: %w", trimmed, err)
	}
	return &ParsedSource{
		Name:      filepath.Base(absPath),
		Source:    absPath,
		LocalPath: absPath,
		IsRemote:  false,
	}, nil
}

func parseGitHubRepoPath(original, repoPath string) (*ParsedSource, error) {
	cleaned := strings.Trim(repoPath, "/")
	cleaned = strings.TrimSuffix(cleaned, ".git")
	parts := strings.Split(cleaned, "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return nil, fmt.Errorf("invalid GitHub repository %q (expected owner/repo)", original)
	}
	owner, repo := parts[0], parts[1]
	if strings.Contains(owner, "..") || strings.Contains(repo, "..") {
		return nil, fmt.Errorf("invalid GitHub repository %q", original)
	}

	home, err := RelicHome()
	if err != nil {
		return nil, err
	}
	slug := owner + "/" + repo
	cloneURL := fmt.Sprintf("https://github.com/%s.git", slug)
	localPath := filepath.Join(home, "brains", owner, repo)

	return &ParsedSource{
		Name:      slug,
		Source:    fmt.Sprintf("https://github.com/%s", slug),
		CloneURL:  cloneURL,
		LocalPath: localPath,
		IsRemote:  true,
	}, nil
}
