package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// BrainEntry describes a registered local or cloned GitHub brain repository.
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

// ParsedSource describes a resolved GitHub URL/slug or local filesystem brain path.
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

// ParseSource resolves a GitHub URL (with optional /tree/<branch>[/<subpath>]),
// `owner/repo[@<branch>]` slug, or local directory path.
func ParseSource(raw, branchOverride string) (*ParsedSource, error) {
	if strings.ContainsRune(raw, '\x00') || strings.ContainsAny(raw, "\r\n") {
		return nil, fmt.Errorf("invalid source %q", raw)
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("source path or GitHub URL must not be empty")
	}

	branchOverride = strings.TrimSpace(branchOverride)
	if err := ValidateBranch(branchOverride); err != nil {
		return nil, err
	}

	if strings.HasPrefix(trimmed, "git@github.com:") {
		repoPath := strings.TrimPrefix(trimmed, "git@github.com:")
		return parseGitHubRepoPath(trimmed, repoPath, branchOverride, "")
	}

	if strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "http://") {
		u, err := url.Parse(trimmed)
		if err != nil {
			return nil, fmt.Errorf("invalid URL %q: %w", trimmed, err)
		}
		if !strings.EqualFold(u.Host, "github.com") {
			return nil, fmt.Errorf("unsupported git host %q (expected github.com)", u.Host)
		}
		if u.Scheme == "http" {
			return nil, errors.New("insecure http:// GitHub URLs are not allowed; use https://")
		}
		return parseGitHubURLPath(trimmed, strings.TrimPrefix(u.Path, "/"), branchOverride)
	}

	if strings.Contains(trimmed, "://") {
		return nil, fmt.Errorf("unsupported URL scheme in %q (only https://github.com or git@github.com: are allowed)", trimmed)
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "ext::") || strings.HasPrefix(lower, "fd::") || strings.HasPrefix(lower, "git::") {
		return nil, fmt.Errorf("unsupported git transport %q", raw)
	}
	if strings.HasPrefix(trimmed, "-") {
		return nil, fmt.Errorf("invalid source %q (prefix local paths starting with '-' using './')", raw)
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
			return parseGitHubRepoPath(trimmed, slugOnly, effectiveBranch, "")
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
	return formatLocalBrainName(filepath.Base(absPath), branch)
}

func formatLocalBrainName(base, branch string) string {
	if branch != "" {
		return base + "@" + branch
	}
	return base
}

// IsExplicitPathOrRemoteURL reports whether raw is an explicit local filesystem path
// (such as ., .., ./..., ../..., /..., or OS path-separator/absolute paths) or a remote URL/transport.
func IsExplicitPathOrRemoteURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	if trimmed == "." || trimmed == ".." || filepath.IsAbs(trimmed) {
		return true
	}
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "./") || strings.HasPrefix(trimmed, "../") ||
		strings.HasPrefix(trimmed, `\`) || strings.HasPrefix(trimmed, `.\`) || strings.HasPrefix(trimmed, `..\`) {
		return true
	}
	if os.PathSeparator != '/' && strings.ContainsRune(trimmed, os.PathSeparator) {
		return true
	}
	if strings.HasPrefix(trimmed, "git@github.com:") || strings.Contains(trimmed, "://") {
		return true
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "ext::") || strings.HasPrefix(lower, "fd::") || strings.HasPrefix(lower, "git::") {
		return true
	}
	return false
}

// ResolveLocalBrainName returns a collision-safe registered name for a local brain path.
// It reuses an existing key when a registered local entry has the same canonical LocalPath and Branch.
// When another local path already owns filepath.Base(absPath), it derives a deterministic hyphenated
// name from the parent folder (e.g. personal-brain, then personal-brain-2 if needed).
func ResolveLocalBrainName(cfg *Config, absPath, branch string) string {
	if existing, ok := findMatchingLocalBrain(cfg, absPath, branch); ok {
		return existing
	}

	cleaned := filepath.Clean(absPath)
	base := filepath.Base(cleaned)
	candidate := formatLocalBrainName(base, branch)
	if !brainNameTaken(cfg, candidate) {
		return candidate
	}

	stem := base
	parentDir := filepath.Dir(cleaned)
	parent := filepath.Base(parentDir)
	if parentDir != cleaned && parent != "" && parent != "." && parent != "/" &&
		parent != string(os.PathSeparator) && !strings.HasSuffix(parent, ":") {
		stem = parent + "-" + base
		candidate = formatLocalBrainName(stem, branch)
		if !brainNameTaken(cfg, candidate) {
			return candidate
		}
	}

	for i := 2; ; i++ {
		candidate = formatLocalBrainName(fmt.Sprintf("%s-%d", stem, i), branch)
		if !brainNameTaken(cfg, candidate) {
			return candidate
		}
	}
}

// ResolveLocalBrainNameWithBase resolves a collision-safe name for a branch override on an
// already-registered local brain, preserving its base name (e.g. personal-brain@work).
func ResolveLocalBrainNameWithBase(cfg *Config, absPath, branch, existingName string) string {
	if existing, ok := findMatchingLocalBrain(cfg, absPath, branch); ok {
		return existing
	}

	base := strings.TrimSpace(existingName)
	if at := strings.IndexByte(base, '@'); at > 0 {
		base = base[:at]
	}
	if base == "" {
		return ResolveLocalBrainName(cfg, absPath, branch)
	}

	candidate := formatLocalBrainName(base, branch)
	if !brainNameTaken(cfg, candidate) {
		return candidate
	}
	for i := 2; ; i++ {
		candidate = formatLocalBrainName(fmt.Sprintf("%s-%d", base, i), branch)
		if !brainNameTaken(cfg, candidate) {
			return candidate
		}
	}
}

func findMatchingLocalBrain(cfg *Config, absPath, branch string) (string, bool) {
	if cfg == nil || len(cfg.Brains) == 0 {
		return "", false
	}
	target := canonicalPath(absPath)
	names := make([]string, 0, len(cfg.Brains))
	for name := range cfg.Brains {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entry := cfg.Brains[name]
		if !entry.IsRemote && entry.Branch == branch && canonicalPath(entry.LocalPath) == target {
			return name, true
		}
	}
	return "", false
}

func brainNameTaken(cfg *Config, name string) bool {
	if cfg == nil {
		return false
	}
	_, exists := cfg.Brains[name]
	return exists
}

func canonicalPath(p string) string {
	cleaned := filepath.Clean(p)
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	if real, err := filepath.EvalSymlinks(cleaned); err == nil {
		cleaned = filepath.Clean(real)
	}
	return cleaned
}

func parseGitHubURLPath(original, urlPath, branchOverride string) (*ParsedSource, error) {
	cleaned := strings.Trim(urlPath, "/")
	parts := strings.Split(cleaned, "/")
	if len(parts) < 2 {
		return nil, fmt.Errorf("invalid GitHub repository %q (expected owner/repo)", original)
	}

	owner := parts[0]
	repo := strings.TrimSuffix(parts[1], ".git")
	var branch, subpath string

	if len(parts) >= 4 && parts[2] == "tree" {
		branch = parts[3]
		if len(parts) > 4 {
			subpath = strings.Join(parts[4:], "/")
		}
	} else if len(parts) > 2 {
		return nil, fmt.Errorf("unsupported GitHub URL path %q (expected /owner/repo or /owner/repo/tree/<branch>[/<subpath>])", original)
	}

	if branchOverride != "" {
		branch = branchOverride
	}

	return parseGitHubRepoPath(original, owner+"/"+repo, branch, subpath)
}

func parseGitHubRepoPath(original, repoPath, branch, subpath string) (*ParsedSource, error) {
	cleaned := strings.Trim(repoPath, "/")
	cleaned = strings.TrimSuffix(cleaned, ".git")
	parts := strings.Split(cleaned, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, fmt.Errorf("invalid GitHub repository %q (expected owner/repo)", original)
	}
	owner, repo := parts[0], parts[1]
	if !githubPartPattern.MatchString(owner) || !githubPartPattern.MatchString(repo) ||
		strings.Contains(owner, "..") || strings.Contains(repo, "..") ||
		strings.HasPrefix(owner, "-") || strings.HasPrefix(repo, "-") {
		return nil, fmt.Errorf("invalid GitHub repository %q", original)
	}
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

	slug := owner + "/" + repo
	name := slug
	source := fmt.Sprintf("https://github.com/%s", slug)
	repoDirName := repo
	if branch != "" {
		name = slug + "@" + branch
		source = fmt.Sprintf("https://github.com/%s/tree/%s", slug, branch)
		repoDirName = repo + "@" + sanitizeBranchKey(branch)
	}
	if subpath != "" {
		name = name + "/" + subpath
		if branch != "" {
			source = fmt.Sprintf("https://github.com/%s/tree/%s/%s", slug, branch, subpath)
		}
	}

	cloneURL := fmt.Sprintf("https://github.com/%s.git", slug)
	localPath := filepath.Join(home, "brains", owner, repoDirName)

	return &ParsedSource{
		Name:      name,
		Source:    source,
		CloneURL:  cloneURL,
		LocalPath: localPath,
		Branch:    branch,
		Subpath:   subpath,
		IsRemote:  true,
	}, nil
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
