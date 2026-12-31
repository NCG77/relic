package gitops

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func runGitRaw(dir string, args ...string) (string, string, error) {
	cmdArgs := []string{
		"-c", "core.hooksPath=",
		"-c", "protocol.ext.allow=never",
		"-c", "protocol.fd.allow=never",
		"-c", "submodule.recurse=false",
	}
	if dir != "" {
		cmdArgs = append(cmdArgs, "-C", dir)
	}
	cmdArgs = append(cmdArgs, args...)

	cmd := exec.Command("git", cmdArgs...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func runGit(dir string, args ...string) (string, error) {
	stdout, stderr, err := runGitRaw(dir, args...)
	if err != nil {
		errOut := strings.TrimSpace(stderr)
		if errOut == "" {
			errOut = strings.TrimSpace(stdout)
		}
		if errOut != "" {
			return "", fmt.Errorf("git %s: %s (%w)", strings.Join(args, " "), errOut, err)
		}
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(stdout), nil
}

// RepoInfo holds batched Git repository metadata from a single rev-parse call.
type RepoInfo struct {
	InWorkTree  bool
	Root        string
	ExcludeFile string
	Branch      string
}

// CommitResult describes the outcome of staging and committing files in a directory.
type CommitResult struct {
	Committed bool
	InRepo    bool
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

// InspectRepo gathers worktree membership, repository root, exclude file path, and active branch
// in a single git rev-parse subprocess.
func InspectRepo(dir string) RepoInfo {
	stdout, _, err := runGitRaw(dir, "rev-parse", "--is-inside-work-tree", "--show-toplevel", "--git-path", "info/exclude", "--abbrev-ref", "HEAD")
	norm := strings.TrimSpace(strings.ReplaceAll(stdout, "\r\n", "\n"))
	if norm == "" {
		return RepoInfo{}
	}
	lines := strings.Split(norm, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "true" {
		return RepoInfo{}
	}
	info := RepoInfo{InWorkTree: true}
	if len(lines) > 1 {
		info.Root = strings.TrimSpace(lines[1])
	}
	if len(lines) > 2 {
		info.ExcludeFile = normalizeExcludePath(dir, strings.TrimSpace(lines[2]))
	}
	if err == nil && len(lines) > 3 {
		branch := strings.TrimSpace(lines[3])
		if branch != "" && branch != "HEAD" {
			info.Branch = branch
		}
	}
	return info
}

func normalizeExcludePath(dir, out string) string {
	if out == "" {
		return ""
	}
	if filepath.IsAbs(out) {
		return filepath.Clean(out)
	}
	return filepath.Clean(filepath.Join(dir, out))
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
	return normalizeExcludePath(dir, out), nil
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
		res, pullErr := pull(destDir, false, false)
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
	return pull(repoDir, dryRun, true)
}

func pull(repoDir string, dryRun, withSummary bool) (*PullResult, error) {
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

	if withSummary {
		rangeSpec := before + ".." + after
		commits, err := runGit(repoDir, "log", "--oneline", rangeSpec)
		if err != nil {
			return nil, err
		}
		diffStat, err := runGit(repoDir, "diff", "--stat", rangeSpec)
		if err != nil {
			return nil, err
		}
		res.Commits = commits
		res.DiffStat = diffStat
	}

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
	res, err := CommitFileResult(repoDir, relPath, message)
	return res.Committed, err
}

// CommitFileResult stages relPath in repoDir and reports both whether a commit was created
// and whether repoDir is inside a Git working tree.
func CommitFileResult(repoDir, relPath, message string) (CommitResult, error) {
	return CommitFilesResult(repoDir, []string{relPath}, message)
}

// CommitFiles stages relPaths in repoDir and creates a single local commit only when staged diffs exist.
func CommitFiles(repoDir string, relPaths []string, message string) (committed bool, err error) {
	res, err := CommitFilesResult(repoDir, relPaths, message)
	return res.Committed, err
}

// CommitFilesResult stages relPaths in repoDir and reports both whether a commit was created
// and whether repoDir is inside a Git working tree.
func CommitFilesResult(repoDir string, relPaths []string, message string) (CommitResult, error) {
	if len(relPaths) == 0 {
		return CommitResult{InRepo: IsGitRepo(repoDir)}, nil
	}
	cleanRels := make([]string, 0, len(relPaths))
	for _, relPath := range relPaths {
		cleanRel := filepath.Clean(relPath)
		if filepath.IsAbs(cleanRel) || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(os.PathSeparator)) {
			return CommitResult{}, fmt.Errorf("invalid relative path %q", relPath)
		}
		cleanRels = append(cleanRels, cleanRel)
	}
	if !IsGitRepo(repoDir) {
		return CommitResult{InRepo: false}, nil
	}
	addArgs := append([]string{"add", "--"}, cleanRels...)
	if _, err := runGit(repoDir, addArgs...); err != nil {
		return CommitResult{InRepo: true}, err
	}
	diffArgs := []string{
		"-c", "core.hooksPath=",
		"-c", "protocol.ext.allow=never",
		"-c", "protocol.fd.allow=never",
		"-C", repoDir,
		"diff", "--cached", "--quiet", "--",
	}
	diffArgs = append(diffArgs, cleanRels...)
	checkCmd := exec.Command("git", diffArgs...)
	checkCmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if err := checkCmd.Run(); err == nil {
		return CommitResult{Committed: false, InRepo: true}, nil
	}
	if _, err := runGit(repoDir, "commit", "-m", message); err != nil {
		return CommitResult{InRepo: true}, err
	}
	return CommitResult{Committed: true, InRepo: true}, nil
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
