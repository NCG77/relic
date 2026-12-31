package gitops

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

// ExcludeFile returns the validated path to .git/info/exclude for dir (worktree-safe).
// It resolves symlinked repository roots while rejecting symlinked .git components
// and unverified external gitdir pointers.
func ExcludeFile(dir string) (string, error) {
	repoRoot, err := RepoRoot(dir)
	if err != nil {
		return "", err
	}
	repoRootAbs, err := filepath.Abs(filepath.Clean(repoRoot))
	if err != nil {
		return "", fmt.Errorf("resolve repository root: %w", err)
	}
	realRepoRoot, err := filepath.EvalSymlinks(repoRootAbs)
	if err != nil {
		return "", fmt.Errorf("resolve canonical repository root: %w", err)
	}
	realRepoRoot = filepath.Clean(realRepoRoot)

	dotGit := filepath.Join(realRepoRoot, ".git")
	dotGitInfo, err := os.Lstat(dotGit)
	if err != nil {
		return "", fmt.Errorf("inspect .git entry: %w", err)
	}
	if dotGitInfo.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing to use symlinked .git entry")
	}

	var commonGitDir string
	switch {
	case dotGitInfo.IsDir():
		commonGitDir = dotGit
	case dotGitInfo.Mode().IsRegular():
		commonGitDir, err = resolveWorktreeCommonGitDir(realRepoRoot, dotGit)
		if err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("invalid .git entry")
	}

	return validateCommonGitExcludePath(commonGitDir)
}

// ReadExcludeFile safely reads a validated git info/exclude file without following
// symlinks at the git directory, info directory, or exclude leaf.
func ReadExcludeFile(excludePath string) ([]byte, error) {
	cleanExclude, infoDir, err := validateExcludePathComponents(excludePath)
	if err != nil {
		return nil, err
	}

	infoStat, err := os.Lstat(infoDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, os.ErrNotExist
		}
		return nil, fmt.Errorf("inspect git info directory: %w", err)
	}
	if infoStat.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing to use symlinked .git/info directory")
	}
	if !infoStat.IsDir() {
		return nil, fmt.Errorf("git info path is not a directory")
	}

	exStat, err := os.Lstat(cleanExclude)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, os.ErrNotExist
		}
		return nil, fmt.Errorf("inspect git exclude file: %w", err)
	}
	if exStat.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing to use symlinked .git/info/exclude file")
	}
	if exStat.IsDir() {
		return nil, fmt.Errorf("git exclude path is a directory")
	}

	return os.ReadFile(cleanExclude)
}

// WriteExcludeFile safely writes a validated git info/exclude file using an atomic
// temp-file write inside the validated info directory without following symlinks.
func WriteExcludeFile(excludePath string, data []byte) error {
	cleanExclude, infoDir, err := validateExcludePathComponents(excludePath)
	if err != nil {
		return err
	}

	infoStat, err := os.Lstat(infoDir)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("inspect git info directory: %w", err)
		}
		if mkErr := os.Mkdir(infoDir, 0o755); mkErr != nil && !os.IsExist(mkErr) {
			return fmt.Errorf("create git info directory: %w", mkErr)
		}
		infoStat, err = os.Lstat(infoDir)
		if err != nil {
			return fmt.Errorf("inspect git info directory: %w", err)
		}
	}
	if infoStat.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to use symlinked .git/info directory")
	}
	if !infoStat.IsDir() {
		return fmt.Errorf("git info path is not a directory")
	}

	if err := checkExcludeLeaf(cleanExclude); err != nil {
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
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp git exclude file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp git exclude file: %w", err)
	}

	// Re-verify info directory and exclude leaf immediately before atomic rename.
	reInfoStat, err := os.Lstat(infoDir)
	if err != nil {
		return fmt.Errorf("inspect git info directory: %w", err)
	}
	if reInfoStat.Mode()&os.ModeSymlink != 0 || !reInfoStat.IsDir() {
		return fmt.Errorf("refusing to use symlinked .git/info directory")
	}
	if err := checkExcludeLeaf(cleanExclude); err != nil {
		return err
	}

	if err := os.Rename(tmpPath, cleanExclude); err != nil {
		return fmt.Errorf("replace git exclude file: %w", err)
	}
	cleanup = false
	return nil
}

func resolveWorktreeCommonGitDir(realRepoRoot, dotGit string) (string, error) {
	data, err := os.ReadFile(dotGit)
	if err != nil {
		return "", fmt.Errorf("read .git gitfile: %w", err)
	}
	content := strings.TrimSpace(string(data))
	if !strings.HasPrefix(content, "gitdir:") {
		return "", fmt.Errorf("invalid .git gitfile")
	}
	rawGitDir := strings.TrimSpace(strings.TrimPrefix(content, "gitdir:"))
	if rawGitDir == "" || strings.ContainsAny(rawGitDir, "\r\n\x00") {
		return "", fmt.Errorf("invalid .git gitfile")
	}

	gitDirPath := rawGitDir
	if !filepath.IsAbs(gitDirPath) {
		gitDirPath = filepath.Join(realRepoRoot, gitDirPath)
	}
	gitDirPath = filepath.Clean(gitDirPath)

	gitDirStat, err := os.Lstat(gitDirPath)
	if err != nil {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	if gitDirStat.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing to use symlinked gitdir")
	}
	if !gitDirStat.IsDir() {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}

	realGitDir, err := filepath.EvalSymlinks(gitDirPath)
	if err != nil {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	realGitDir = filepath.Clean(realGitDir)

	// Verify worktree back-reference (<gitdir>/gitdir -> <realRepoRoot>/.git).
	backRefPath := filepath.Join(realGitDir, "gitdir")
	backRefStat, err := os.Lstat(backRefPath)
	if err != nil || backRefStat.Mode()&os.ModeSymlink != 0 || !backRefStat.Mode().IsRegular() {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	backRefBytes, err := os.ReadFile(backRefPath)
	if err != nil {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	backRefTarget := strings.TrimSpace(string(backRefBytes))
	if backRefTarget == "" || strings.ContainsAny(backRefTarget, "\r\n\x00") {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	if !filepath.IsAbs(backRefTarget) {
		backRefTarget = filepath.Join(realGitDir, backRefTarget)
	}
	resolvedBackRef, err := filepath.EvalSymlinks(filepath.Clean(backRefTarget))
	if err != nil || filepath.Clean(resolvedBackRef) != dotGit {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}

	// Resolve and validate the worktree's common git directory (<gitdir>/commondir).
	commonDirFile := filepath.Join(realGitDir, "commondir")
	commonDirStat, err := os.Lstat(commonDirFile)
	if err != nil || commonDirStat.Mode()&os.ModeSymlink != 0 || !commonDirStat.Mode().IsRegular() {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	commonBytes, err := os.ReadFile(commonDirFile)
	if err != nil {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}
	commonTarget := strings.TrimSpace(string(commonBytes))
	if commonTarget == "" || strings.ContainsAny(commonTarget, "\r\n\x00") {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}

	commonDir := commonTarget
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(realGitDir, commonDir)
	}
	commonDir = filepath.Clean(commonDir)

	commonStat, err := os.Lstat(commonDir)
	if err != nil || commonStat.Mode()&os.ModeSymlink != 0 || !commonStat.IsDir() {
		return "", fmt.Errorf("refusing to use symlinked or invalid git common directory")
	}
	resolvedCommonDir, err := filepath.EvalSymlinks(commonDir)
	if err != nil || filepath.Clean(resolvedCommonDir) != commonDir {
		return "", fmt.Errorf("refusing to use symlinked git common directory")
	}
	if !isWithinDir(commonDir, realGitDir) || realGitDir == commonDir {
		return "", fmt.Errorf("refusing to use unverified external gitdir")
	}

	return commonDir, nil
}

func validateCommonGitExcludePath(commonGitDir string) (string, error) {
	infoDir := filepath.Join(commonGitDir, "info")
	excludePath := filepath.Join(infoDir, "exclude")

	infoStat, err := os.Lstat(infoDir)
	if err == nil {
		if infoStat.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing to use symlinked .git/info directory")
		}
		if !infoStat.IsDir() {
			return "", fmt.Errorf("git info path is not a directory")
		}
		resolvedInfoDir, evalErr := filepath.EvalSymlinks(infoDir)
		if evalErr != nil {
			return "", fmt.Errorf("resolve git info directory: %w", evalErr)
		}
		resolvedInfoDir = filepath.Clean(resolvedInfoDir)
		if resolvedInfoDir != infoDir || !isWithinDir(commonGitDir, resolvedInfoDir) {
			return "", fmt.Errorf("refusing to use git info directory outside repository")
		}
		if err := checkExcludeLeaf(excludePath); err != nil {
			return "", err
		}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("inspect git info directory: %w", err)
	}

	return excludePath, nil
}

func validateExcludePathComponents(excludePath string) (cleanExclude, infoDir string, err error) {
	cleanExclude = filepath.Clean(excludePath)
	infoDir = filepath.Dir(cleanExclude)
	gitDir := filepath.Dir(infoDir)

	if filepath.Base(cleanExclude) != "exclude" || filepath.Base(infoDir) != "info" {
		return "", "", fmt.Errorf("invalid git exclude path")
	}

	gitStat, statErr := os.Lstat(gitDir)
	if statErr != nil {
		return "", "", fmt.Errorf("inspect git directory: %w", statErr)
	}
	if gitStat.Mode()&os.ModeSymlink != 0 || !gitStat.IsDir() {
		return "", "", fmt.Errorf("refusing to use symlinked or invalid git directory")
	}
	return cleanExclude, infoDir, nil
}

func checkExcludeLeaf(excludePath string) error {
	exStat, err := os.Lstat(excludePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("inspect git exclude file: %w", err)
	}
	if exStat.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to use symlinked .git/info/exclude file")
	}
	if exStat.IsDir() {
		return fmt.Errorf("git exclude path is a directory")
	}
	return nil
}

func isWithinDir(base, target string) bool {
	rel, err := filepath.Rel(filepath.Clean(base), filepath.Clean(target))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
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
