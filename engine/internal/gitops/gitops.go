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
	var cmdArgs []string
	if dir != "" {
		cmdArgs = append(cmdArgs, "-C", dir)
	}
	cmdArgs = append(cmdArgs, args...)

	cmd := exec.Command("git", cmdArgs...)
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

// OriginURL returns the remote origin URL of dir, or an empty string if unset.
func OriginURL(dir string) string {
	out, err := runGit(dir, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return out
}

// CloneOrPull clones repoURL into destDir, or fast-forward pulls if already cloned.
func CloneOrPull(repoURL, destDir string) (cloned bool, err error) {
	gitDir := filepath.Join(destDir, ".git")
	if info, statErr := os.Stat(gitDir); statErr == nil && info.IsDir() {
		if err := Pull(destDir); err != nil {
			return false, err
		}
		return false, nil
	}

	if err := os.MkdirAll(filepath.Dir(destDir), 0o755); err != nil {
		return false, fmt.Errorf("create brain cache dir: %w", err)
	}
	if _, err := runGit("", "clone", "--depth", "1", repoURL, destDir); err != nil {
		return false, err
	}
	return true, nil
}

// Pull fast-forward pulls the repository at repoDir.
func Pull(repoDir string) error {
	_, err := runGit(repoDir, "pull", "--ff-only")
	return err
}

// CommitFile stages relPath in repoDir and creates a local commit if there are staged changes.
func CommitFile(repoDir, relPath, message string) (committed bool, err error) {
	if !IsGitRepo(repoDir) {
		return false, nil
	}
	if _, err := runGit(repoDir, "add", "--", relPath); err != nil {
		return false, err
	}
	cmd := exec.Command("git", "-C", repoDir, "diff", "--cached", "--quiet", "--", relPath)
	if err := cmd.Run(); err == nil {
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
