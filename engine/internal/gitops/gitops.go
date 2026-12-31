package gitops

import (
	"bytes"
	"errors"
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
		return "", formatGitError(args, stdout.String(), stderr.String(), err)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func formatGitError(args []string, stdout, stderr string, err error) error {
	errOut := strings.TrimSpace(stderr)
	if errOut == "" {
		errOut = strings.TrimSpace(stdout)
	}
	hint := classifyGitError(errOut)
	if errOut != "" {
		if hint != "" {
			return fmt.Errorf("git %s: %s (%w)\n%s", strings.Join(args, " "), errOut, err, hint)
		}
		return fmt.Errorf("git %s: %s (%w)", strings.Join(args, " "), errOut, err)
	}
	if hint != "" {
		return fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, hint)
	}
	return fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
}

// classifyGitError inspects Git error output and returns a concise, actionable
// recovery hint for common failure modes, or an empty string if unclassified.
func classifyGitError(errOut string) string {
	lower := strings.ToLower(strings.TrimSpace(errOut))
	if lower == "" {
		return ""
	}

	switch {
	case strings.Contains(lower, "could not read username") ||
		strings.Contains(lower, "could not read password") ||
		strings.Contains(lower, "terminal prompts disabled") ||
		strings.Contains(lower, "authentication failed") ||
		strings.Contains(lower, "permission denied (publickey)") ||
		strings.Contains(lower, "invalid username or token") ||
		strings.Contains(lower, "invalid username or password") ||
		strings.Contains(lower, "http basic: access denied"):
		return "hint: git authentication failed in non-interactive mode; configure SSH keys or a git credential helper (e.g., `gh auth setup-git`) and retry"

	case strings.Contains(lower, "no configured push destination") ||
		strings.Contains(lower, "has no upstream branch") ||
		strings.Contains(lower, "does not appear to be a git repository") ||
		strings.Contains(lower, "no such remote") ||
		strings.Contains(lower, "no tracking information for the current branch"):
		return "hint: no remote or upstream branch is configured; run `git remote add origin <url>` or `git push -u origin <branch>` in your local clone"

	case strings.Contains(lower, "could not read from remote repository"):
		return "hint: git authentication or remote access failed in non-interactive mode; check your remote URL, SSH keys, or credential helper and retry"

	case strings.Contains(lower, "not possible to fast-forward"):
		return "hint: local branch has diverged from remote and cannot fast-forward; inspect or rebase manually in your local clone (e.g., `git pull --rebase`)"

	case strings.Contains(lower, "non-fast-forward") ||
		strings.Contains(lower, "fetch first") ||
		strings.Contains(lower, "updates were rejected"):
		return "hint: remote has newer commits (non-fast-forward); run `relic pull` or rebase manually in your local clone (`git pull --rebase`) before pushing"

	case strings.Contains(lower, "author identity unknown") ||
		strings.Contains(lower, "unable to auto-detect email address") ||
		strings.Contains(lower, "please tell me who you are") ||
		strings.Contains(lower, "empty ident name"):
		return "hint: git author identity is not configured; run `git config --global user.name \"Your Name\"` and `git config --global user.email \"you@example.com\"`"
	}

	return ""
}

// PullResult describes the outcome of fetching and optionally fast-forwarding a repository.
type PullResult struct {
	BeforeSHA      string
	AfterSHA       string
	Updated        bool
	DryRun         bool
	CanFastForward bool
	Commits        string
	DiffStat       string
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
		BeforeSHA:      shortSHA(before),
		AfterSHA:       shortSHA(after),
		DryRun:         dryRun,
		CanFastForward: true,
	}
	if before == after {
		return res, nil
	}

	canFF, err := isAncestor(repoDir, "HEAD", targetRef)
	if err != nil {
		return nil, err
	}
	res.CanFastForward = canFF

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

func isAncestor(repoDir, ancestor, descendant string) (bool, error) {
	if err := validateRepoLocalConfig(repoDir); err != nil {
		return false, err
	}
	args := []string{"merge-base", "--is-ancestor", ancestor, descendant}
	cmd := newGitCmd(repoDir, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return false, nil
		}
		return false, formatGitError(args, stdout.String(), stderr.String(), err)
	}
	return true, nil
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
