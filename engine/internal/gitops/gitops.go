package gitops

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func runGit(dir string, args ...string) (string, error) {
	cmdArgs := []string{
		"-c", "core.hooksPath=",
		"-c", "protocol.ext.allow=never",
		"-c", "protocol.fd.allow=never",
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

// CloneOrPull clones repoURL into destDir (with optional branch), or fast-forward pulls
// when already cloned and either force is true or ttl has elapsed since lastPulled.
func CloneOrPull(repoURL, destDir, branch string, force bool, ttl time.Duration, lastPulled time.Time) (cloned, pulled bool, err error) {
	lowerURL := strings.ToLower(strings.TrimSpace(repoURL))
	if strings.HasPrefix(lowerURL, "ext::") || strings.HasPrefix(lowerURL, "fd::") || strings.HasPrefix(lowerURL, "git::") {
		return false, false, fmt.Errorf("unsupported git transport in %q", repoURL)
	}
	gitDir := filepath.Join(destDir, ".git")
	if info, statErr := os.Stat(gitDir); statErr == nil && info.IsDir() {
		if !force && ttl > 0 && !lastPulled.IsZero() && time.Since(lastPulled) < ttl {
			return false, false, nil
		}
		if err := Pull(destDir); err != nil {
			return false, false, err
		}
		return false, true, nil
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

// Pull fast-forward pulls the repository at repoDir without recursing into submodules.
func Pull(repoDir string) error {
	_, err := runGit(repoDir, "pull", "--ff-only", "--no-recurse-submodules")
	return err
}

// CommitFile stages relPath in repoDir and creates a local commit only when staged diffs exist.
func CommitFile(repoDir, relPath, message string) (committed bool, err error) {
	cleanRel := filepath.Clean(relPath)
	if filepath.IsAbs(cleanRel) || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(os.PathSeparator)) {
		return false, fmt.Errorf("invalid relative path %q", relPath)
	}
	if !IsGitRepo(repoDir) {
		return false, nil
	}
	if _, err := runGit(repoDir, "add", "--", cleanRel); err != nil {
		return false, err
	}
	checkCmd := exec.Command("git", "-c", "core.hooksPath=", "-C", repoDir, "diff", "--cached", "--quiet", "--", cleanRel)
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
