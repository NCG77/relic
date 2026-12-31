package gitops

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func runGit(dir string, args ...string) (string, error) {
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
	diffStat, err := runGit(repoDir, "diff", "--stat", rangeSpec)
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
	if !IsGitRepo(repoDir) {
		return false, nil
	}
	addArgs := append([]string{"add", "--"}, cleanRels...)
	if _, err := runGit(repoDir, addArgs...); err != nil {
		return false, err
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
