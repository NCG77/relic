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

// UnsafeRepoConfigError is returned when a repository's local or worktree Git
// configuration defines an executable config key that Relic refuses to run.
type UnsafeRepoConfigError struct {
	Key   string
	Scope string
}

func (e *UnsafeRepoConfigError) Error() string {
	scope := strings.TrimSpace(e.Scope)
	if scope == "" {
		scope = "local"
	}
	unsetFlag := "--local"
	if scope == "worktree" {
		unsetFlag = "--worktree"
	}
	return fmt.Sprintf(
		"unsafe repo-local git config key %q (in %s config) is not allowed; move this setting to your global ~/.gitconfig (`git config --global %s <value>`) or unset it locally (`git config %s --unset %s`)",
		e.Key, scope, e.Key, unsetFlag, e.Key,
	)
}

var errNotGitRepo = errors.New("not a git repository")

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
			return &UnsafeRepoConfigError{Key: key, Scope: scope}
		}
	}
	return nil
}

// CheckRepoLocalConfig checks whether dir's repo-local or worktree Git config
// contains any blocked executable config keys, returning an *UnsafeRepoConfigError
// if one is found.
func CheckRepoLocalConfig(dir string) error {
	return validateRepoLocalConfig(dir)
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

// IsGitRepo reports whether dir is inside a Git working tree using pure-Go
// filesystem inspection without executing git.
func IsGitRepo(dir string) bool {
	_, dotGit, info, err := findDotGit(dir)
	if err != nil {
		return false
	}
	if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	if info.Mode().IsRegular() && info.Size() <= maxGitFileBytes {
		raw, readErr := os.ReadFile(dotGit)
		if readErr != nil {
			return false
		}
		firstLine, _, _ := strings.Cut(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		return strings.HasPrefix(firstLine, "gitdir:") && strings.TrimSpace(strings.TrimPrefix(firstLine, "gitdir:")) != ""
	}
	return false
}

// RepoRoot returns the top-level working tree directory for dir using pure-Go
// filesystem inspection without executing git.
func RepoRoot(dir string) (string, error) {
	layout, err := resolveValidatedRepoLayout(dir)
	if err != nil {
		return "", err
	}
	return layout.root, nil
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

type repoLayout struct {
	root          string
	gitDir        string
	commonGitDir  string
	excludeGitDir string
}

func findDotGit(dir string) (realRoot, dotGit string, dotGitInfo os.FileInfo, err error) {
	if strings.TrimSpace(dir) == "" {
		return "", "", nil, errNotGitRepo
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", "", nil, fmt.Errorf("resolve path: %w", err)
	}
	realDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return "", "", nil, err
	}
	realDir = filepath.Clean(realDir)
	dirInfo, err := os.Stat(realDir)
	if err != nil {
		return "", "", nil, err
	}
	if !dirInfo.IsDir() {
		return "", "", nil, errNotGitRepo
	}

	cur := realDir
	for {
		candidate := filepath.Join(cur, ".git")
		info, lstatErr := os.Lstat(candidate)
		if lstatErr == nil {
			if realDir == candidate || strings.HasPrefix(realDir, candidate+string(os.PathSeparator)) {
				return "", "", nil, errNotGitRepo
			}
			return cur, candidate, info, nil
		}
		if !os.IsNotExist(lstatErr) {
			return "", "", nil, fmt.Errorf("inspect .git entry: %w", lstatErr)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", "", nil, errNotGitRepo
		}
		cur = parent
	}
}

func resolveValidatedRepoLayout(dir string) (repoLayout, error) {
	realRepoRoot, dotGit, dotGitInfo, err := findDotGit(dir)
	if err != nil {
		return repoLayout{}, err
	}
	if dotGitInfo.Mode()&os.ModeSymlink != 0 {
		return repoLayout{}, fmt.Errorf("refusing to use symlinked .git path")
	}

	switch {
	case dotGitInfo.IsDir():
		realDotGit, evalErr := filepath.EvalSymlinks(dotGit)
		if evalErr != nil {
			return repoLayout{}, fmt.Errorf("resolve .git directory: %w", evalErr)
		}
		if filepath.Clean(realDotGit) != dotGit {
			return repoLayout{}, fmt.Errorf("refusing to use .git directory outside repository root")
		}
		return repoLayout{
			root:          realRepoRoot,
			gitDir:        dotGit,
			commonGitDir:  dotGit,
			excludeGitDir: dotGit,
		}, nil
	case dotGitInfo.Mode().IsRegular():
		return resolveVerifiedGitFile(realRepoRoot, dotGit, dotGitInfo)
	default:
		return repoLayout{}, fmt.Errorf("unsupported .git entry type")
	}
}

func resolveValidatedExcludePaths(dir string) (gitDir, infoDir, excludePath string, err error) {
	layout, err := resolveValidatedRepoLayout(dir)
	if err != nil {
		return "", "", "", err
	}

	excludeGitDir := layout.excludeGitDir
	infoDir = filepath.Join(excludeGitDir, "info")
	excludePath = filepath.Join(infoDir, "exclude")

	if err := validateInfoDirIfPresent(excludeGitDir, infoDir); err != nil {
		return "", "", "", err
	}
	if err := validateExcludeLeaf(infoDir, excludePath); err != nil {
		return "", "", "", err
	}
	return excludeGitDir, infoDir, excludePath, nil
}

func resolveVerifiedGitFile(realRepoRoot, dotGit string, dotGitInfo os.FileInfo) (repoLayout, error) {
	if dotGitInfo.Size() > maxGitFileBytes {
		return repoLayout{}, fmt.Errorf("invalid .git file: exceeds maximum size")
	}
	raw, err := os.ReadFile(dotGit)
	if err != nil {
		return repoLayout{}, fmt.Errorf("read .git file: %w", err)
	}
	firstLine, _, _ := strings.Cut(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	if !strings.HasPrefix(firstLine, "gitdir:") {
		return repoLayout{}, fmt.Errorf("invalid .git file: missing gitdir prefix")
	}
	rawGitDir := strings.TrimSpace(strings.TrimPrefix(firstLine, "gitdir:"))
	if rawGitDir == "" {
		return repoLayout{}, fmt.Errorf("invalid .git file: empty gitdir")
	}

	gitDir := rawGitDir
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(realRepoRoot, gitDir)
	}
	gitDir = filepath.Clean(gitDir)

	gitDirInfo, err := os.Lstat(gitDir)
	if err != nil {
		return repoLayout{}, fmt.Errorf("inspect gitdir: %w", err)
	}
	if gitDirInfo.Mode()&os.ModeSymlink != 0 || !gitDirInfo.IsDir() {
		return repoLayout{}, fmt.Errorf("refusing to use invalid or symlinked gitdir")
	}

	if _, statErr := os.Lstat(filepath.Join(gitDir, "commondir")); statErr == nil {
		return resolveVerifiedWorktreeLayout(realRepoRoot, dotGit, gitDir)
	}
	return resolveVerifiedSubmoduleLayout(realRepoRoot, gitDir)
}

func resolveVerifiedWorktreeLayout(realRepoRoot, dotGit, gitDir string) (repoLayout, error) {
	// Verify that <gitdir>/gitdir exists as a regular non-symlink file and points back to <realRepoRoot>/.git.
	backRefRaw, err := readSafeGitFile(filepath.Join(gitDir, "gitdir"))
	if err != nil {
		return repoLayout{}, fmt.Errorf("refusing to use unverified external gitdir")
	}
	backRef := strings.TrimSpace(strings.ReplaceAll(string(backRefRaw), "\r\n", "\n"))
	if backRef == "" {
		return repoLayout{}, fmt.Errorf("refusing to use unverified external gitdir")
	}
	if !filepath.IsAbs(backRef) {
		backRef = filepath.Join(gitDir, backRef)
	}
	resolvedBackRef, err := filepath.EvalSymlinks(filepath.Clean(backRef))
	if err != nil || filepath.Clean(resolvedBackRef) != dotGit {
		return repoLayout{}, fmt.Errorf("refusing to use unverified external gitdir")
	}

	// Resolve common git dir via <gitdir>/commondir and verify no symlinked components.
	commonRefRaw, err := readSafeGitFile(filepath.Join(gitDir, "commondir"))
	if err != nil {
		return repoLayout{}, fmt.Errorf("refusing to use unverified external gitdir")
	}
	rawCommonDir := strings.TrimSpace(strings.ReplaceAll(string(commonRefRaw), "\r\n", "\n"))
	if rawCommonDir == "" {
		return repoLayout{}, fmt.Errorf("refusing to use unverified external gitdir")
	}
	commonDir := rawCommonDir
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(gitDir, commonDir)
	}
	commonDir = filepath.Clean(commonDir)

	commonDirInfo, err := os.Lstat(commonDir)
	if err != nil {
		return repoLayout{}, fmt.Errorf("inspect worktree common gitdir: %w", err)
	}
	if commonDirInfo.Mode()&os.ModeSymlink != 0 || !commonDirInfo.IsDir() {
		return repoLayout{}, fmt.Errorf("refusing to use symlinked or invalid common gitdir")
	}

	realCommonDir, err := filepath.EvalSymlinks(commonDir)
	if err != nil {
		return repoLayout{}, fmt.Errorf("resolve worktree common gitdir: %w", err)
	}
	realCommonDir = filepath.Clean(realCommonDir)

	realGitDir, err := filepath.EvalSymlinks(gitDir)
	if err != nil {
		return repoLayout{}, fmt.Errorf("resolve worktree gitdir: %w", err)
	}
	realGitDir = filepath.Clean(realGitDir)

	rel, err := filepath.Rel(realCommonDir, realGitDir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return repoLayout{}, fmt.Errorf("refusing to use unverified external gitdir")
	}
	relParts := strings.Split(filepath.ToSlash(rel), "/")
	if len(relParts) < 2 || relParts[0] != "worktrees" {
		return repoLayout{}, fmt.Errorf("refusing to use unverified external gitdir")
	}

	// Verify no symlink exists on any path component between commonDir and gitDir.
	cur := commonDir
	for _, part := range relParts {
		cur = filepath.Join(cur, part)
		info, lstatErr := os.Lstat(cur)
		if lstatErr != nil {
			return repoLayout{}, fmt.Errorf("inspect worktree gitdir component: %w", lstatErr)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return repoLayout{}, fmt.Errorf("refusing to use symlinked worktree gitdir path")
		}
	}

	return repoLayout{
		root:          realRepoRoot,
		gitDir:        realGitDir,
		commonGitDir:  realCommonDir,
		excludeGitDir: realCommonDir,
	}, nil
}

func resolveVerifiedSubmoduleLayout(realRepoRoot, gitDir string) (repoLayout, error) {
	// Locate the enclosing superproject .git directory for <super>/.git/modules/...
	// (or <super>/.git/worktrees/<wt>/modules/...).
	superDotGit := ""
	cur := filepath.Dir(gitDir)
	for {
		if filepath.Base(cur) == ".git" {
			superDotGit = cur
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	if superDotGit == "" {
		return repoLayout{}, fmt.Errorf("refusing to use unverified external gitdir")
	}

	superInfo, err := os.Lstat(superDotGit)
	if err != nil || superInfo.Mode()&os.ModeSymlink != 0 || !superInfo.IsDir() {
		return repoLayout{}, fmt.Errorf("refusing to use unverified external gitdir")
	}

	realSuperDotGit, err := filepath.EvalSymlinks(superDotGit)
	if err != nil {
		return repoLayout{}, fmt.Errorf("resolve superproject gitdir: %w", err)
	}
	realSuperDotGit = filepath.Clean(realSuperDotGit)

	realGitDir, err := filepath.EvalSymlinks(gitDir)
	if err != nil {
		return repoLayout{}, fmt.Errorf("resolve submodule gitdir: %w", err)
	}
	realGitDir = filepath.Clean(realGitDir)

	rel, err := filepath.Rel(realSuperDotGit, realGitDir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return repoLayout{}, fmt.Errorf("refusing to use unverified external gitdir")
	}
	relParts := strings.Split(filepath.ToSlash(rel), "/")
	isStandardModule := len(relParts) >= 2 && relParts[0] == "modules"
	isWorktreeModule := len(relParts) >= 4 && relParts[0] == "worktrees" && relParts[2] == "modules"
	if !isStandardModule && !isWorktreeModule {
		return repoLayout{}, fmt.Errorf("refusing to use unverified external gitdir")
	}

	// Verify no symlink exists on any path component between superDotGit and gitDir.
	walkCur := superDotGit
	for _, part := range relParts {
		walkCur = filepath.Join(walkCur, part)
		info, lstatErr := os.Lstat(walkCur)
		if lstatErr != nil {
			return repoLayout{}, fmt.Errorf("inspect submodule gitdir component: %w", lstatErr)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return repoLayout{}, fmt.Errorf("refusing to use symlinked submodule gitdir path")
		}
	}

	// Verify <gitDir>/config exists as a regular non-symlink file and its core.worktree
	// resolves back to realRepoRoot.
	cfgRaw, err := readSafeGitFile(filepath.Join(realGitDir, "config"))
	if err != nil {
		return repoLayout{}, fmt.Errorf("refusing to use unverified external gitdir")
	}
	worktreeVal, ok := parseGitConfigValue(string(cfgRaw), "core", "", "worktree")
	if !ok || strings.TrimSpace(worktreeVal) == "" {
		return repoLayout{}, fmt.Errorf("refusing to use unverified external gitdir")
	}
	worktreePath := worktreeVal
	if !filepath.IsAbs(worktreePath) {
		worktreePath = filepath.Join(realGitDir, worktreePath)
	}
	resolvedWorktree, err := filepath.EvalSymlinks(filepath.Clean(worktreePath))
	if err != nil || filepath.Clean(resolvedWorktree) != realRepoRoot {
		return repoLayout{}, fmt.Errorf("refusing to use unverified external gitdir")
	}

	return repoLayout{
		root:          realRepoRoot,
		gitDir:        realGitDir,
		commonGitDir:  realGitDir,
		excludeGitDir: realGitDir,
	}, nil
}

func readSafeGitFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing to read symlinked git metadata file")
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing to read non-regular git metadata file")
	}
	if info.Size() > maxGitFileBytes {
		return nil, fmt.Errorf("git metadata file exceeds maximum size")
	}
	return os.ReadFile(path)
}

func readSafeGitRelFile(baseDir, slashRelPath string) ([]byte, bool, error) {
	if slashRelPath == "" || strings.HasPrefix(slashRelPath, "/") || strings.ContainsRune(slashRelPath, '\x00') {
		return nil, false, fmt.Errorf("invalid relative git path")
	}
	parts := strings.Split(slashRelPath, "/")
	cur := filepath.Clean(baseDir)
	for i, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsRune(part, '\\') {
			return nil, false, fmt.Errorf("invalid relative git path")
		}
		cur = filepath.Join(cur, part)
		if i < len(parts)-1 {
			info, err := os.Lstat(cur)
			if err != nil {
				if os.IsNotExist(err) {
					return nil, false, nil
				}
				return nil, false, err
			}
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return nil, false, fmt.Errorf("refusing to traverse symlinked or non-directory git path")
			}
		}
	}
	data, err := readSafeGitFile(cur)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return data, true, nil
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

// OriginURL returns the remote origin URL of dir using pure-Go Git config parsing,
// or an empty string if unset or unavailable.
func OriginURL(dir string) string {
	layout, err := resolveValidatedRepoLayout(dir)
	if err != nil {
		return ""
	}
	cfgRaw, err := readSafeGitFile(filepath.Join(layout.commonGitDir, "config"))
	if err != nil {
		return ""
	}
	val, ok := parseGitConfigValue(string(cfgRaw), "remote", "origin", "url")
	if !ok {
		return ""
	}
	return strings.TrimSpace(val)
}

// CurrentBranch returns the active branch name of dir using pure-Go HEAD inspection,
// or an empty string if detached, unborn/reftable-invalid, or unavailable.
func CurrentBranch(dir string) string {
	layout, err := resolveValidatedRepoLayout(dir)
	if err != nil {
		return ""
	}
	headRaw, err := readSafeGitFile(filepath.Join(layout.gitDir, "HEAD"))
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(strings.ReplaceAll(string(headRaw), "\r\n", "\n"))
	if !strings.HasPrefix(head, "ref:") {
		return ""
	}
	refName := strings.TrimSpace(strings.TrimPrefix(head, "ref:"))
	if !strings.HasPrefix(refName, "refs/heads/") {
		return ""
	}
	branch := strings.TrimPrefix(refName, "refs/heads/")
	if branch == "" || branch == ".invalid" {
		return ""
	}
	return branch
}

// HeadCommit returns the short SHA of HEAD in dir using pure-Go ref inspection,
// or an empty string if unavailable.
func HeadCommit(dir string) string {
	layout, err := resolveValidatedRepoLayout(dir)
	if err != nil {
		return ""
	}
	headRaw, err := readSafeGitFile(filepath.Join(layout.gitDir, "HEAD"))
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(strings.ReplaceAll(string(headRaw), "\r\n", "\n"))
	if isHexSHA(head) {
		return shortSHA(head)
	}
	if !strings.HasPrefix(head, "ref:") {
		return ""
	}
	refName := strings.TrimSpace(strings.TrimPrefix(head, "ref:"))
	sha := resolveRefSHA(layout, refName, 0)
	if sha == "" {
		return ""
	}
	return shortSHA(sha)
}

func resolveRefSHA(layout repoLayout, refName string, depth int) string {
	if depth > 5 || refName == "" || strings.HasSuffix(refName, "/.invalid") {
		return ""
	}
	searchDirs := []string{layout.commonGitDir}
	if layout.gitDir != layout.commonGitDir {
		searchDirs = []string{layout.gitDir, layout.commonGitDir}
	}
	for _, base := range searchDirs {
		data, exists, err := readSafeGitRelFile(base, refName)
		if err != nil || !exists {
			continue
		}
		val := strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n"))
		if isHexSHA(val) {
			return val
		}
		if strings.HasPrefix(val, "ref:") {
			nextRef := strings.TrimSpace(strings.TrimPrefix(val, "ref:"))
			return resolveRefSHA(layout, nextRef, depth+1)
		}
	}

	packedRaw, err := readSafeGitFile(filepath.Join(layout.commonGitDir, "packed-refs"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(packedRaw), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "^") {
			continue
		}
		sha, name, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		if strings.TrimSpace(name) == refName && isHexSHA(sha) {
			return sha
		}
	}
	return ""
}

func isHexSHA(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// parseGitConfigValue parses a Git INI-format config file and returns the last
// matching value for (section, subsection, key). Section and key names are
// matched case-insensitively; subsection names are matched case-sensitively.
func parseGitConfigValue(content, targetSection, targetSubsection, targetKey string) (string, bool) {
	wantSection := strings.ToLower(targetSection)
	wantKey := strings.ToLower(targetKey)

	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	curSection := ""
	curSubsection := ""
	var result string
	found := false

	for i := 0; i < len(lines); i++ {
		line := strings.TrimLeft(lines[i], " \t")
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			sec, sub, ok := parseGitConfigSectionHeader(line)
			if ok {
				curSection = strings.ToLower(sec)
				curSubsection = sub
			}
			continue
		}

		// Handle backslash line continuations for key = value entries.
		rawEntry := line
		for hasTrailingContinuation(rawEntry) && i+1 < len(lines) {
			rawEntry = rawEntry[:len(rawEntry)-1] + lines[i+1]
			i++
		}

		eqIdx := strings.IndexByte(rawEntry, '=')
		if eqIdx <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(rawEntry[:eqIdx]))
		if curSection != wantSection || curSubsection != targetSubsection || key != wantKey {
			continue
		}
		result = parseGitConfigRawValue(rawEntry[eqIdx+1:])
		found = true
	}
	return result, found
}

func parseGitConfigSectionHeader(line string) (section, subsection string, ok bool) {
	closeIdx := -1
	inQuote := false
	escaped := false
	for i := 1; i < len(line); i++ {
		c := line[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '\\' && inQuote {
			escaped = true
			continue
		}
		if c == '"' {
			inQuote = !inQuote
			continue
		}
		if c == ']' && !inQuote {
			closeIdx = i
			break
		}
	}
	if closeIdx <= 1 {
		return "", "", false
	}
	header := strings.TrimSpace(line[1:closeIdx])
	if qStart := strings.IndexByte(header, '"'); qStart >= 0 {
		sec := strings.TrimSpace(header[:qStart])
		rest := header[qStart+1:]
		var sub strings.Builder
		esc := false
		closed := false
		for i := 0; i < len(rest); i++ {
			c := rest[i]
			if esc {
				sub.WriteByte(c)
				esc = false
				continue
			}
			if c == '\\' {
				esc = true
				continue
			}
			if c == '"' {
				closed = true
				break
			}
			sub.WriteByte(c)
		}
		if !closed || sec == "" {
			return "", "", false
		}
		return sec, sub.String(), true
	}
	if dot := strings.IndexByte(header, '.'); dot > 0 {
		return header[:dot], header[dot+1:], true
	}
	return header, "", header != ""
}

func hasTrailingContinuation(s string) bool {
	count := 0
	for i := len(s) - 1; i >= 0 && s[i] == '\\'; i-- {
		count++
	}
	return count%2 == 1
}

func parseGitConfigRawValue(raw string) string {
	var b strings.Builder
	inQuote := false
	escaped := false
	trimmed := strings.TrimLeft(raw, " \t")
	trailingWS := 0

	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if escaped {
			switch c {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'b':
				b.WriteByte('\b')
			default:
				b.WriteByte(c)
			}
			escaped = false
			trailingWS = 0
			continue
		}
		if c == '\\' {
			escaped = true
			trailingWS = 0
			continue
		}
		if c == '"' {
			inQuote = !inQuote
			trailingWS = 0
			continue
		}
		if !inQuote && (c == '#' || c == ';') {
			break
		}
		b.WriteByte(c)
		if !inQuote && (c == ' ' || c == '\t') {
			trailingWS++
		} else {
			trailingWS = 0
		}
	}
	out := b.String()
	if trailingWS > 0 && trailingWS <= len(out) {
		out = out[:len(out)-trailingWS]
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
	if !IsGitRepo(repoDir) {
		return false, nil
	}
	if err := validateRepoLocalConfig(repoDir); err != nil {
		return false, err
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
