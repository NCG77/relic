package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/skill"
	"github.com/NCG77/relic/engine/internal/style"
)

func runLayer(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runLayerList(nil, stdout, stderr)
	}
	switch args[0] {
	case "-h", "--help", "help":
		printLayerUsage(stdout)
		return 0
	case "list", "ls":
		return runLayerList(args[1:], stdout, stderr)
	case "add":
		return runLayerAdd(args[1:], stdout, stderr)
	case "remove", "rm":
		return runLayerRemove(args[1:], stdout, stderr)
	case "clear":
		return runLayerClear(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: unknown layer subcommand %q\n", args[0])
		printLayerUsage(stderr)
		return 2
	}
}

func printLayerUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  relic layer [list]")
	fmt.Fprintln(w, "  relic layer add <github-url | owner/repo[@branch] | local-path> [--name <alias>] [--branch <branch>] [--refresh]")
	fmt.Fprintln(w, "  relic layer remove <name | path>")
	fmt.Fprintln(w, "  relic layer clear")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Overlay layers are strictly read-only and composed in precedence order:")
	fmt.Fprintln(w, "  primary > layer_1 > layer_2 > ...")
}

func runLayerList(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && isHelpFlag(args[0]) {
		printLayerUsage(stdout)
		return 0
	}
	if len(args) > 0 {
		fmt.Fprintln(stderr, "Usage: relic layer list")
		return 2
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if len(cfg.Layers) == 0 {
		fmt.Fprintln(stdout, "No overlay layers configured. Run `relic layer add <path | github-url>` to add a read-only skill pack.")
		return 0
	}

	names := make([]string, 0, len(cfg.Layers)+1)
	names = append(names, skill.PrimaryLayerName)
	for _, l := range cfg.Layers {
		names = append(names, l.Name)
	}
	fmt.Fprintf(stdout, "Configured read-only overlay layers (%d, precedence: %s):\n", len(cfg.Layers), strings.Join(names, " > "))
	for i, l := range cfg.Layers {
		kind := "local"
		if l.IsRemote {
			kind = "remote"
		}
		if l.Branch != "" {
			fmt.Fprintf(stdout, "  %d. %s (%s, branch: %s, read-only) -> %s\n", i+1, l.Name, kind, l.Branch, l.EffectiveBrainDir())
		} else {
			fmt.Fprintf(stdout, "  %d. %s (%s, read-only) -> %s\n", i+1, l.Name, kind, l.EffectiveBrainDir())
		}
	}
	return 0
}

func runLayerAdd(args []string, stdout, stderr io.Writer) int {
	var branch, customName string
	var forceRefresh bool
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printLayerUsage(stdout)
			return 0
		case arg == "--branch" || arg == "-b" || strings.HasPrefix(arg, "--branch=") || strings.HasPrefix(arg, "-b="):
			name := flagBaseName(arg, "--branch", "-b")
			val, nextIdx, err := readFlagValue(args, i, name)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			branch = val
		case arg == "--name" || strings.HasPrefix(arg, "--name="):
			val, nextIdx, err := readFlagValue(args, i, "--name")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			customName = val
		case arg == "--refresh":
			forceRefresh = true
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	if len(positional) != 1 {
		fmt.Fprintln(stderr, "Usage: relic layer add <github-url | owner/repo[@branch] | local-path> [--name <alias>] [--branch <branch>] [--refresh]")
		return 2
	}

	if err := validateLayerAlias(customName); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	entry, layerBrain, cloned, pulled, err := resolveLayerEntry(positional[0], branch, customName, forceRefresh, false)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	realNew, err := filepath.EvalSymlinks(entry.EffectiveBrainDir())
	if err != nil {
		fmt.Fprintf(stderr, "error: resolve layer directory: %v\n", err)
		return 1
	}
	realNew = filepath.Clean(realNew)

	if active, activeErr := config.ActiveEntry(cfg); activeErr == nil {
		if realActive, aErr := filepath.EvalSymlinks(active.EffectiveBrainDir()); aErr == nil && filepath.Clean(realActive) == realNew {
			fmt.Fprintf(stderr, "error: cannot add active primary brain %q as a read-only overlay layer\n", active.Name)
			return 1
		}
	}

	for _, existing := range cfg.Layers {
		if existing.Name == entry.Name {
			fmt.Fprintf(stderr, "error: layer named %q is already configured (use --name to set a distinct alias or `relic layer remove %s` first)\n", entry.Name, entry.Name)
			return 1
		}
		if realExisting, eErr := filepath.EvalSymlinks(existing.EffectiveBrainDir()); eErr == nil && filepath.Clean(realExisting) == realNew {
			fmt.Fprintf(stderr, "error: layer path %q is already configured as %q\n", entry.EffectiveBrainDir(), existing.Name)
			return 1
		}
	}

	cfg.Layers = append(cfg.Layers, entry)
	if err := config.Save(cfg); err != nil {
		fmt.Fprintf(stderr, "error: save config: %v\n", err)
		return 1
	}

	action := "Added"
	if entry.IsRemote {
		switch {
		case cloned:
			action = "Cloned and added"
		case pulled:
			action = "Updated and added"
		default:
			action = "Added cached"
		}
	}
	fmt.Fprintf(stdout, "%s read-only layer %q (%s)\n", action, entry.Name, entry.EffectiveBrainDir())
	fmt.Fprintf(stdout, "  AGENTS.md: %s | Style rules: %d | Skills: %d\n", yesNo(strings.TrimSpace(layerBrain.AgentsMD) != ""), style.CountRules(layerBrain.StyleMD), len(layerBrain.Skills))
	return 0
}

func runLayerRemove(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && isHelpFlag(args[0]) {
		printLayerUsage(stdout)
		return 0
	}
	if len(args) != 1 {
		fmt.Fprintln(stderr, "Usage: relic layer remove <name | path>")
		return 2
	}

	target := strings.TrimSpace(args[0])
	if target == "" {
		fmt.Fprintln(stderr, "Usage: relic layer remove <name | path>")
		return 2
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	absTarget, _ := filepath.Abs(target)
	realTarget, _ := filepath.EvalSymlinks(absTarget)

	idx := -1
	for i, l := range cfg.Layers {
		if l.Name == target || l.Source == target || l.EffectiveBrainDir() == target || l.EffectiveBrainDir() == absTarget {
			idx = i
			break
		}
		if realTarget != "" {
			if realExisting, eErr := filepath.EvalSymlinks(l.EffectiveBrainDir()); eErr == nil && filepath.Clean(realExisting) == filepath.Clean(realTarget) {
				idx = i
				break
			}
		}
	}

	if idx == -1 {
		fmt.Fprintf(stderr, "error: layer %q not found in configured layers\n", target)
		return 1
	}

	removed := cfg.Layers[idx]
	cfg.Layers = append(cfg.Layers[:idx], cfg.Layers[idx+1:]...)
	if err := config.Save(cfg); err != nil {
		fmt.Fprintf(stderr, "error: save config: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Removed overlay layer %q (%s)\n", removed.Name, removed.EffectiveBrainDir())
	return 0
}

func runLayerClear(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && isHelpFlag(args[0]) {
		printLayerUsage(stdout)
		return 0
	}
	if len(args) > 0 {
		fmt.Fprintln(stderr, "Usage: relic layer clear")
		return 2
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if len(cfg.Layers) == 0 {
		fmt.Fprintln(stdout, "No overlay layers configured.")
		return 0
	}

	count := len(cfg.Layers)
	cfg.Layers = nil
	if err := config.Save(cfg); err != nil {
		fmt.Fprintf(stderr, "error: save config: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Cleared %d configured overlay layer(s).\n", count)
	return 0
}

func validateLayerAlias(alias string) error {
	trimmed := strings.TrimSpace(alias)
	if trimmed == "" {
		return nil
	}
	if strings.ContainsRune(trimmed, '\x00') || strings.ContainsAny(trimmed, "\r\n/\\") || strings.Contains(trimmed, "..") {
		return fmt.Errorf("invalid layer name %q", alias)
	}
	if strings.EqualFold(trimmed, skill.PrimaryLayerName) {
		return fmt.Errorf("layer name %q is reserved for the primary personal brain", skill.PrimaryLayerName)
	}
	return nil
}

func resolveLayerEntry(raw, branchOverride, customName string, forceRefresh, readOnly bool) (config.LayerEntry, *skill.Brain, bool, bool, error) {
	if readOnly && forceRefresh {
		return config.LayerEntry{}, nil, false, false, errors.New("refresh=true is not permitted in read-only mode")
	}

	parsed, err := config.ParseSource(raw, branchOverride)
	if err != nil {
		return config.LayerEntry{}, nil, false, false, err
	}

	var cloned, pulled bool
	var lastPulled time.Time
	if parsed.IsRemote {
		if readOnly {
			info, statErr := os.Stat(parsed.LocalPath)
			if statErr != nil || !info.IsDir() {
				return config.LayerEntry{}, nil, false, false, fmt.Errorf("remote layer %q is not cached locally and cannot be cloned in read-only mode; run `relic layer add %s` first", parsed.Source, parsed.Source)
			}
		} else {
			cloned, pulled, err = gitops.CloneOrPull(parsed.CloneURL, parsed.LocalPath, parsed.Branch, forceRefresh)
			if err != nil {
				return config.LayerEntry{}, nil, false, false, err
			}
			if cloned || pulled {
				lastPulled = time.Now().UTC()
			}
		}
	} else {
		// Reject symlinked local layer root before ResolveBrainSubdir follows symlinks.
		linfo, lerr := os.Lstat(parsed.LocalPath)
		if lerr != nil {
			return config.LayerEntry{}, nil, false, false, fmt.Errorf("stat layer directory %q: %w", raw, lerr)
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			return config.LayerEntry{}, nil, false, false, fmt.Errorf("layer directory %q must not be a symlink", raw)
		}
		if !linfo.IsDir() {
			return config.LayerEntry{}, nil, false, false, fmt.Errorf("layer path %q is not a directory", raw)
		}
		if parsed.Branch != "" && gitops.IsGitRepo(parsed.LocalPath) {
			if readOnly {
				return config.LayerEntry{}, nil, false, false, fmt.Errorf("branch override %q on local Git layer %q is not permitted in read-only mode", parsed.Branch, parsed.LocalPath)
			}
			if err := gitops.SwitchBranch(parsed.LocalPath, parsed.Branch); err != nil {
				return config.LayerEntry{}, nil, false, false, err
			}
		}
	}

	brainDir, err := config.ResolveBrainSubdir(parsed.LocalPath, parsed.Subpath)
	if err != nil {
		return config.LayerEntry{}, nil, cloned, pulled, err
	}

	layerBrain, valErrs, err := skill.ValidateLayerDir(brainDir)
	if err != nil {
		return config.LayerEntry{}, nil, cloned, pulled, err
	}
	if len(valErrs) > 0 {
		msgs := make([]string, len(valErrs))
		for i, ve := range valErrs {
			msgs[i] = ve.Error()
		}
		return config.LayerEntry{}, nil, cloned, pulled, fmt.Errorf("layer validation failed for %s:\n  - %s", brainDir, strings.Join(msgs, "\n  - "))
	}

	name := parsed.Name
	if trimmed := strings.TrimSpace(customName); trimmed != "" {
		name = trimmed
	}

	entry := config.LayerEntry{
		Name:         name,
		Source:       parsed.Source,
		CloneURL:     parsed.CloneURL,
		LocalPath:    parsed.LocalPath,
		BrainDir:     brainDir,
		Branch:       parsed.Branch,
		Subpath:      parsed.Subpath,
		IsRemote:     parsed.IsRemote,
		LastPulledAt: lastPulled,
	}
	return entry, layerBrain, cloned, pulled, nil
}

func resolveLayerSpecs(cfg *config.Config, cliLayers []string, includeConfigured, readOnly bool) ([]skill.LayerSpec, error) {
	var specs []skill.LayerSpec

	if includeConfigured && cfg != nil {
		for _, entry := range cfg.Layers {
			spec, err := layerEntryToSpec(entry, readOnly)
			if err != nil {
				return nil, err
			}
			specs = append(specs, spec)
		}
	}

	for _, raw := range cliLayers {
		entry, _, _, _, err := resolveLayerEntry(raw, "", "", false, readOnly)
		if err != nil {
			return nil, err
		}
		specs = append(specs, skill.LayerSpec{
			Name:   entry.Name,
			Dir:    entry.EffectiveBrainDir(),
			Source: entry.Source,
		})
	}

	return specs, nil
}

func layerEntryToSpec(entry config.LayerEntry, readOnly bool) (skill.LayerSpec, error) {
	rawPath := strings.TrimSpace(entry.EffectiveBrainDir())
	if rawPath == "" {
		rawPath = strings.TrimSpace(entry.Source)
	}
	if rawPath == "" {
		return skill.LayerSpec{}, errors.New("configured overlay layer has empty path")
	}
	if strings.ContainsRune(rawPath, '\x00') || strings.ContainsAny(rawPath, "\r\n") {
		return skill.LayerSpec{}, fmt.Errorf("invalid configured layer path %q", rawPath)
	}

	// If the user hand-edited config.json with a remote URL string, resolve it safely.
	if strings.HasPrefix(rawPath, "https://") || strings.HasPrefix(rawPath, "http://") || strings.HasPrefix(rawPath, "git@") || strings.Contains(rawPath, "://") {
		resolved, _, _, _, err := resolveLayerEntry(rawPath, entry.Branch, entry.Name, false, readOnly)
		if err != nil {
			return skill.LayerSpec{}, err
		}
		return skill.LayerSpec{
			Name:   resolved.Name,
			Dir:    resolved.EffectiveBrainDir(),
			Source: resolved.Source,
		}, nil
	}

	absPath, err := filepath.Abs(rawPath)
	if err != nil {
		return skill.LayerSpec{}, fmt.Errorf("resolve configured layer %q: %w", rawPath, err)
	}

	linfo, lerr := os.Lstat(absPath)
	if lerr != nil {
		return skill.LayerSpec{}, fmt.Errorf("configured layer %q (%s): %w", entry.Name, absPath, lerr)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return skill.LayerSpec{}, fmt.Errorf("configured layer %q (%s) must not be a symlink", entry.Name, absPath)
	}
	if !linfo.IsDir() {
		return skill.LayerSpec{}, fmt.Errorf("configured layer %q (%s) is not a directory", entry.Name, absPath)
	}

	brainDir := absPath
	if strings.TrimSpace(entry.Subpath) != "" {
		resolvedDir, subErr := config.ResolveBrainSubdir(absPath, entry.Subpath)
		if subErr != nil {
			return skill.LayerSpec{}, fmt.Errorf("configured layer %q: %w", entry.Name, subErr)
		}
		brainDir = resolvedDir
	}

	name := strings.TrimSpace(entry.Name)
	if name == "" {
		name = filepath.Base(filepath.Clean(brainDir))
	}
	source := strings.TrimSpace(entry.Source)
	if source == "" {
		source = brainDir
	}

	return skill.LayerSpec{
		Name:   name,
		Dir:    brainDir,
		Source: source,
	}, nil
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}
