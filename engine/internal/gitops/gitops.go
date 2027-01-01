package gitops

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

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
	case "core.sshcommand", "core.gitproxy", "credential.helper", "gpg.program", "gpg.ssh.defaultkeycommand":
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

// validateRepoLocalConfig rejects executable config entries defined in repo-local
// or worktree Git config while preserving user global/system configuration.
func validateRepoLocalConfig(dir string) error {
	if dir == "" {
		return nil
	}
	cmd := newGitCmd(dir, "config", "--show-scope", "--null", "--list")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		// Non-existent dir or unreadable config will be surfaced by the actual git call.
		return nil
	}

	parts := bytes.Split(stdout.Bytes(), []byte{0})
	for i := 0; i+1 < len(parts); i += 2 {
		scope := string(parts[i])
		if scope != "local" && scope != "worktree" {
			continue
		}
		entry := string(parts[i+1])
		key, val, hasVal := strings.Cut(entry, "\n")
		if hasVal && strings.TrimSpace(val) == "" {
			continue
		}
		if isUnsafeRepoLocalConfigKey(key) {
			return fmt.Errorf("unsafe repo-local git config key %q is not allowed", key)
		}
	}
	return nil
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

const maxGitFileBytes = 1 << 20

// ExcludeFile returns the validated path to .git/info/exclude for dir (worktree-safe).
// It rejects symlinked .git, .git/info, and .git/info/exclude entries as well as
// unverified external .git gitfile pointers.
func ExcludeFile(dir string) (string, error) {
	_, _, excludePath, err := resolveValidatedExcludePaths(dir)
	if err != nil {
		return "", err
	}
	return excludePath, nil
}

// ReadExcludeFile validates the repository's exclude path and safely reads its contents.
// Returns (nil, false, nil) if the exclude file does not exist yet.
func ReadExcludeFile(dir string) ([]byte, bool, error) {
	_, _, excludePath, err := resolveValidatedExcludePaths(dir)
	if err != nil {
		return nil, false, err
	}
	info, err := os.Lstat(excludePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("stat git exclude file: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, false, fmt.Errorf("refusing to read symlinked git exclude file")
	}
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("refusing to read non-regular git exclude file")
	}
	data, err := os.ReadFile(excludePath)
	if err != nil {
		return nil, false, fmt.Errorf("read git exclude file: %w", err)
	}
	return data, true, nil
}

// WriteExcludeFile validates the repository's Git directory, info directory, and exclude
// file via os.Lstat and atomically writes content via a temp file in the validated info dir.
func WriteExcludeFile(dir string, content []byte) error {
	gitDir, infoDir, excludePath, err := resolveValidatedExcludePaths(dir)
	if err != nil {
		return err
	}

	if err := ensureValidatedInfoDir(gitDir, infoDir); err != nil {
		return err
	}

	if err := validateExcludeLeaf(infoDir, excludePath); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(infoDir, ".exclude-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp git exclude file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp git exclude file: %w", err)
	}
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp git exclude file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp git exclude file: %w", err)
	}

	if err := validateExcludeLeaf(infoDir, excludePath); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, excludePath); err != nil {
		return fmt.Errorf("replace git exclude file: %w", err)
	}
	cleanup = false
	return nil
}

func resolveValidatedExcludePaths(dir string) (gitDir, infoDir, excludePath string, err error) {
	repoRoot, err := RepoRoot(dir)
	if err != nil {
		return "", "", "", err
	}
	realRepoRoot, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve repository root: %w", err)
	}
	realRepoRoot = filepath.Clean(realRepoRoot)

	dotGit := filepath.Join(realRepoRoot, ".git")
	dotGitInfo, err := os.Lstat(dotGit)
	if err != nil {
		return "", "", "", fmt.Errorf("inspect .git entry: %w", err)
	}
	if dotGitInfo.Mode()&os.ModeSymlink != 0 {
		return "", "", "", fmt.Errorf("refusing to use symlinked .git path")
	}

	var commonGitDir string
	switch {
	case dotGitInfo.IsDir():
		realDotGit, evalErr := filepath.EvalSymlinks(dotGit)
		if evalErr != nil {
			return "", "", "", fmt.Errorf("resolve .git directory: %w", evalErr)
		}
		if filepath.Clean(realDotGit) != dotGit {
			return "", "", "", fmt.Errorf("refusing to use .git directory outside repository root")
		}
		commonGitDir = dotGit
	case dotGitInfo.Mode().IsRegular():
		commonGitDir, err = resolveVerifiedWorktreeCommonDir(realRepoRoot, dotGit, dotGitInfo)
		if err != nil {
			return "", "", "", err
		}
	default:
		return "", "", "", fmt.Errorf("unsupported .git entry type")
	}

	infoDir = filepath.Join(commonGitDir, "info")
	excludePath = filepath.Join(infoDir, "exclude")

	if err := validateInfoDirIfPresent(commonGitDir, infoDir); err != nil {
		return "", "", "", err
	}
	if err := validateExcludeLeaf(infoDir, excludePath); err != nil {
		return "", "", "", err
	}
	return commonGitDir, infoDir, excludePath, nil
}

func resolveVerifiedWorktreeCommonDir(realRepoRoot, dotGit string, dotGitInfo os.FileInfo) (string, error) {
	if dotGitInfo.Size() > maxGitFileBytes {
		return "", fmt.Errorf("invalid .git file: exceeds maximum size")
	}
	raw, err := os.ReadFile(dotGit)
	if err != nil {
		return "", fmt.Errorf("read .git file: %w", err)
	}
	firstLine, _, _ := strings.Cut(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	if !strings.HasPrefix(firstLine, "gitdir:") {
		return "", fmt.Errorf("invalid .git file: missing gitdir prefix")
	}
	rawGitDir := strings.TrimSpace(strings.TrimPrefix(firstLine, "gitdir:"))
	if rawGitDir == "" {
		return "", fmt.Errorf("invalid .git file: empty gitdir")
	}

	gitDir := rawGitDir
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(realRepoRoot, gitDir)
	}
	gitDir = filepath.Clean(gitDir)

	gitDirInfo, err := os.Lstat(gitDir)
	if err != nil {
		return "", fmt.Errorf("inspect worktree gitdir: %w", err)
	}
	if gitDirInfo.Mode()&os.ModeSymlink != 0 || !gitDirInfo.IsDir() {
		return "", fmt.Errorf("refusing to use invalid or symlinked gitdir")
	}

	// Verify that <gitdir>/gitdir exists as a regular non-symlink file and points back to <realRepoRoot>/.git.
	backRefPath := filepath.Join(gitDir, "gitdir")
	backRefInfo, err := os.Lstat(backRefPath)
	if err != nil {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	if backRefInfo.Mode()&os.ModeSymlink != 0 || !backRefInfo.Mode().IsRegular() || backRefInfo.Size() > maxGitFileBytes {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	backRefRaw, err := os.ReadFile(backRefPath)
	if err != nil {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	backRef := strings.TrimSpace(strings.ReplaceAll(string(backRefRaw), "\r\n", "\n"))
	if backRef == "" {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	if !filepath.IsAbs(backRef) {
		backRef = filepath.Join(gitDir, backRef)
	}
	resolvedBackRef, err := filepath.EvalSymlinks(filepath.Clean(backRef))
	if err != nil || filepath.Clean(resolvedBackRef) != dotGit {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}

	// Resolve common git dir via <gitdir>/commondir and verify no symlinked components.
	commonRefPath := filepath.Join(gitDir, "commondir")
	commonRefInfo, err := os.Lstat(commonRefPath)
	if err != nil {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	if commonRefInfo.Mode()&os.ModeSymlink != 0 || !commonRefInfo.Mode().IsRegular() || commonRefInfo.Size() > maxGitFileBytes {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	commonRefRaw, err := os.ReadFile(commonRefPath)
	if err != nil {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	rawCommonDir := strings.TrimSpace(strings.ReplaceAll(string(commonRefRaw), "\r\n", "\n"))
	if rawCommonDir == "" {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	commonDir := rawCommonDir
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(gitDir, commonDir)
	}
	commonDir = filepath.Clean(commonDir)

	commonDirInfo, err := os.Lstat(commonDir)
	if err != nil {
		return "", fmt.Errorf("inspect worktree common gitdir: %w", err)
	}
	if commonDirInfo.Mode()&os.ModeSymlink != 0 || !commonDirInfo.IsDir() {
		return "", fmt.Errorf("refusing to use symlinked or invalid common gitdir")
	}

	realCommonDir, err := filepath.EvalSymlinks(commonDir)
	if err != nil {
		return "", fmt.Errorf("resolve worktree common gitdir: %w", err)
	}
	realCommonDir = filepath.Clean(realCommonDir)

	realGitDir, err := filepath.EvalSymlinks(gitDir)
	if err != nil {
		return "", fmt.Errorf("resolve worktree gitdir: %w", err)
	}
	realGitDir = filepath.Clean(realGitDir)

	rel, err := filepath.Rel(realCommonDir, realGitDir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	relParts := strings.Split(filepath.ToSlash(rel), "/")
	if len(relParts) < 2 || relParts[0] != "worktrees" {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}

	// Verify no symlink exists on any path component between commonDir and gitDir.
	cur := commonDir
	for _, part := range relParts {
		cur = filepath.Join(cur, part)
		info, lstatErr := os.Lstat(cur)
		if lstatErr != nil {
			return "", fmt.Errorf("inspect worktree gitdir component: %w", lstatErr)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return "", fmt.Errorf("refusing to use symlinked worktree gitdir path")
		}
	}

	return realCommonDir, nil
}

func validateInfoDirIfPresent(gitDir, infoDir string) error {
	info, err := os.Lstat(infoDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat git info directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to use symlinked git info directory")
	}
	if !info.IsDir() {
		return fmt.Errorf("git info path is not a directory")
	}
	realInfoDir, err := filepath.EvalSymlinks(infoDir)
	if err != nil {
		return fmt.Errorf("resolve git info directory: %w", err)
	}
	if filepath.Clean(realInfoDir) != filepath.Clean(infoDir) || filepath.Dir(filepath.Clean(realInfoDir)) != filepath.Clean(gitDir) {
		return fmt.Errorf("refusing to use git info directory outside repository gitdir")
	}
	return nil
}

func ensureValidatedInfoDir(gitDir, infoDir string) error {
	gitInfo, err := os.Lstat(gitDir)
	if err != nil {
		return fmt.Errorf("stat git directory: %w", err)
	}
	if gitInfo.Mode()&os.ModeSymlink != 0 || !gitInfo.IsDir() {
		return fmt.Errorf("refusing to use symlinked or non-directory gitdir")
	}

	if info, statErr := os.Lstat(infoDir); statErr != nil {
		if !os.IsNotExist(statErr) {
			return fmt.Errorf("stat git info directory: %w", statErr)
		}
		if mkErr := os.Mkdir(infoDir, 0o755); mkErr != nil && !os.IsExist(mkErr) {
			return fmt.Errorf("create git info directory: %w", mkErr)
		}
	} else if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to use symlinked git info directory")
	} else if !info.IsDir() {
		return fmt.Errorf("git info path is not a directory")
	}

	return validateInfoDirIfPresent(gitDir, infoDir)
}

func validateExcludeLeaf(infoDir, excludePath string) error {
	info, err := os.Lstat(excludePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat git exclude file: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to use symlinked git exclude file")
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("refusing to use non-regular git exclude file")
	}
	realExclude, err := filepath.EvalSymlinks(excludePath)
	if err != nil {
		return fmt.Errorf("resolve git exclude file: %w", err)
	}
	if filepath.Clean(realExclude) != filepath.Clean(excludePath) || filepath.Dir(filepath.Clean(realExclude)) != filepath.Clean(infoDir) {
		return fmt.Errorf("refusing to use git exclude file outside git info directory")
	}
	return nil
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

// RepoHealth summarizes offline local Git state for a repository.
type RepoHealth struct {
	DirtyFiles   int
	AheadCommits int
	Upstream     string
	HasUpstream  bool
	DetachedHead bool
}

// DirtyFileCount returns the number of uncommitted entries reported by `git status --porcelain`.
func DirtyFileCount(dir string) (int, error) {
	out, err := runGit(dir, "status", "--porcelain")
	if err != nil {
		return 0, err
	}
	if out == "" {
		return 0, nil
	}
	count := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	return count, nil
}

// AheadOfUpstream returns the number of local commits ahead of the configured upstream branch,
// along with the upstream ref name and whether an upstream branch is configured.
// Detached HEAD, unborn HEAD, and branches without an upstream return (0, "", false, nil).
func AheadOfUpstream(dir string) (ahead int, upstream string, hasUpstream bool, err error) {
	branch, err := runGit(dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		if IsGitRepo(dir) {
			// Unborn HEAD (e.g. freshly initialized repo with no commits yet).
			return 0, "", false, nil
		}
		return 0, "", false, err
	}
	if branch == "HEAD" {
		return 0, "", false, nil
	}
	upstreamRef, err := runGit(dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	if err != nil {
		return 0, "", false, nil
	}
	countStr, err := runGit(dir, "rev-list", "--count", "@{u}..HEAD")
	if err != nil {
		return 0, upstreamRef, true, err
	}
	count, err := strconv.Atoi(strings.TrimSpace(countStr))
	if err != nil {
		return 0, upstreamRef, true, fmt.Errorf("parse ahead commit count %q: %w", countStr, err)
	}
	return count, upstreamRef, true, nil
}

// InspectHealth gathers offline local Git working-tree and upstream commit health for dir.
func InspectHealth(dir string) (*RepoHealth, error) {
	dirty, err := DirtyFileCount(dir)
	if err != nil {
		return nil, err
	}
	health := &RepoHealth{
		DirtyFiles: dirty,
	}
	branch, branchErr := runGit(dir, "rev-parse", "--abbrev-ref", "HEAD")
	if branchErr != nil {
		// Unborn HEAD has no commits or upstream yet.
		return health, nil
	}
	if branch == "HEAD" {
		health.DetachedHead = true
		return health, nil
	}
	ahead, upstream, hasUpstream, err := AheadOfUpstream(dir)
	if err != nil {
		return nil, err
	}
	health.AheadCommits = ahead
	health.Upstream = upstream
	health.HasUpstream = hasUpstream
	return health, nil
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
