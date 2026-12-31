package gitops

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

const maxWatchedConfigFileBytes = 64 * 1024

var (
	gitConfigFingerprintEnvVars = []string{
		"GIT_DIR",
		"GIT_COMMON_DIR",
		"GIT_WORK_TREE",
		"GIT_CONFIG",
		"GIT_CONFIG_PARAMETERS",
		"GIT_CONFIG_COUNT",
		"GIT_CONFIG_GLOBAL",
	}
	gitConfigBypassEnvVars = []string{
		"GIT_DIR",
		"GIT_COMMON_DIR",
		"GIT_CONFIG",
		"GIT_CONFIG_PARAMETERS",
		"GIT_CONFIG_COUNT",
	}
)

type repoConfigCacheKey struct {
	gitDir    string
	commonDir string
}

type configFileSnapshot struct {
	path    string
	exists  bool
	size    int64
	modTime int64
	sha256  [sha256.Size]byte
}

type repoConfigCacheEntry struct {
	envFingerprint string
	watched        []configFileSnapshot
	err            error
}

var (
	repoConfigCacheMu            sync.RWMutex
	repoConfigCache              = make(map[repoConfigCacheKey]repoConfigCacheEntry)
	gitConfigValidationExecCount atomic.Int64
)

func resetRepoConfigCacheForTest() {
	repoConfigCacheMu.Lock()
	repoConfigCache = make(map[repoConfigCacheKey]repoConfigCacheEntry)
	repoConfigCacheMu.Unlock()
	gitConfigValidationExecCount.Store(0)
}

var safeGitConfigArgs = []string{
	"-c", "core.hooksPath=",
	"-c", "core.fsmonitor=false",
	"-c", "diff.external=",
	"-c", "core.askPass=",
	"-c", "core.editor=",
	"-c", "core.pager=cat",
	"-c", "protocol.ext.allow=never",
	"-c", "protocol.fd.allow=never",
	"-c", "submodule.recurse=false",
}

func newGitCmd(dir string, args ...string) *exec.Cmd {
	cmdArgs := make([]string, 0, len(safeGitConfigArgs)+2+len(args))
	cmdArgs = append(cmdArgs, safeGitConfigArgs...)
	if dir != "" {
		cmdArgs = append(cmdArgs, "-C", dir)
	}
	cmdArgs = append(cmdArgs, args...)

	cmd := exec.Command("git", cmdArgs...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	return cmd
}

func isUnsafeRepoLocalConfigKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	switch k {
	case "core.sshcommand", "core.gitproxy", "credential.helper", "gpg.program":
		return true
	}
	if strings.HasPrefix(k, "credential.") && strings.HasSuffix(k, ".helper") {
		return true
	}
	if strings.HasPrefix(k, "filter.") && (strings.HasSuffix(k, ".clean") || strings.HasSuffix(k, ".smudge") || strings.HasSuffix(k, ".process")) {
		return true
	}
	if strings.HasPrefix(k, "diff.") && (strings.HasSuffix(k, ".textconv") || strings.HasSuffix(k, ".command")) {
		return true
	}
	if strings.HasPrefix(k, "remote.") && (strings.HasSuffix(k, ".uploadpack") || strings.HasSuffix(k, ".receivepack")) {
		return true
	}
	if strings.HasPrefix(k, "gpg.") && strings.HasSuffix(k, ".program") {
		return true
	}
	if strings.HasPrefix(k, "merge.") && strings.HasSuffix(k, ".driver") {
		return true
	}
	return false
}

func canonicalPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(abs)
}

func readSmallFile(path string, maxBytes int64) ([]byte, os.FileInfo, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, false
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return nil, nil, false
	}

	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || int64(len(data)) > maxBytes || int64(len(data)) != info.Size() {
		return nil, nil, false
	}
	return data, info, true
}

func resolveRepoGitDirs(dir string) (gitDir, commonDir string, ok bool) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", "", false
	}
	if resolved, err := filepath.EvalSymlinks(absDir); err == nil {
		absDir = filepath.Clean(resolved)
	} else {
		absDir = filepath.Clean(absDir)
	}
	dirInfo, err := os.Stat(absDir)
	if err != nil || !dirInfo.IsDir() {
		return "", "", false
	}

	cur := absDir
	for {
		dotGit := filepath.Join(cur, ".git")
		info, statErr := os.Stat(dotGit)
		if statErr == nil {
			if info.IsDir() {
				gitDir = canonicalPath(dotGit)
				break
			}
			if info.Mode().IsRegular() {
				data, _, readOK := readSmallFile(dotGit, maxWatchedConfigFileBytes)
				if !readOK {
					return "", "", false
				}
				firstLine, _, _ := strings.Cut(string(data), "\n")
				firstLine = strings.TrimSpace(strings.TrimSuffix(firstLine, "\r"))
				rawTarget, hasPrefix := strings.CutPrefix(firstLine, "gitdir:")
				if !hasPrefix {
					return "", "", false
				}
				target := filepath.FromSlash(strings.TrimSpace(rawTarget))
				if target == "" {
					return "", "", false
				}
				if !filepath.IsAbs(target) {
					target = filepath.Join(cur, target)
				}
				targetInfo, targetErr := os.Stat(target)
				if targetErr != nil || !targetInfo.IsDir() {
					return "", "", false
				}
				gitDir = canonicalPath(target)
				break
			}
			return "", "", false
		}
		if !os.IsNotExist(statErr) {
			return "", "", false
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", "", false
		}
		cur = parent
	}

	commonDir = gitDir
	commonDirFile := filepath.Join(gitDir, "commondir")
	cInfo, cErr := os.Stat(commonDirFile)
	if cErr == nil {
		if !cInfo.Mode().IsRegular() {
			return "", "", false
		}
		data, _, readOK := readSmallFile(commonDirFile, maxWatchedConfigFileBytes)
		if !readOK {
			return "", "", false
		}
		rawCommon := strings.TrimSpace(string(data))
		if rawCommon != "" {
			p := filepath.FromSlash(rawCommon)
			if !filepath.IsAbs(p) {
				p = filepath.Join(gitDir, p)
			}
			commonDir = canonicalPath(p)
		}
	} else if !os.IsNotExist(cErr) {
		return "", "", false
	}

	return gitDir, commonDir, true
}

func gitConfigEnvState() (fingerprint string, bypass bool) {
	for _, name := range gitConfigBypassEnvVars {
		if val, ok := os.LookupEnv(name); ok && val != "" {
			return "", true
		}
	}
	var b strings.Builder
	for _, name := range gitConfigFingerprintEnvVars {
		b.WriteString(name)
		if val, ok := os.LookupEnv(name); ok {
			b.WriteString("=1:")
			b.WriteString(val)
		} else {
			b.WriteString("=0")
		}
		b.WriteByte(0)
	}
	return b.String(), false
}

func snapshotConfigFile(path string) (configFileSnapshot, bool) {
	_, err := os.Stat(path)
	if os.IsNotExist(err) {
		return configFileSnapshot{path: path, exists: false}, true
	}
	if err != nil {
		return configFileSnapshot{}, false
	}
	data, fInfo, ok := readSmallFile(path, maxWatchedConfigFileBytes)
	if !ok {
		return configFileSnapshot{}, false
	}
	return configFileSnapshot{
		path:    path,
		exists:  true,
		size:    fInfo.Size(),
		modTime: fInfo.ModTime().UnixNano(),
		sha256:  sha256.Sum256(data),
	}, true
}

func watchedSnapshotsMatch(snapshots []configFileSnapshot) bool {
	if len(snapshots) == 0 {
		return false
	}
	for _, expected := range snapshots {
		cur, ok := snapshotConfigFile(expected.path)
		if !ok || cur.exists != expected.exists {
			return false
		}
		if expected.exists && (cur.size != expected.size || cur.modTime != expected.modTime || cur.sha256 != expected.sha256) {
			return false
		}
	}
	return true
}

func isIncludePathConfigKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "include.path" {
		return true
	}
	return strings.HasPrefix(k, "includeif.") && strings.HasSuffix(k, ".path")
}

func resolveIncludePath(originFile, rawTarget string) (string, bool) {
	target := strings.TrimSpace(rawTarget)
	if target == "" {
		return "", false
	}
	if strings.HasPrefix(target, "~/") {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", false
		}
		target = filepath.Join(home, filepath.FromSlash(strings.TrimPrefix(target, "~/")))
	} else {
		target = filepath.FromSlash(target)
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(originFile), target)
		}
	}
	return canonicalPath(target), true
}

func runGitConfigValidation(dir string) (validationErr error, watchedPaths []string, cacheable bool, cmdOK bool) {
	gitConfigValidationExecCount.Add(1)
	cmd := newGitCmd(dir, "config", "--show-scope", "--show-origin", "--null", "--list")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		// Non-existent dir or unreadable config will be surfaced by the actual git call.
		return nil, nil, false, false
	}

	watchedSet := make(map[string]struct{})
	cacheable = true

	parts := bytes.Split(stdout.Bytes(), []byte{0})
	for i := 0; i+2 < len(parts); i += 3 {
		scope := string(parts[i])
		if scope != "local" && scope != "worktree" {
			continue
		}
		origin := string(parts[i+1])
		var originFile string
		if rawPath, ok := strings.CutPrefix(origin, "file:"); ok && rawPath != "" {
			p := filepath.FromSlash(rawPath)
			if !filepath.IsAbs(p) {
				p = filepath.Join(dir, p)
			}
			originFile = canonicalPath(p)
			watchedSet[originFile] = struct{}{}
		} else {
			cacheable = false
		}

		entry := string(parts[i+2])
		key, val, hasVal := strings.Cut(entry, "\n")

		if originFile != "" && hasVal && isIncludePathConfigKey(key) {
			if incPath, ok := resolveIncludePath(originFile, val); ok {
				watchedSet[incPath] = struct{}{}
			} else {
				cacheable = false
			}
		}

		if validationErr == nil {
			if hasVal && strings.TrimSpace(val) == "" {
				continue
			}
			if isUnsafeRepoLocalConfigKey(key) {
				validationErr = fmt.Errorf("unsafe repo-local git config key %q is not allowed", key)
			}
		}
	}

	if len(watchedSet) > 0 {
		watchedPaths = make([]string, 0, len(watchedSet))
		for p := range watchedSet {
			watchedPaths = append(watchedPaths, p)
		}
	}
	return validationErr, watchedPaths, cacheable, true
}

// validateRepoLocalConfig rejects executable config entries defined in repo-local
// or worktree Git config while preserving user global/system configuration.
func validateRepoLocalConfig(dir string) error {
	if dir == "" {
		return nil
	}
	envFP, bypass := gitConfigEnvState()
	if bypass {
		err, _, _, _ := runGitConfigValidation(dir)
		return err
	}

	gitDir, commonDir, resolved := resolveRepoGitDirs(dir)
	if !resolved {
		err, _, _, _ := runGitConfigValidation(dir)
		return err
	}

	key := repoConfigCacheKey{gitDir: gitDir, commonDir: commonDir}
	repoConfigCacheMu.RLock()
	entry, found := repoConfigCache[key]
	repoConfigCacheMu.RUnlock()

	if found && entry.envFingerprint == envFP && watchedSnapshotsMatch(entry.watched) {
		return entry.err
	}

	valErr, originPaths, cacheable, cmdOK := runGitConfigValidation(dir)
	if !cmdOK || !cacheable {
		repoConfigCacheMu.Lock()
		delete(repoConfigCache, key)
		repoConfigCacheMu.Unlock()
		return valErr
	}

	watchedSet := make(map[string]struct{}, len(originPaths)+2)
	for _, p := range originPaths {
		watchedSet[p] = struct{}{}
	}
	watchedSet[canonicalPath(filepath.Join(commonDir, "config"))] = struct{}{}
	watchedSet[canonicalPath(filepath.Join(gitDir, "config.worktree"))] = struct{}{}

	paths := make([]string, 0, len(watchedSet))
	for p := range watchedSet {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	snapshots := make([]configFileSnapshot, 0, len(paths))
	allSnapshotted := true
	for _, p := range paths {
		snap, ok := snapshotConfigFile(p)
		if !ok {
			allSnapshotted = false
			break
		}
		snapshots = append(snapshots, snap)
	}

	repoConfigCacheMu.Lock()
	if allSnapshotted {
		repoConfigCache[key] = repoConfigCacheEntry{
			envFingerprint: envFP,
			watched:        snapshots,
			err:            valErr,
		}
	} else {
		delete(repoConfigCache, key)
	}
	repoConfigCacheMu.Unlock()

	return valErr
}

func runGit(dir string, args ...string) (string, error) {
	if err := validateRepoLocalConfig(dir); err != nil {
		return "", err
	}
	cmd := newGitCmd(dir, args...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errOut := strings.TrimSpace(stderr.String())
		if errOut == "" {
			errOut = strings.TrimSpace(stdout.String())
		}
		if errOut != "" {
			return "", fmt.Errorf("git %s: %s (%w)", strings.Join(args, " "), errOut, err)
		}
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// PullResult describes the outcome of fetching and optionally fast-forwarding a repository.
type PullResult struct {
	BeforeSHA string
	AfterSHA  string
	Updated   bool
	DryRun    bool
	Commits   string
	DiffStat  string
}

// IsGitRepo reports whether dir is inside a Git working tree.
func IsGitRepo(dir string) bool {
	out, err := runGit(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && out == "true"
}

// RepoRoot returns the top-level working tree directory for dir.
func RepoRoot(dir string) (string, error) {
	return runGit(dir, "rev-parse", "--show-toplevel")
}

// ExcludeFile returns the path to .git/info/exclude for dir (worktree-safe).
func ExcludeFile(dir string) (string, error) {
	out, err := runGit(dir, "rev-parse", "--git-path", "info/exclude")
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(out) {
		return filepath.Clean(out), nil
	}
	return filepath.Clean(filepath.Join(dir, out)), nil
}

// OriginURL returns the remote origin URL of dir, or an empty string if unset.
func OriginURL(dir string) string {
	out, err := runGit(dir, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return out
}

// CurrentBranch returns the active branch name of dir, or an empty string if detached/unknown.
func CurrentBranch(dir string) string {
	out, err := runGit(dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil || out == "HEAD" {
		return ""
	}
	return out
}

// HeadCommit returns the short SHA of HEAD in dir, or an empty string if unavailable.
func HeadCommit(dir string) string {
	out, err := runGit(dir, "rev-parse", "--short", "HEAD")
	if err != nil {
		return ""
	}
	return out
}

// CloneOrPull clones repoURL into destDir (with optional branch) when missing.
// When already cloned, it stays pinned at the current commit unless forcePull is true.
func CloneOrPull(repoURL, destDir, branch string, forcePull bool) (cloned, pulled bool, err error) {
	lowerURL := strings.ToLower(strings.TrimSpace(repoURL))
	if strings.HasPrefix(lowerURL, "ext::") || strings.HasPrefix(lowerURL, "fd::") || strings.HasPrefix(lowerURL, "git::") {
		return false, false, fmt.Errorf("unsupported git transport in %q", repoURL)
	}
	gitDir := filepath.Join(destDir, ".git")
	if info, statErr := os.Stat(gitDir); statErr == nil && info.IsDir() {
		if !forcePull {
			return false, false, nil
		}
		res, pullErr := PullWithSummary(destDir, false)
		if pullErr != nil {
			return false, false, pullErr
		}
		return false, res.Updated, nil
	}

	if err := os.MkdirAll(filepath.Dir(destDir), 0o700); err != nil {
		return false, false, fmt.Errorf("create brain cache dir: %w", err)
	}

	args := []string{"clone", "--depth", "1", "--single-branch", "--no-recurse-submodules"}
	if branch != "" {
		if strings.HasPrefix(branch, "-") {
			return false, false, fmt.Errorf("invalid branch name %q", branch)
		}
		args = append(args, "--branch="+branch)
	}
	args = append(args, "--", repoURL, destDir)

	if _, err := runGit("", args...); err != nil {
		return false, false, err
	}
	return true, false, nil
}

// PullWithSummary fetches from origin, records incoming commits and diff stat,
// and fast-forwards HEAD unless dryRun is true.
func PullWithSummary(repoDir string, dryRun bool) (*PullResult, error) {
	before, err := runGit(repoDir, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	if _, err := runGit(repoDir, "fetch", "--no-recurse-submodules", "origin"); err != nil {
		return nil, err
	}
	targetRef := "FETCH_HEAD"
	after, err := runGit(repoDir, "rev-parse", targetRef)
	if err != nil {
		return nil, err
	}

	res := &PullResult{
		BeforeSHA: shortSHA(before),
		AfterSHA:  shortSHA(after),
		DryRun:    dryRun,
	}
	if before == after {
		return res, nil
	}

	rangeSpec := before + ".." + after
	commits, err := runGit(repoDir, "log", "--oneline", rangeSpec)
	if err != nil {
		return nil, err
	}
	diffStat, err := runGit(repoDir, "diff", "--no-ext-diff", "--stat", rangeSpec)
	if err != nil {
		return nil, err
	}
	res.Commits = commits
	res.DiffStat = diffStat

	if dryRun {
		return res, nil
	}
	if _, err := runGit(repoDir, "merge", "--ff-only", targetRef); err != nil {
		return nil, err
	}
	res.Updated = true
	return res, nil
}

// SwitchBranch switches a local repository to branch safely.
func SwitchBranch(repoDir, branch string) error {
	if strings.TrimSpace(branch) == "" {
		return nil
	}
	if strings.HasPrefix(branch, "-") {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	_, err := runGit(repoDir, "switch", branch)
	return err
}

// CommitFile stages relPath in repoDir and creates a local commit only when staged diffs exist.
func CommitFile(repoDir, relPath, message string) (committed bool, err error) {
	return CommitFiles(repoDir, []string{relPath}, message)
}

// CommitFiles stages relPaths in repoDir and creates a single local commit only when staged diffs exist.
func CommitFiles(repoDir string, relPaths []string, message string) (committed bool, err error) {
	if len(relPaths) == 0 {
		return false, nil
	}
	cleanRels := make([]string, 0, len(relPaths))
	for _, relPath := range relPaths {
		cleanRel := filepath.Clean(relPath)
		if filepath.IsAbs(cleanRel) || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(os.PathSeparator)) {
			return false, fmt.Errorf("invalid relative path %q", relPath)
		}
		cleanRels = append(cleanRels, cleanRel)
	}
	if err := validateRepoLocalConfig(repoDir); err != nil {
		return false, err
	}
	if !IsGitRepo(repoDir) {
		return false, nil
	}
	addArgs := append([]string{"add", "--"}, cleanRels...)
	if _, err := runGit(repoDir, addArgs...); err != nil {
		return false, err
	}
	diffArgs := append([]string{"diff", "--cached", "--quiet", "--no-ext-diff", "--"}, cleanRels...)
	if err := newGitCmd(repoDir, diffArgs...).Run(); err == nil {
		return false, nil
	}
	if _, err := runGit(repoDir, "commit", "-m", message); err != nil {
		return false, err
	}
	return true, nil
}

// Push pushes local commits in repoDir to its configured remote.
func Push(repoDir string) error {
	_, err := runGit(repoDir, "push")
	return err
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
