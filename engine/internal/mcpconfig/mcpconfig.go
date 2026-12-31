package mcpconfig

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/syncer"
)

const (
	// MaxConfigBytes caps agent config files read into memory.
	MaxConfigBytes = 5 << 20

	excludeStartMarker = "# relic:mcp:start"
	excludeEndMarker   = "# relic:mcp:end"
)

// Format identifies the serialization format of an agent MCP config file.
type Format string

const (
	FormatJSON Format = "json"
	FormatTOML Format = "toml"
)

// Action describes what Install or Uninstall did (or would do in dry-run) for a target file.
type Action string

const (
	ActionCreate    Action = "create"
	ActionUpdate    Action = "update"
	ActionUnchanged Action = "unchanged"
	ActionRemove    Action = "remove"
	ActionDelete    Action = "delete"
	ActionSkip      Action = "skip"
)

// InstallOptions configures `relic mcp install`.
type InstallOptions struct {
	Scope       syncer.Scope
	TargetDir   string
	HomeDir     string
	Agents      []syncer.Agent
	Source      string
	Branch      string
	AllowWrites bool
	Exclude     bool
	DryRun      bool
	// Command overrides command detection (used primarily for tests).
	Command string
}

// UninstallOptions configures `relic mcp uninstall`.
type UninstallOptions struct {
	Scope     syncer.Scope
	TargetDir string
	HomeDir   string
	Agents    []syncer.Agent
	DryRun    bool
}

// Change describes the outcome for a single agent MCP config file.
type Change struct {
	Agent  syncer.Agent
	Path   string
	Format Format
	Action Action
}

// Result summarizes an Install or Uninstall operation.
type Result struct {
	Scope          syncer.Scope
	Command        string
	Args           []string
	Changes        []Change
	ExcludeFile    string
	ExcludeEntries []string
	ExcludeCleaned bool
	DryRun         bool
}

type targetSpec struct {
	agent   syncer.Agent
	rootDir string
	relPath string
	absPath string
	format  Format
}

// ResolveCommand returns "relic" when `relic` is found on PATH, or falls back
// to the current executable path (covering Windows relic.exe or non-PATH installs).
func ResolveCommand() string {
	if _, err := exec.LookPath("relic"); err == nil {
		return "relic"
	}
	if exe, err := os.Executable(); err == nil && strings.TrimSpace(exe) != "" {
		return exe
	}
	return "relic"
}

// BuildArgs constructs the CLI argument list for the generated MCP server entry.
// Read-only mode is the default; "--allow-writes" is included only when allowWrites is true.
func BuildArgs(source, branch string, allowWrites bool) []string {
	args := []string{"mcp"}
	if s := strings.TrimSpace(source); s != "" {
		args = append(args, "--source", s)
	}
	if b := strings.TrimSpace(branch); b != "" {
		args = append(args, "--branch", b)
	}
	if allowWrites {
		args = append(args, "--allow-writes")
	}
	return args
}

// Install merges the Relic MCP server entry into the native config files for the requested agents.
func Install(opts InstallOptions) (*Result, error) {
	scope, rootDir, targets, err := resolveTargets(opts.Scope, opts.TargetDir, opts.HomeDir, opts.Agents)
	if err != nil {
		return nil, err
	}

	cmd := strings.TrimSpace(opts.Command)
	if cmd == "" {
		cmd = ResolveCommand()
	}
	args := BuildArgs(opts.Source, opts.Branch, opts.AllowWrites)

	type plannedWrite struct {
		target targetSpec
		action Action
		data   []byte
		perm   os.FileMode
	}

	plans := make([]plannedWrite, 0, len(targets))
	// Pre-validate all targets (symlinks + parsing) before writing any file.
	for _, t := range targets {
		if err := checkNoSymlinks(t.rootDir, t.absPath); err != nil {
			return nil, err
		}

		existing, exists, perm, err := readExistingConfig(t.absPath)
		if err != nil {
			return nil, err
		}

		var updated []byte
		var changed bool
		switch t.format {
		case FormatJSON:
			updated, changed, err = mergeJSONConfig(t.absPath, existing, exists, cmd, args)
		case FormatTOML:
			var updatedStr string
			updatedStr, changed, err = mergeCodexTOML(t.absPath, string(existing), cmd, args)
			updated = []byte(updatedStr)
		default:
			return nil, fmt.Errorf("unsupported config format %q for %s", t.format, t.agent)
		}
		if err != nil {
			return nil, err
		}

		action := ActionUnchanged
		if !exists {
			action = ActionCreate
		} else if changed {
			action = ActionUpdate
		}

		plans = append(plans, plannedWrite{
			target: t,
			action: action,
			data:   updated,
			perm:   perm,
		})
	}

	res := &Result{
		Scope:   scope,
		Command: cmd,
		Args:    args,
		DryRun:  opts.DryRun,
	}

	var excludePaths []string
	for _, p := range plans {
		if !opts.DryRun && (p.action == ActionCreate || p.action == ActionUpdate) {
			if err := writeFileAtomic(p.target.absPath, p.data, p.perm); err != nil {
				return nil, err
			}
		}
		res.Changes = append(res.Changes, Change{
			Agent:  p.target.agent,
			Path:   p.target.absPath,
			Format: p.target.format,
			Action: p.action,
		})
		excludePaths = append(excludePaths, p.target.absPath)
	}

	if opts.Exclude && scope == syncer.ScopeProject && gitops.IsGitRepo(rootDir) {
		if opts.DryRun {
			excludeFile, patterns, exErr := computeGitExclude(rootDir, excludePaths)
			if exErr != nil {
				return nil, exErr
			}
			res.ExcludeFile = excludeFile
			res.ExcludeEntries = patterns
		} else {
			excludeFile, patterns, exErr := applyGitExclude(rootDir, excludePaths)
			if exErr != nil {
				return nil, exErr
			}
			res.ExcludeFile = excludeFile
			res.ExcludeEntries = patterns
		}
	}

	return res, nil
}

// Uninstall removes only the Relic MCP server entry from the native config files for the requested agents,
// deleting a config file only if no other keys remain.
func Uninstall(opts UninstallOptions) (*Result, error) {
	scope, rootDir, targets, err := resolveTargets(opts.Scope, opts.TargetDir, opts.HomeDir, opts.Agents)
	if err != nil {
		return nil, err
	}

	type plannedRemoval struct {
		target targetSpec
		action Action
		data   []byte
		perm   os.FileMode
	}

	plans := make([]plannedRemoval, 0, len(targets))
	// Pre-validate all targets before mutating any file.
	for _, t := range targets {
		if err := checkNoSymlinks(t.rootDir, t.absPath); err != nil {
			return nil, err
		}

		existing, exists, perm, err := readExistingConfig(t.absPath)
		if err != nil {
			return nil, err
		}
		if !exists {
			plans = append(plans, plannedRemoval{target: t, action: ActionSkip})
			continue
		}

		var updated []byte
		var removed, deleteFile bool
		switch t.format {
		case FormatJSON:
			updated, removed, deleteFile, err = removeJSONConfig(t.absPath, existing)
		case FormatTOML:
			var updatedStr string
			updatedStr, removed, deleteFile, err = removeCodexTOML(t.absPath, string(existing))
			updated = []byte(updatedStr)
		default:
			return nil, fmt.Errorf("unsupported config format %q for %s", t.format, t.agent)
		}
		if err != nil {
			return nil, err
		}

		action := ActionSkip
		if removed {
			if deleteFile {
				action = ActionDelete
			} else {
				action = ActionRemove
			}
		}

		plans = append(plans, plannedRemoval{
			target: t,
			action: action,
			data:   updated,
			perm:   perm,
		})
	}

	res := &Result{
		Scope:  scope,
		DryRun: opts.DryRun,
	}

	var removedPaths []string
	for _, p := range plans {
		if !opts.DryRun {
			switch p.action {
			case ActionDelete:
				if err := os.Remove(p.target.absPath); err != nil && !os.IsNotExist(err) {
					return nil, fmt.Errorf("remove %q: %w", p.target.absPath, err)
				}
			case ActionRemove:
				if err := writeFileAtomic(p.target.absPath, p.data, p.perm); err != nil {
					return nil, err
				}
			}
		}
		res.Changes = append(res.Changes, Change{
			Agent:  p.target.agent,
			Path:   p.target.absPath,
			Format: p.target.format,
			Action: p.action,
		})
		if p.action == ActionDelete || p.action == ActionRemove {
			removedPaths = append(removedPaths, p.target.absPath)
		}
	}

	if scope == syncer.ScopeProject && len(removedPaths) > 0 && gitops.IsGitRepo(rootDir) {
		cleaned, exErr := removeFromGitExclude(rootDir, removedPaths, opts.DryRun)
		if exErr != nil {
			return nil, exErr
		}
		res.ExcludeCleaned = cleaned
	}

	return res, nil
}

func resolveTargets(scope syncer.Scope, targetDir, homeDir string, agents []syncer.Agent) (syncer.Scope, string, []targetSpec, error) {
	if scope == "" {
		scope = syncer.ScopeProject
	}
	if scope != syncer.ScopeProject && scope != syncer.ScopeGlobal {
		return "", "", nil, fmt.Errorf("unsupported scope %q", scope)
	}
	if len(agents) == 0 {
		agents = syncer.DefaultAgents
	}

	var rootDir string
	if scope == syncer.ScopeProject {
		if strings.TrimSpace(targetDir) == "" {
			cwd, err := os.Getwd()
			if err != nil {
				return "", "", nil, fmt.Errorf("get working directory: %w", err)
			}
			targetDir = cwd
		}
		abs, err := filepath.Abs(targetDir)
		if err != nil {
			return "", "", nil, fmt.Errorf("resolve target directory: %w", err)
		}
		rootDir = filepath.Clean(abs)
	} else {
		if strings.TrimSpace(homeDir) == "" {
			h, err := os.UserHomeDir()
			if err != nil {
				return "", "", nil, fmt.Errorf("resolve user home directory: %w", err)
			}
			homeDir = h
		}
		abs, err := filepath.Abs(homeDir)
		if err != nil {
			return "", "", nil, fmt.Errorf("resolve home directory: %w", err)
		}
		rootDir = filepath.Clean(abs)
	}

	targets := make([]targetSpec, 0, len(agents))
	for _, agent := range agents {
		relPath, format, err := agentConfigTarget(agent, scope)
		if err != nil {
			return "", "", nil, err
		}
		targets = append(targets, targetSpec{
			agent:   agent,
			rootDir: rootDir,
			relPath: relPath,
			absPath: filepath.Join(rootDir, relPath),
			format:  format,
		})
	}
	return scope, rootDir, targets, nil
}

func agentConfigTarget(agent syncer.Agent, scope syncer.Scope) (relPath string, format Format, err error) {
	switch agent {
	case syncer.AgentClaude:
		if scope == syncer.ScopeGlobal {
			return ".claude.json", FormatJSON, nil
		}
		return ".mcp.json", FormatJSON, nil
	case syncer.AgentCursor:
		return filepath.Join(".cursor", "mcp.json"), FormatJSON, nil
	case syncer.AgentCodex:
		return filepath.Join(".codex", "config.toml"), FormatTOML, nil
	case syncer.AgentAntigravity:
		return filepath.Join(".gemini", "settings.json"), FormatJSON, nil
	default:
		return "", "", fmt.Errorf("unsupported agent %q", agent)
	}
}

func mergeJSONConfig(path string, existing []byte, exists bool, command string, args []string) ([]byte, bool, error) {
	root := make(map[string]any)
	if exists {
		if err := json.Unmarshal(existing, &root); err != nil {
			return nil, false, fmt.Errorf("parse JSON %q: %w", path, err)
		}
		if root == nil {
			return nil, false, fmt.Errorf("parse JSON %q: top-level value must be a JSON object", path)
		}
	}

	var servers map[string]any
	if raw, ok := root["mcpServers"]; ok && raw != nil {
		m, ok := raw.(map[string]any)
		if !ok {
			return nil, false, fmt.Errorf("parse JSON %q: \"mcpServers\" must be a JSON object", path)
		}
		servers = m
	} else {
		servers = make(map[string]any)
		root["mcpServers"] = servers
	}

	argsAny := make([]any, len(args))
	for i, a := range args {
		argsAny[i] = a
	}
	servers["relic"] = map[string]any{
		"command": command,
		"args":    argsAny,
	}

	encoded, err := encodeJSONDeterministic(root)
	if err != nil {
		return nil, false, fmt.Errorf("encode JSON %q: %w", path, err)
	}
	changed := !exists || !bytes.Equal(existing, encoded)
	return encoded, changed, nil
}

func removeJSONConfig(path string, existing []byte) (updated []byte, removed bool, deleteFile bool, err error) {
	var root map[string]any
	if err := json.Unmarshal(existing, &root); err != nil {
		return nil, false, false, fmt.Errorf("parse JSON %q: %w", path, err)
	}
	if root == nil {
		return nil, false, false, fmt.Errorf("parse JSON %q: top-level value must be a JSON object", path)
	}

	raw, ok := root["mcpServers"]
	if !ok || raw == nil {
		return existing, false, false, nil
	}
	servers, ok := raw.(map[string]any)
	if !ok {
		return nil, false, false, fmt.Errorf("parse JSON %q: \"mcpServers\" must be a JSON object", path)
	}
	if _, exists := servers["relic"]; !exists {
		return existing, false, false, nil
	}

	delete(servers, "relic")
	if len(servers) == 0 {
		delete(root, "mcpServers")
	}
	if len(root) == 0 {
		return nil, true, true, nil
	}

	encoded, err := encodeJSONDeterministic(root)
	if err != nil {
		return nil, false, false, fmt.Errorf("encode JSON %q: %w", path, err)
	}
	return encoded, true, false, nil
}

func encodeJSONDeterministic(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func checkNoSymlinks(rootDir, targetPath string) error {
	rel, err := filepath.Rel(rootDir, targetPath)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("target path %q escapes root %q", targetPath, rootDir)
	}

	parts := strings.Split(rel, string(filepath.Separator))
	cur := rootDir
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		isLast := i == len(parts)-1
		info, statErr := os.Lstat(cur)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				return nil
			}
			return fmt.Errorf("stat %q: %w", cur, statErr)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if isLast {
				return fmt.Errorf("refusing to access symlinked config file %q", cur)
			}
			return fmt.Errorf("refusing to traverse symlinked directory %q", cur)
		}
		if !isLast && !info.IsDir() {
			return fmt.Errorf("parent path %q is not a directory", cur)
		}
		if isLast && !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to access non-regular file %q", cur)
		}
	}
	return nil
}

func readExistingConfig(path string) ([]byte, bool, os.FileMode, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, 0o644, nil
		}
		return nil, false, 0, fmt.Errorf("stat %q: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, false, 0, fmt.Errorf("refusing to read symlinked config file %q", path)
	}
	if !info.Mode().IsRegular() {
		return nil, false, 0, fmt.Errorf("refusing to read non-regular file %q", path)
	}
	if info.Size() > MaxConfigBytes {
		return nil, false, 0, fmt.Errorf("config file %q exceeds maximum size of %d bytes", path, MaxConfigBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false, 0, fmt.Errorf("read %q: %w", path, err)
	}
	return data, true, info.Mode().Perm(), nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create directory %q: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".relic-mcp-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file in %q: %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if perm == 0 {
		perm = 0o644
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace %q: %w", path, err)
	}
	cleanup = false
	return nil
}

func canonicalPath(p string) string {
	clean := filepath.Clean(p)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved)
	}
	var suffix []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		suffix = append([]string{filepath.Base(cur)}, suffix...)
		if resolved, err := filepath.EvalSymlinks(parent); err == nil {
			parts := append([]string{resolved}, suffix...)
			return filepath.Clean(filepath.Join(parts...))
		}
		cur = parent
	}
}

func computeGitExclude(targetDir string, configFiles []string) (string, []string, error) {
	excludeFile, err := gitops.ExcludeFile(targetDir)
	if err != nil {
		return "", nil, err
	}
	repoRoot, err := gitops.RepoRoot(targetDir)
	if err != nil {
		return "", nil, err
	}
	repoRoot = canonicalPath(repoRoot)

	var patterns []string
	for _, f := range configFiles {
		rel, relErr := filepath.Rel(repoRoot, canonicalPath(f))
		if relErr != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		p := filepath.ToSlash(rel)
		if strings.ContainsAny(p, "\r\n\x00") {
			continue
		}
		patterns = append(patterns, p)
	}
	patterns = dedupeSorted(patterns)
	return excludeFile, patterns, nil
}

func applyGitExclude(targetDir string, configFiles []string) (string, []string, error) {
	excludeFile, newPatterns, err := computeGitExclude(targetDir, configFiles)
	if err != nil {
		return "", nil, err
	}
	if len(newPatterns) == 0 {
		return excludeFile, nil, nil
	}
	if err := os.MkdirAll(filepath.Dir(excludeFile), 0o755); err != nil {
		return "", nil, fmt.Errorf("create git exclude dir: %w", err)
	}
	if info, statErr := os.Lstat(excludeFile); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", nil, fmt.Errorf("refusing to write through symlink %q", excludeFile)
	}

	existing := ""
	if data, readErr := os.ReadFile(excludeFile); readErr == nil {
		existing = normalizeNewlines(string(data))
	} else if !os.IsNotExist(readErr) {
		return "", nil, fmt.Errorf("read %q: %w", excludeFile, readErr)
	}

	merged := dedupeSorted(append(extractMarkedBlockEntries(existing), newPatterns...))
	block := excludeStartMarker + "\n" + strings.Join(merged, "\n") + "\n" + excludeEndMarker
	updated := upsertMarkedBlock(existing, block, excludeStartMarker, excludeEndMarker)
	if err := writeFileAtomic(excludeFile, []byte(updated), 0o644); err != nil {
		return "", nil, err
	}
	return excludeFile, merged, nil
}

func removeFromGitExclude(targetDir string, removedFiles []string, dryRun bool) (bool, error) {
	excludeFile, dropPatterns, err := computeGitExclude(targetDir, removedFiles)
	if err != nil {
		return false, err
	}
	if len(dropPatterns) == 0 {
		return false, nil
	}
	info, statErr := os.Lstat(excludeFile)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return false, nil
		}
		return false, statErr
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("refusing to modify symlink %q", excludeFile)
	}
	data, err := os.ReadFile(excludeFile)
	if err != nil {
		return false, err
	}
	existing := normalizeNewlines(string(data))
	currentEntries := extractMarkedBlockEntries(existing)
	if len(currentEntries) == 0 {
		return false, nil
	}

	dropSet := make(map[string]bool, len(dropPatterns))
	for _, p := range dropPatterns {
		dropSet[p] = true
	}

	var remaining []string
	changed := false
	for _, e := range currentEntries {
		if dropSet[e] {
			changed = true
			continue
		}
		remaining = append(remaining, e)
	}
	if !changed {
		return false, nil
	}
	if dryRun {
		return true, nil
	}

	var updated string
	if len(remaining) == 0 {
		updated, _ = removeMarkedBlock(existing, excludeStartMarker, excludeEndMarker)
	} else {
		block := excludeStartMarker + "\n" + strings.Join(remaining, "\n") + "\n" + excludeEndMarker
		updated = upsertMarkedBlock(existing, block, excludeStartMarker, excludeEndMarker)
	}
	if err := writeFileAtomic(excludeFile, []byte(updated), info.Mode().Perm()); err != nil {
		return false, err
	}
	return true, nil
}

func extractMarkedBlockEntries(existing string) []string {
	startIdx := strings.Index(existing, excludeStartMarker)
	endIdx := strings.LastIndex(existing, excludeEndMarker)
	if startIdx < 0 || endIdx <= startIdx {
		return nil
	}
	inner := existing[startIdx+len(excludeStartMarker) : endIdx]
	var out []string
	for _, line := range strings.Split(inner, "\n") {
		if t := strings.TrimSpace(line); t != "" && !strings.HasPrefix(t, "#") {
			out = append(out, t)
		}
	}
	return out
}

func upsertMarkedBlock(existing, block, startMarker, endMarker string) string {
	normalized := normalizeNewlines(existing)
	normalizedBlock := normalizeNewlines(block)
	startIdx := strings.Index(normalized, startMarker)
	endIdx := strings.LastIndex(normalized, endMarker)
	if startIdx >= 0 && endIdx > startIdx {
		before := strings.TrimRight(strings.TrimRight(normalized[:startIdx], " \t"), "\n")
		after := strings.TrimRight(strings.TrimLeft(strings.TrimLeft(normalized[endIdx+len(endMarker):], " \t"), "\n"), "\n")
		var parts []string
		if before != "" {
			parts = append(parts, before)
		}
		parts = append(parts, normalizedBlock)
		if after != "" {
			parts = append(parts, after)
		}
		return strings.Join(parts, "\n\n") + "\n"
	}

	trimmed := strings.TrimRight(normalized, "\n")
	if trimmed == "" {
		return normalizedBlock + "\n"
	}
	return trimmed + "\n\n" + normalizedBlock + "\n"
}

func removeMarkedBlock(existing, startMarker, endMarker string) (string, bool) {
	normalized := normalizeNewlines(existing)
	startIdx := strings.Index(normalized, startMarker)
	endIdx := strings.LastIndex(normalized, endMarker)
	if startIdx < 0 || endIdx <= startIdx {
		return existing, false
	}
	before := strings.TrimRight(strings.TrimRight(normalized[:startIdx], " \t"), "\n")
	after := strings.TrimRight(strings.TrimLeft(strings.TrimLeft(normalized[endIdx+len(endMarker):], " \t"), "\n"), "\n")
	switch {
	case before == "" && after == "":
		return "", true
	case before == "":
		return after + "\n", true
	case after == "":
		return before + "\n", true
	default:
		return before + "\n\n" + after + "\n", true
	}
}

func dedupeSorted(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}
