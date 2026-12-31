package gitops

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// DefaultNetworkTimeout is the bounded timeout applied to network Git operations
// (CloneOrPull, PullWithSummary, Push) when the caller context has no deadline.
const DefaultNetworkTimeout = 60 * time.Second

func withNetworkTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, DefaultNetworkTimeout)
}

func runGit(dir string, args ...string) (string, error) {
	return runGitContext(context.Background(), dir, args...)
}

func runGitContext(ctx context.Context, dir string, args ...string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}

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

	cmd := exec.CommandContext(ctx, "git", cmdArgs...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	cmd.WaitDelay = 100 * time.Millisecond

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), ctxErr)
		}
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
	return IsGitRepoContext(context.Background(), dir)
}

// IsGitRepoContext reports whether dir is inside a Git working tree.
func IsGitRepoContext(ctx context.Context, dir string) bool {
	out, err := runGitContext(ctx, dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && out == "true"
}

// RepoRoot returns the top-level working tree directory for dir.
func RepoRoot(dir string) (string, error) {
	return RepoRootContext(context.Background(), dir)
}

// RepoRootContext returns the top-level working tree directory for dir.
func RepoRootContext(ctx context.Context, dir string) (string, error) {
	return runGitContext(ctx, dir, "rev-parse", "--show-toplevel")
}

// ExcludeFile returns the path to .git/info/exclude for dir (worktree-safe).
func ExcludeFile(dir string) (string, error) {
	return ExcludeFileContext(context.Background(), dir)
}

// ExcludeFileContext returns the path to .git/info/exclude for dir (worktree-safe).
func ExcludeFileContext(ctx context.Context, dir string) (string, error) {
	out, err := runGitContext(ctx, dir, "rev-parse", "--git-path", "info/exclude")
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
	return OriginURLContext(context.Background(), dir)
}

// OriginURLContext returns the remote origin URL of dir, or an empty string if unset.
func OriginURLContext(ctx context.Context, dir string) string {
	out, err := runGitContext(ctx, dir, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return out
}

// CurrentBranch returns the active branch name of dir, or an empty string if detached/unknown.
func CurrentBranch(dir string) string {
	return CurrentBranchContext(context.Background(), dir)
}

// CurrentBranchContext returns the active branch name of dir, or an empty string if detached/unknown.
func CurrentBranchContext(ctx context.Context, dir string) string {
	out, err := runGitContext(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil || out == "HEAD" {
		return ""
	}
	return out
}

// HeadCommit returns the short SHA of HEAD in dir, or an empty string if unavailable.
func HeadCommit(dir string) string {
	return HeadCommitContext(context.Background(), dir)
}

// HeadCommitContext returns the short SHA of HEAD in dir, or an empty string if unavailable.
func HeadCommitContext(ctx context.Context, dir string) string {
	out, err := runGitContext(ctx, dir, "rev-parse", "--short", "HEAD")
	if err != nil {
		return ""
	}
	return out
}

// CloneOrPull clones repoURL into destDir (with optional branch) when missing.
// When already cloned, it stays pinned at the current commit unless forcePull is true.
func CloneOrPull(repoURL, destDir, branch string, forcePull bool) (cloned, pulled bool, err error) {
	return CloneOrPullContext(context.Background(), repoURL, destDir, branch, forcePull)
}

// CloneOrPullContext clones repoURL into destDir (with optional branch) when missing.
// When already cloned, it stays pinned at the current commit unless forcePull is true.
func CloneOrPullContext(ctx context.Context, repoURL, destDir, branch string, forcePull bool) (cloned, pulled bool, err error) {
	lowerURL := strings.ToLower(strings.TrimSpace(repoURL))
	if strings.HasPrefix(lowerURL, "ext::") || strings.HasPrefix(lowerURL, "fd::") || strings.HasPrefix(lowerURL, "git::") {
		return false, false, fmt.Errorf("unsupported git transport in %q", repoURL)
	}
	gitDir := filepath.Join(destDir, ".git")
	if info, statErr := os.Stat(gitDir); statErr == nil && info.IsDir() {
		if !forcePull {
			return false, false, nil
		}
		res, pullErr := PullWithSummaryContext(ctx, destDir, false)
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

	netCtx, cancel := withNetworkTimeout(ctx)
	defer cancel()

	if _, err := runGitContext(netCtx, "", args...); err != nil {
		return false, false, err
	}
	return true, false, nil
}

// PullWithSummary fetches from origin, records incoming commits and diff stat,
// and fast-forwards HEAD unless dryRun is true.
func PullWithSummary(repoDir string, dryRun bool) (*PullResult, error) {
	return PullWithSummaryContext(context.Background(), repoDir, dryRun)
}

// PullWithSummaryContext fetches from origin, records incoming commits and diff stat,
// and fast-forwards HEAD unless dryRun is true.
func PullWithSummaryContext(ctx context.Context, repoDir string, dryRun bool) (*PullResult, error) {
	netCtx, cancel := withNetworkTimeout(ctx)
	defer cancel()

	before, err := runGitContext(netCtx, repoDir, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	if _, err := runGitContext(netCtx, repoDir, "fetch", "--no-recurse-submodules", "origin"); err != nil {
		return nil, err
	}
	targetRef := "FETCH_HEAD"
	after, err := runGitContext(netCtx, repoDir, "rev-parse", targetRef)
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
	commits, err := runGitContext(netCtx, repoDir, "log", "--oneline", rangeSpec)
	if err != nil {
		return nil, err
	}
	diffStat, err := runGitContext(netCtx, repoDir, "diff", "--stat", rangeSpec)
	if err != nil {
		return nil, err
	}
	res.Commits = commits
	res.DiffStat = diffStat

	if dryRun {
		return res, nil
	}
	if _, err := runGitContext(netCtx, repoDir, "merge", "--ff-only", targetRef); err != nil {
		return nil, err
	}
	res.Updated = true
	return res, nil
}

// SwitchBranch switches a local repository to branch safely.
func SwitchBranch(repoDir, branch string) error {
	return SwitchBranchContext(context.Background(), repoDir, branch)
}

// SwitchBranchContext switches a local repository to branch safely.
func SwitchBranchContext(ctx context.Context, repoDir, branch string) error {
	if strings.TrimSpace(branch) == "" {
		return nil
	}
	if strings.HasPrefix(branch, "-") {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	_, err := runGitContext(ctx, repoDir, "switch", branch)
	return err
}

// CommitFile stages relPath in repoDir and creates a local commit only when staged diffs exist.
func CommitFile(repoDir, relPath, message string) (committed bool, err error) {
	return CommitFileContext(context.Background(), repoDir, relPath, message)
}

// CommitFileContext stages relPath in repoDir and creates a local commit only when staged diffs exist.
func CommitFileContext(ctx context.Context, repoDir, relPath, message string) (committed bool, err error) {
	return CommitFilesContext(ctx, repoDir, []string{relPath}, message)
}

// CommitFiles stages relPaths in repoDir and creates a single local commit only when staged diffs exist.
func CommitFiles(repoDir string, relPaths []string, message string) (committed bool, err error) {
	return CommitFilesContext(context.Background(), repoDir, relPaths, message)
}

// CommitFilesContext stages relPaths in repoDir and creates a single local commit only when staged diffs exist.
func CommitFilesContext(ctx context.Context, repoDir string, relPaths []string, message string) (committed bool, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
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
	if !IsGitRepoContext(ctx, repoDir) {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		return false, nil
	}
	addArgs := append([]string{"add", "--"}, cleanRels...)
	if _, err := runGitContext(ctx, repoDir, addArgs...); err != nil {
		return false, err
	}
	diffArgs := []string{
		"-c", "core.hooksPath=",
		"-c", "protocol.ext.allow=never",
		"-c", "protocol.fd.allow=never",
		"-c", "submodule.recurse=false",
		"-C", repoDir,
		"diff", "--cached", "--quiet", "--",
	}
	diffArgs = append(diffArgs, cleanRels...)
	checkCmd := exec.CommandContext(ctx, "git", diffArgs...)
	checkCmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	checkCmd.WaitDelay = 100 * time.Millisecond
	if err := checkCmd.Run(); err == nil {
		return false, nil
	} else if ctxErr := ctx.Err(); ctxErr != nil {
		return false, fmt.Errorf("git diff --cached: %w", ctxErr)
	}
	if _, err := runGitContext(ctx, repoDir, "commit", "-m", message); err != nil {
		return false, err
	}
	return true, nil
}

// Push pushes local commits in repoDir to its configured remote.
func Push(repoDir string) error {
	return PushContext(context.Background(), repoDir)
}

// PushContext pushes local commits in repoDir to its configured remote.
func PushContext(ctx context.Context, repoDir string) error {
	netCtx, cancel := withNetworkTimeout(ctx)
	defer cancel()
	_, err := runGitContext(netCtx, repoDir, "push")
	return err
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
