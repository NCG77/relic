package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// BrainEntry describes a registered local or cloned remote brain repository.
type BrainEntry struct {
	Name         string    `json:"name"`
	Source       string    `json:"source"`
	CloneURL     string    `json:"clone_url,omitempty"`
	LocalPath    string    `json:"local_path"`
	BrainDir     string    `json:"brain_dir,omitempty"`
	Branch       string    `json:"branch,omitempty"`
	Subpath      string    `json:"subpath,omitempty"`
	IsRemote     bool      `json:"is_remote"`
	LastPulledAt time.Time `json:"last_pulled_at,omitempty"`
}

// EffectiveBrainDir returns BrainDir when set, falling back to LocalPath.
func (e BrainEntry) EffectiveBrainDir() string {
	if strings.TrimSpace(e.BrainDir) != "" {
		return e.BrainDir
	}
	return e.LocalPath
}

// Config stores the active brain pointer and known brain repositories.
type Config struct {
	ActiveBrain string                `json:"active_brain"`
	Brains      map[string]BrainEntry `json:"brains"`
}

// SyncRecord tracks Relic-managed files and skills written to a target directory.
type SyncRecord struct {
	InstructionFiles []string          `json:"instruction_files,omitempty"`
	SkillDirs        []string          `json:"skill_dirs,omitempty"`
	FileHashes       map[string]string `json:"file_hashes,omitempty"`
	Excluded         bool              `json:"excluded,omitempty"`
}

// SyncState maps target directory keys to their SyncRecord.
type SyncState struct {
	Targets map[string]SyncRecord `json:"targets"`
}

// ParsedSource describes a resolved remote Git URL, GitHub slug, or local filesystem brain path.
type ParsedSource struct {
	Name      string
	Source    string
	CloneURL  string
	LocalPath string
	Branch    string
	Subpath   string
	IsRemote  bool
}

var (
	githubPartPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	githubSlugPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+(@.+)?$`)
	repoPartPattern   = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)
	hostLabelPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	sshUserPattern    = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	safeCacheChars    = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
)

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

// SyncStatePath returns the path to sync-state.json inside RelicHome.
func SyncStatePath() (string, error) {
	home, err := RelicHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "sync-state.json"), nil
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

// Save writes cfg atomically to config.json with restrictive permissions.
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
	return writeJSONAtomic(path, cfg)
}

// LoadSyncState reads sync-state.json, returning an empty state if absent.
func LoadSyncState() (*SyncState, error) {
	path, err := SyncStatePath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &SyncState{Targets: make(map[string]SyncRecord)}, nil
		}
		return nil, fmt.Errorf("read sync state %q: %w", path, err)
	}
	var st SyncState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("parse sync state %q: %w", path, err)
	}
	if st.Targets == nil {
		st.Targets = make(map[string]SyncRecord)
	}
	return &st, nil
}

// SaveSyncState writes st atomically to sync-state.json with restrictive permissions.
func SaveSyncState(st *SyncState) error {
	if st == nil {
		return errors.New("sync state cannot be nil")
	}
	if st.Targets == nil {
		st.Targets = make(map[string]SyncRecord)
	}
	path, err := SyncStatePath()
	if err != nil {
		return err
	}
	return writeJSONAtomic(path, st)
}

func writeJSONAtomic(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}

	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode json: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".relic-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace %q: %w", path, err)
	}
	cleanup = false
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

// ValidateBranch rejects branch names that could inject git flags or violate ref rules.
func ValidateBranch(branch string) error {
	if branch == "" {
		return nil
	}
	if strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "/") || strings.HasSuffix(branch, "/") {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	if strings.HasSuffix(branch, ".lock") || strings.HasPrefix(branch, ".") || strings.HasSuffix(branch, ".") {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	if strings.Contains(branch, "..") || strings.Contains(branch, "@{") || strings.Contains(branch, "//") {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	for _, r := range branch {
		if r <= 0x20 || r == 0x7f || strings.ContainsRune(`~^:?*[\`, r) {
			return fmt.Errorf("invalid character in branch name %q", branch)
		}
	}
	return nil
}

// ValidateSubpath rejects absolute paths, path traversal, and control characters.
func ValidateSubpath(subpath string) error {
	if subpath == "" {
		return nil
	}
	if strings.ContainsRune(subpath, '\x00') || strings.ContainsAny(subpath, "\r\n\\") {
		return fmt.Errorf("invalid subpath %q", subpath)
	}
	if strings.HasPrefix(subpath, "/") || strings.HasPrefix(subpath, "-") {
		return fmt.Errorf("invalid subpath %q: must be a relative path", subpath)
	}
	if filepath.IsAbs(subpath) {
		return fmt.Errorf("invalid subpath %q: must be relative", subpath)
	}
	for _, seg := range strings.Split(subpath, "/") {
		if seg == ".." {
			return fmt.Errorf("invalid subpath %q: path traversal is not allowed", subpath)
		}
	}
	return nil
}

// ParseSource resolves a remote Git URL (`https://`, `ssh://`, or SCP-style `<user>@<host>:<path>`),
// a GitHub `owner/repo[@<branch>]` slug, or a local directory path.
func ParseSource(raw, branchOverride string) (*ParsedSource, error) {
	if strings.ContainsRune(raw, '\x00') || strings.ContainsAny(raw, "\r\n") {
		return nil, fmt.Errorf("invalid source %q", raw)
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("source path or Git URL must not be empty")
	}

	branchOverride = strings.TrimSpace(branchOverride)
	if err := ValidateBranch(branchOverride); err != nil {
		return nil, err
	}

	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "ext::") || strings.HasPrefix(lower, "fd::") || strings.HasPrefix(lower, "git::") {
		return nil, fmt.Errorf("unsupported git transport %q", raw)
	}
	if strings.HasPrefix(trimmed, "-") {
		return nil, fmt.Errorf("invalid source %q (prefix local paths starting with '-' using './')", raw)
	}

	if strings.Contains(trimmed, "://") {
		if strings.ContainsRune(trimmed, '\\') {
			return nil, fmt.Errorf("invalid URL %q: backslashes are not allowed", trimmed)
		}
		u, err := url.Parse(trimmed)
		if err != nil {
			return nil, fmt.Errorf("invalid URL %q: %w", trimmed, err)
		}
		switch strings.ToLower(u.Scheme) {
		case "http":
			return nil, errors.New("insecure http:// Git URLs are not allowed; use https:// or ssh://")
		case "https":
			return parseHTTPSURL(trimmed, u, branchOverride)
		case "ssh":
			return parseSSHURL(trimmed, u, branchOverride)
		default:
			return nil, fmt.Errorf("unsupported URL scheme in %q (only https://, ssh://, or SCP-style SSH are allowed)", trimmed)
		}
	}

	if user, host, repoPath, ok := splitSCPSSH(trimmed); ok {
		return parseSCPSSH(trimmed, user, host, repoPath, branchOverride)
	}

	// Treat `owner/repo[@branch]` as a GitHub slug unless that relative path already exists locally.
	if githubSlugPattern.MatchString(trimmed) && !strings.HasPrefix(trimmed, "./") && !strings.HasPrefix(trimmed, "../") {
		slugOnly := trimmed
		inlineBranch := ""
		if at := strings.IndexByte(trimmed, '@'); at > 0 {
			slugOnly = trimmed[:at]
			inlineBranch = trimmed[at+1:]
		}
		if _, err := os.Stat(trimmed); os.IsNotExist(err) {
			effectiveBranch := inlineBranch
			if branchOverride != "" {
				effectiveBranch = branchOverride
			}
			return parseGitHubSlug(trimmed, slugOnly, effectiveBranch)
		}
	}

	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		return nil, fmt.Errorf("resolve local path %q: %w", trimmed, err)
	}
	return &ParsedSource{
		Name:      localBrainName(absPath, branchOverride),
		Source:    absPath,
		LocalPath: absPath,
		Branch:    branchOverride,
		IsRemote:  false,
	}, nil
}

func localBrainName(absPath, branch string) string {
	base := filepath.Base(absPath)
	if branch != "" {
		return base + "@" + branch
	}
	return base
}

func splitSCPSSH(raw string) (user, host, repoPath string, ok bool) {
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "./") || strings.HasPrefix(raw, "../") || strings.HasPrefix(raw, "~") {
		return "", "", "", false
	}
	colon := strings.IndexByte(raw, ':')
	if colon <= 0 {
		return "", "", "", false
	}
	prefix := raw[:colon]
	if strings.ContainsAny(prefix, `/\`) {
		return "", "", "", false
	}
	at := strings.IndexByte(prefix, '@')
	if at <= 0 {
		return "", "", "", false
	}
	return prefix[:at], prefix[at+1:], raw[colon+1:], true
}

func validateSSHUser(user string) error {
	if user == "" || strings.HasPrefix(user, "-") || !sshUserPattern.MatchString(user) {
		return fmt.Errorf("invalid SSH username %q", user)
	}
	return nil
}

func validateHost(rawHost string, allowPort bool) (string, error) {
	if rawHost == "" {
		return "", errors.New("host must not be empty")
	}
	for _, r := range rawHost {
		if r <= 0x20 || r == 0x7f || unicode.IsSpace(r) || strings.ContainsRune(`/\@?#%`, r) {
			return "", fmt.Errorf("invalid host %q", rawHost)
		}
	}

	hostname := rawHost
	port := ""
	isIPv6 := false

	if strings.HasPrefix(rawHost, "[") {
		if !allowPort {
			return "", fmt.Errorf("invalid host %q", rawHost)
		}
		end := strings.IndexByte(rawHost, ']')
		if end <= 1 {
			return "", fmt.Errorf("invalid host %q", rawHost)
		}
		hostname = rawHost[1:end]
		rest := rawHost[end+1:]
		if rest != "" {
			if !strings.HasPrefix(rest, ":") {
				return "", fmt.Errorf("invalid host %q", rawHost)
			}
			port = rest[1:]
			if port == "" {
				return "", fmt.Errorf("invalid port in host %q", rawHost)
			}
		}
		isIPv6 = true
	} else if colon := strings.IndexByte(rawHost, ':'); colon >= 0 {
		if !allowPort || strings.ContainsRune(rawHost[colon+1:], ':') {
			return "", fmt.Errorf("invalid host %q", rawHost)
		}
		hostname = rawHost[:colon]
		port = rawHost[colon+1:]
		if hostname == "" || port == "" {
			return "", fmt.Errorf("invalid host %q", rawHost)
		}
	}

	if port != "" {
		for _, r := range port {
			if r < '0' || r > '9' {
				return "", fmt.Errorf("invalid port %q in host %q", port, rawHost)
			}
		}
		p, err := strconv.Atoi(port)
		if err != nil || p < 1 || p > 65535 {
			return "", fmt.Errorf("invalid port %q in host %q", port, rawHost)
		}
	}

	if isIPv6 {
		if ip := net.ParseIP(hostname); ip == nil || !strings.Contains(hostname, ":") {
			return "", fmt.Errorf("invalid IPv6 host %q", rawHost)
		}
		lower := "[" + strings.ToLower(hostname) + "]"
		if port != "" {
			return lower + ":" + port, nil
		}
		return lower, nil
	}

	if hostname == "" || strings.HasPrefix(hostname, "-") || strings.HasPrefix(hostname, ".") || strings.HasSuffix(hostname, ".") || strings.Contains(hostname, "..") {
		return "", fmt.Errorf("invalid host %q", rawHost)
	}
	for _, label := range strings.Split(hostname, ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") || !hostLabelPattern.MatchString(label) {
			return "", fmt.Errorf("invalid host %q", rawHost)
		}
	}

	lower := strings.ToLower(hostname)
	if port != "" {
		return lower + ":" + port, nil
	}
	return lower, nil
}

func validateRepoParts(original string, parts []string, isGitHub bool) ([]string, error) {
	if isGitHub {
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid GitHub repository %q (expected owner/repo)", original)
		}
	} else if len(parts) < 2 {
		return nil, fmt.Errorf("invalid remote repository %q (expected at least namespace/repo)", original)
	}

	cleaned := make([]string, len(parts))
	for i, seg := range parts {
		if i == len(parts)-1 {
			seg = strings.TrimSuffix(seg, ".git")
		}
		if seg == "" || seg == "." || strings.Contains(seg, "..") || strings.HasPrefix(seg, "-") {
			return nil, fmt.Errorf("invalid repository path %q", original)
		}
		if isGitHub {
			if !githubPartPattern.MatchString(seg) {
				return nil, fmt.Errorf("invalid GitHub repository %q", original)
			}
		} else if !repoPartPattern.MatchString(seg) {
			return nil, fmt.Errorf("invalid repository path %q", original)
		}
		cleaned[i] = seg
	}
	return cleaned, nil
}

func parseHTTPSURL(original string, u *url.URL, branchOverride string) (*ParsedSource, error) {
	host, err := validateHost(u.Host, true)
	if err != nil {
		return nil, fmt.Errorf("invalid URL %q: %w", original, err)
	}
	if u.User != nil {
		if user := u.User.Username(); user != "" {
			if err := validateSSHUser(user); err != nil {
				return nil, fmt.Errorf("invalid URL %q: %w", original, err)
			}
		}
	}

	cleanedPath := strings.Trim(u.Path, "/")
	if cleanedPath == "" {
		return nil, fmt.Errorf("invalid repository URL %q: missing repository path", original)
	}
	parts := strings.Split(cleanedPath, "/")
	for _, seg := range parts {
		if seg == "" {
			return nil, fmt.Errorf("invalid repository URL %q: empty path segment", original)
		}
	}

	var rawRepoParts []string
	var branch, subpath string
	isGitHub := host == "github.com"

	if isGitHub {
		if len(parts) < 2 {
			return nil, fmt.Errorf("invalid GitHub repository %q (expected owner/repo)", original)
		}
		rawRepoParts = parts[:2]
		if len(parts) >= 4 && parts[2] == "tree" {
			branch = parts[3]
			if len(parts) > 4 {
				subpath = strings.Join(parts[4:], "/")
			}
		} else if len(parts) > 2 {
			return nil, fmt.Errorf("unsupported GitHub URL path %q (expected /owner/repo or /owner/repo/tree/<branch>[/<subpath>])", original)
		}
	} else {
		sepIdx := -1
		for i, seg := range parts {
			if seg == "-" {
				sepIdx = i
				break
			}
		}
		if sepIdx >= 0 {
			rawRepoParts = parts[:sepIdx]
			rest := parts[sepIdx+1:]
			if len(rest) < 2 || rest[0] != "tree" {
				return nil, fmt.Errorf("unsupported repository URL path %q (expected /-/tree/<branch>[/<subpath>])", original)
			}
			branch = rest[1]
			if len(rest) > 2 {
				subpath = strings.Join(rest[2:], "/")
			}
		} else {
			rawRepoParts = parts
		}
	}

	repoParts, err := validateRepoParts(original, rawRepoParts, isGitHub)
	if err != nil {
		return nil, err
	}

	if branchOverride != "" {
		branch = branchOverride
	}

	userPrefix := ""
	if u.User != nil {
		userPrefix = u.User.String() + "@"
	}

	var sourceURL, cloneURL string
	if isGitHub {
		slug := strings.Join(repoParts, "/")
		sourceURL = fmt.Sprintf("https://github.com/%s", slug)
		if branch != "" {
			sourceURL = fmt.Sprintf("https://github.com/%s/tree/%s", slug, branch)
			if subpath != "" {
				sourceURL = fmt.Sprintf("https://github.com/%s/tree/%s/%s", slug, branch, subpath)
			}
		}
		cloneURL = fmt.Sprintf("https://github.com/%s.git", slug)
	} else {
		rawRepoPath := strings.Join(rawRepoParts, "/")
		cloneURL = fmt.Sprintf("https://%s%s/%s", userPrefix, host, rawRepoPath)
		sourceURL = cloneURL
		if branch != "" && subpath != "" {
			sourceURL = fmt.Sprintf("https://%s%s/%s/-/tree/%s/%s", userPrefix, host, strings.Join(repoParts, "/"), branch, subpath)
		}
	}

	return buildRemoteSource(host, sourceURL, cloneURL, repoParts, branch, subpath)
}

func parseSSHURL(original string, u *url.URL, branchOverride string) (*ParsedSource, error) {
	host, err := validateHost(u.Host, true)
	if err != nil {
		return nil, fmt.Errorf("invalid SSH URL %q: %w", original, err)
	}
	userPrefix := ""
	if u.User != nil {
		if user := u.User.Username(); user != "" {
			if err := validateSSHUser(user); err != nil {
				return nil, fmt.Errorf("invalid SSH URL %q: %w", original, err)
			}
			userPrefix = u.User.String() + "@"
		}
	}

	cleanedPath := strings.Trim(u.Path, "/")
	if cleanedPath == "" {
		return nil, fmt.Errorf("invalid SSH repository %q: missing repository path", original)
	}
	parts := strings.Split(cleanedPath, "/")
	isGitHub := host == "github.com"
	repoParts, err := validateRepoParts(original, parts, isGitHub)
	if err != nil {
		return nil, err
	}

	cloneURL := fmt.Sprintf("ssh://%s%s/%s", userPrefix, host, strings.Join(parts, "/"))
	return buildRemoteSource(host, cloneURL, cloneURL, repoParts, branchOverride, "")
}

func parseSCPSSH(original, user, rawHost, rawRepoPath, branchOverride string) (*ParsedSource, error) {
	if err := validateSSHUser(user); err != nil {
		return nil, fmt.Errorf("invalid SSH source %q: %w", original, err)
	}
	host, err := validateHost(rawHost, false)
	if err != nil {
		return nil, fmt.Errorf("invalid SSH source %q: %w", original, err)
	}
	if strings.ContainsRune(rawRepoPath, '\\') {
		return nil, fmt.Errorf("invalid SSH repository %q: backslashes are not allowed", original)
	}
	cleanedPath := strings.Trim(rawRepoPath, "/")
	if cleanedPath == "" {
		return nil, fmt.Errorf("invalid SSH repository %q: missing repository path", original)
	}
	parts := strings.Split(cleanedPath, "/")
	isGitHub := host == "github.com"
	repoParts, err := validateRepoParts(original, parts, isGitHub)
	if err != nil {
		return nil, err
	}

	return buildRemoteSource(host, original, original, repoParts, branchOverride, "")
}

func parseGitHubSlug(original, slugOnly, branch string) (*ParsedSource, error) {
	cleaned := strings.Trim(slugOnly, "/")
	parts := strings.Split(cleaned, "/")
	repoParts, err := validateRepoParts(original, parts, true)
	if err != nil {
		return nil, err
	}
	slug := strings.Join(repoParts, "/")
	sourceURL := fmt.Sprintf("https://github.com/%s", slug)
	if branch != "" {
		sourceURL = fmt.Sprintf("https://github.com/%s/tree/%s", slug, branch)
	}
	cloneURL := fmt.Sprintf("https://github.com/%s.git", slug)
	return buildRemoteSource("github.com", sourceURL, cloneURL, repoParts, branch, "")
}

func buildRemoteSource(host, sourceURL, cloneURL string, repoParts []string, branch, subpath string) (*ParsedSource, error) {
	if err := ValidateBranch(branch); err != nil {
		return nil, err
	}
	if err := ValidateSubpath(subpath); err != nil {
		return nil, err
	}

	home, err := RelicHome()
	if err != nil {
		return nil, err
	}

	isGitHub := host == "github.com"
	repoSlug := strings.Join(repoParts, "/")
	repoDirName := repoParts[len(repoParts)-1]
	if branch != "" {
		repoDirName = repoDirName + "@" + sanitizeBranchKey(branch)
	}

	var name string
	var localPath string
	if isGitHub {
		name = repoSlug
		localPath = filepath.Join(home, "brains", repoParts[0], repoDirName)
	} else {
		name = host + "/" + repoSlug
		pathElems := make([]string, 0, 2+len(repoParts))
		pathElems = append(pathElems, home, "brains", sanitizeHostKey(host))
		pathElems = append(pathElems, repoParts[:len(repoParts)-1]...)
		pathElems = append(pathElems, repoDirName)
		localPath = filepath.Join(pathElems...)
	}

	if branch != "" {
		name = name + "@" + branch
	}
	if subpath != "" {
		name = name + "/" + subpath
	}

	return &ParsedSource{
		Name:      name,
		Source:    sourceURL,
		CloneURL:  cloneURL,
		LocalPath: localPath,
		Branch:    branch,
		Subpath:   subpath,
		IsRemote:  true,
	}, nil
}

func sanitizeHostKey(host string) string {
	lower := strings.ToLower(host)
	sanitized := safeCacheChars.ReplaceAllString(lower, "-")
	sanitized = strings.Trim(sanitized, "-.")
	if sanitized == "" {
		sanitized = "host"
	}
	if sanitized == lower {
		return sanitized
	}
	sum := sha256.Sum256([]byte(lower))
	return sanitized + "-" + hex.EncodeToString(sum[:4])
}

func sanitizeBranchKey(branch string) string {
	sanitized := safeCacheChars.ReplaceAllString(branch, "-")
	sanitized = strings.Trim(sanitized, "-.")
	if sanitized == "" {
		sanitized = "branch"
	}
	if sanitized == branch {
		return sanitized
	}
	sum := sha256.Sum256([]byte(branch))
	return sanitized + "-" + hex.EncodeToString(sum[:4])
}

// ResolveBrainSubdir resolves the brain root inside repoRoot using explicitSubpath
// or auto-detecting root AGENTS.md / starter-brain/AGENTS.md while preventing symlink escapes.
func ResolveBrainSubdir(repoRoot, explicitSubpath string) (string, error) {
	realRoot, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return "", fmt.Errorf("resolve repository root %q: %w", repoRoot, err)
	}
	realRoot = filepath.Clean(realRoot)

	if strings.TrimSpace(explicitSubpath) != "" {
		if err := ValidateSubpath(explicitSubpath); err != nil {
			return "", err
		}
		candidate := filepath.Join(realRoot, filepath.FromSlash(explicitSubpath))
		realCandidate, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			return "", fmt.Errorf("brain subpath %q not found in %s: %w", explicitSubpath, repoRoot, err)
		}
		if !IsWithinDir(realRoot, realCandidate) {
			return "", fmt.Errorf("brain subpath %q escapes repository root", explicitSubpath)
		}
		return realCandidate, nil
	}

	if fileExistsNoSymlink(filepath.Join(realRoot, "AGENTS.md")) {
		return realRoot, nil
	}
	starterCandidate := filepath.Join(realRoot, "starter-brain")
	if fileExistsNoSymlink(filepath.Join(starterCandidate, "AGENTS.md")) {
		realStarter, err := filepath.EvalSymlinks(starterCandidate)
		if err == nil && IsWithinDir(realRoot, realStarter) {
			return realStarter, nil
		}
	}
	return realRoot, nil
}

// IsWithinDir reports whether target is equal to or strictly inside base.
func IsWithinDir(base, target string) bool {
	rel, err := filepath.Rel(filepath.Clean(base), filepath.Clean(target))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

func fileExistsNoSymlink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && !info.IsDir() && info.Mode()&os.ModeSymlink == 0
}
