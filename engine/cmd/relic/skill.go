package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/skill"
)

func runSkill(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printSkillUsage(stderr)
		return 2
	}
	switch args[0] {
	case "-h", "--help", "help":
		printSkillUsage(stdout)
		return 0
	case "init":
		return runSkillInit(args[1:], stdout, stderr)
	case "list", "ls":
		return runSkillList(args[1:], stdout, stderr)
	case "add":
		return runSkillAdd(args[1:], stdout, stderr)
	case "update":
		return runSkillUpdate(args[1:], stdout, stderr)
	case "remove", "rm":
		return runSkillRemove(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: unknown skill subcommand %q\n", args[0])
		printSkillUsage(stderr)
		return 2
	}
}

func printSkillUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  relic skill init <name> [--description <text>] [--profile <slug>] [--license <id>] [--push]")
	fmt.Fprintln(w, "  relic skill list")
	fmt.Fprintln(w, "  relic skill add <source> [--skill <name>...] [--branch <branch>] [--force] [--push]")
	fmt.Fprintln(w, "  relic skill update [<name> | --all] [--dry-run] [--force] [--push]")
	fmt.Fprintln(w, "  relic skill remove <name> [--push]")
}

func runSkillInit(args []string, stdout, stderr io.Writer) int {
	var description, license string
	var profiles []string
	var push bool
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stdout, "Usage: relic skill init <name> [--description <text>] [--profile <slug>] [--license <id>] [--push]")
			return 0
		case arg == "--description" || strings.HasPrefix(arg, "--description="):
			val, nextIdx, err := readFlagValue(args, i, "--description")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			description = val
		case arg == "--profile" || strings.HasPrefix(arg, "--profile="):
			val, nextIdx, err := readFlagValue(args, i, "--profile")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			for _, p := range strings.Split(val, ",") {
				if trimmed := strings.TrimSpace(p); trimmed != "" {
					profiles = append(profiles, trimmed)
				}
			}
		case arg == "--license" || strings.HasPrefix(arg, "--license="):
			val, nextIdx, err := readFlagValue(args, i, "--license")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			license = val
		case arg == "--push":
			push = true
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	if len(positional) != 1 {
		fmt.Fprintln(stderr, "Usage: relic skill init <name> [--description <text>] [--profile <slug>] [--license <id>] [--push]")
		return 2
	}

	entry, brain, err := resolveBrain("", "", false)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	created, fullPath, err := skill.InitSkill(brain.Dir, skill.InitOptions{
		Name:        positional[0],
		Description: description,
		Profiles:    profiles,
		License:     license,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if _, err := loadAndValidateBrain(brain.Dir); err != nil {
		fmt.Fprintf(stderr, "error: created skill failed brain validation: %v\n", err)
		return 1
	}

	commitProjectChanges(
		entry,
		[]string{fullPath},
		fmt.Sprintf("skill: init %s", created.Name),
		fmt.Sprintf("Initialized skill %q at %s", created.Name, fullPath),
		push,
		stdout,
		stderr,
	)
	return 0
}

func runSkillList(args []string, stdout, stderr io.Writer) int {
	for _, arg := range args {
		if isHelpFlag(arg) {
			fmt.Fprintln(stdout, "Usage: relic skill list")
			return 0
		}
		fmt.Fprintf(stderr, "error: unexpected argument %q\n", arg)
		return 2
	}

	entry, brain, err := resolveBrain("", "", false)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	lf, _, err := skill.LoadLockfile(brain.Dir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if len(brain.Skills) == 0 {
		fmt.Fprintf(stdout, "No skills found in active brain %q (%s).\n", entry.Name, brain.Dir)
		return 0
	}

	fmt.Fprintf(stdout, "Skills in %q (%d):\n", entry.Name, len(brain.Skills))
	for _, s := range brain.Skills {
		profileText := ""
		if len(s.Profiles) > 0 {
			profileText = fmt.Sprintf(" [%s]", strings.Join(s.Profiles, ", "))
		}

		provenance := "local"
		if lockEntry, tracked := lf.Skills[s.Name]; tracked {
			provenance = formatProvenance(lockEntry)
			if curHash, hashErr := skill.HashSkillDir(filepath.Dir(s.FilePath)); hashErr == nil && lockEntry.ContentHash != "" && curHash != lockEntry.ContentHash {
				provenance += " (modified)"
			}
		}

		fmt.Fprintf(stdout, "  - %s%s — %s\n", s.Name, profileText, s.Description)
		fmt.Fprintf(stdout, "    source: %s\n", provenance)
	}
	return 0
}

func runSkillAdd(args []string, stdout, stderr io.Writer) int {
	var branch string
	var selectedNames []string
	var force, push bool
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stdout, "Usage: relic skill add <source> [--skill <name>...] [--branch <branch>] [--force] [--push]")
			return 0
		case arg == "--skill" || strings.HasPrefix(arg, "--skill="):
			val, nextIdx, err := readFlagValue(args, i, "--skill")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			for _, name := range strings.Split(val, ",") {
				if trimmed := strings.TrimSpace(name); trimmed != "" {
					selectedNames = append(selectedNames, trimmed)
				}
			}
		case arg == "--branch" || arg == "-b" || strings.HasPrefix(arg, "--branch=") || strings.HasPrefix(arg, "-b="):
			name := flagBaseName(arg, "--branch", "-b")
			val, nextIdx, err := readFlagValue(args, i, name)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			branch = val
		case arg == "--force":
			force = true
		case arg == "--push":
			push = true
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	if len(positional) != 1 {
		fmt.Fprintln(stderr, "Usage: relic skill add <source> [--skill <name>...] [--branch <branch>] [--force] [--push]")
		return 2
	}

	// Validate source transport & syntax before resolving brain or touching disk.
	parsed, err := config.ParseSource(positional[0], branch)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	entry, brain, err := resolveBrain("", "", false)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	srcRepoDir, err := prepareSkillSourceDir(parsed)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	discovered, err := skill.DiscoverSourceSkills(srcRepoDir, parsed.Subpath, selectedNames)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	// Pre-check destination conflicts before modifying the brain.
	for _, ds := range discovered {
		dstPath := filepath.Join(brain.Dir, "skills", ds.Skill.Name)
		if info, statErr := os.Lstat(dstPath); statErr == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				fmt.Fprintf(stderr, "error: refusing to overwrite symlinked skill path %q\n", dstPath)
				return 1
			}
			if !force {
				fmt.Fprintf(stderr, "error: skill %q already exists in brain (pass --force to overwrite)\n", ds.Skill.Name)
				return 1
			}
		} else if !os.IsNotExist(statErr) {
			fmt.Fprintf(stderr, "error: stat %q: %v\n", dstPath, statErr)
			return 1
		}
	}

	lf, _, err := skill.LoadLockfile(brain.Dir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	commitSHA := gitops.HeadCommit(srcRepoDir)
	effectiveBranch := parsed.Branch
	if effectiveBranch == "" {
		effectiveBranch = gitops.CurrentBranch(srcRepoDir)
	}
	installedAt := time.Now().UTC().Format(time.RFC3339)

	var installedNames []string
	var commitPaths []string
	for _, ds := range discovered {
		contentHash, installErr := skill.InstallSkill(brain.Dir, ds, force)
		if installErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", installErr)
			return 1
		}
		lf.Skills[ds.Skill.Name] = skill.LockEntry{
			Source:      parsed.Source,
			CloneURL:    parsed.CloneURL,
			Branch:      effectiveBranch,
			Subpath:     ds.Subpath,
			CommitSHA:   commitSHA,
			ContentHash: contentHash,
			InstalledAt: installedAt,
		}
		installedNames = append(installedNames, ds.Skill.Name)
		commitPaths = append(commitPaths, filepath.Join(brain.Dir, "skills", ds.Skill.Name))
	}

	if err := skill.SaveLockfile(brain.Dir, lf); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	commitPaths = append(commitPaths, filepath.Join(brain.Dir, skill.LockfileName))

	if _, err := loadAndValidateBrain(brain.Dir); err != nil {
		fmt.Fprintf(stderr, "error: brain validation failed after installing skill(s): %v\n", err)
		return 1
	}

	commitMsg := fmt.Sprintf("skill: add %s", strings.Join(installedNames, ", "))
	summary := fmt.Sprintf("Installed skill(s) %s from %s", strings.Join(installedNames, ", "), parsed.Source)
	commitProjectChanges(entry, commitPaths, commitMsg, summary, push, stdout, stderr)
	return 0
}

func runSkillUpdate(args []string, stdout, stderr io.Writer) int {
	var all, dryRun, force, push bool
	var positional []string

	for _, arg := range args {
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stdout, "Usage: relic skill update [<name> | --all] [--dry-run] [--force] [--push]")
			return 0
		case arg == "--all":
			all = true
		case arg == "--dry-run":
			dryRun = true
		case arg == "--force":
			force = true
		case arg == "--push":
			push = true
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	if (all && len(positional) > 0) || (!all && len(positional) != 1) {
		fmt.Fprintln(stderr, "Usage: relic skill update [<name> | --all] [--dry-run] [--force] [--push]")
		return 2
	}

	entry, brain, err := resolveBrain("", "", false)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	lf, exists, err := skill.LoadLockfile(brain.Dir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if !exists || len(lf.Skills) == 0 {
		if !all {
			fmt.Fprintf(stderr, "error: skill %q is not tracked in %s\n", positional[0], skill.LockfileName)
			return 1
		}
		fmt.Fprintf(stdout, "No tracked skills in %s.\n", skill.LockfileName)
		return 0
	}

	var targetNames []string
	if all {
		targetNames = lf.SortedSkillNames()
	} else {
		name := strings.TrimSpace(positional[0])
		if err := skill.ValidateNameSlug(name); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if _, ok := lf.Skills[name]; !ok {
			fmt.Fprintf(stderr, "error: skill %q is not tracked in %s\n", name, skill.LockfileName)
			return 1
		}
		targetNames = []string{name}
	}

	var updatedNames []string
	var commitPaths []string
	refreshedSources := make(map[string]string) // cache key -> repo dir
	dryRunRemoteSHAs := make(map[string]*gitops.PullResult)

	for _, name := range targetNames {
		lockEntry := lf.Skills[name]
		rawSource := lockEntry.Source
		if rawSource == "" {
			rawSource = lockEntry.CloneURL
		}
		parsed, parseErr := config.ParseSource(rawSource, lockEntry.Branch)
		if parseErr != nil {
			fmt.Fprintf(stderr, "error: skill %q has invalid tracked source %q: %v\n", name, rawSource, parseErr)
			return 1
		}

		// Detect local modifications against recorded content_hash.
		localSkillDir := filepath.Join(brain.Dir, "skills", name)
		localModified := false
		localMissing := false
		curHash, hashErr := skill.HashSkillDir(localSkillDir)
		if hashErr != nil {
			if os.IsNotExist(hashErr) {
				localMissing = true
			} else {
				fmt.Fprintf(stderr, "error: inspect local skill %q: %v\n", name, hashErr)
				return 1
			}
		} else if lockEntry.ContentHash != "" && curHash != lockEntry.ContentHash {
			localModified = true
		}

		sourceKey := parsed.Source + "@" + parsed.Branch
		var srcRepoDir string
		var upstreamSHA string

		if parsed.IsRemote && dryRun {
			cachePath, cacheErr := config.SkillSourceCachePath(parsed)
			if cacheErr != nil {
				fmt.Fprintf(stderr, "error: %v\n", cacheErr)
				return 1
			}
			if info, statErr := os.Stat(filepath.Join(cachePath, ".git")); statErr == nil && info.IsDir() {
				res, cached := dryRunRemoteSHAs[sourceKey]
				if !cached {
					var pullErr error
					res, pullErr = gitops.PullWithSummary(cachePath, true)
					if pullErr != nil {
						fmt.Fprintf(stderr, "error: check upstream for %q: %v\n", name, pullErr)
						return 1
					}
					dryRunRemoteSHAs[sourceKey] = res
				}
				upstreamSHA = res.AfterSHA
				if upstreamSHA == lockEntry.CommitSHA || upstreamSHA == "" {
					fmt.Fprintf(stdout, "  %s: up-to-date (%s)\n", name, lockEntry.CommitSHA)
				} else if localModified && !force {
					fmt.Fprintf(stdout, "  %s: update available (%s -> %s), would skip (locally modified; use --force to overwrite)\n", name, lockEntry.CommitSHA, upstreamSHA)
				} else {
					fmt.Fprintf(stdout, "  %s: update available (%s -> %s)\n", name, lockEntry.CommitSHA, upstreamSHA)
				}
				continue
			}
		}

		if cachedDir, ok := refreshedSources[sourceKey]; ok {
			srcRepoDir = cachedDir
		} else {
			var prepErr error
			srcRepoDir, prepErr = prepareSkillSourceDir(parsed)
			if prepErr != nil {
				fmt.Fprintf(stderr, "error: refresh source for %q: %v\n", name, prepErr)
				return 1
			}
			refreshedSources[sourceKey] = srcRepoDir
		}

		upstreamSkill, discoverErr := skill.ResolveSourceSkillAtSubpath(srcRepoDir, lockEntry.Subpath, name)
		if discoverErr != nil {
			fmt.Fprintf(stderr, "error: discover upstream skill %q: %v\n", name, discoverErr)
			return 1
		}
		upstreamHash, upHashErr := skill.HashSkillDir(upstreamSkill.Dir)
		if upHashErr != nil {
			fmt.Fprintf(stderr, "error: hash upstream skill %q: %v\n", name, upHashErr)
			return 1
		}
		upstreamSHA = gitops.HeadCommit(srcRepoDir)

		hasUpdate := (upstreamSHA != "" && upstreamSHA != lockEntry.CommitSHA) ||
			(upstreamHash != "" && upstreamHash != lockEntry.ContentHash) ||
			localMissing

		if !hasUpdate {
			fmt.Fprintf(stdout, "  %s: up-to-date\n", name)
			continue
		}

		if localModified && !force {
			if dryRun {
				fmt.Fprintf(stdout, "  %s: update available (%s), would skip (locally modified; use --force to overwrite)\n", name, formatCommitChange(lockEntry.CommitSHA, upstreamSHA))
				continue
			}
			msg := fmt.Sprintf("skill %q has local modifications (pass --force to overwrite)", name)
			if !all {
				fmt.Fprintf(stderr, "error: %s\n", msg)
				return 1
			}
			fmt.Fprintf(stderr, "warning: skipping %s\n", msg)
			continue
		}

		if localMissing && !force {
			if dryRun {
				fmt.Fprintf(stdout, "  %s: missing locally, would skip (use --force to reinstall)\n", name)
				continue
			}
			msg := fmt.Sprintf("skill %q directory is missing locally (pass --force to reinstall)", name)
			if !all {
				fmt.Fprintf(stderr, "error: %s\n", msg)
				return 1
			}
			fmt.Fprintf(stderr, "warning: skipping %s\n", msg)
			continue
		}

		if dryRun {
			fmt.Fprintf(stdout, "  %s: update available (%s)\n", name, formatCommitChange(lockEntry.CommitSHA, upstreamSHA))
			continue
		}

		newHash, installErr := skill.InstallSkill(brain.Dir, *upstreamSkill, true)
		if installErr != nil {
			fmt.Fprintf(stderr, "error: update skill %q: %v\n", name, installErr)
			return 1
		}

		lockEntry.CommitSHA = upstreamSHA
		lockEntry.ContentHash = newHash
		lockEntry.InstalledAt = time.Now().UTC().Format(time.RFC3339)
		if lockEntry.Branch == "" {
			lockEntry.Branch = gitops.CurrentBranch(srcRepoDir)
		}
		lf.Skills[name] = lockEntry
		updatedNames = append(updatedNames, name)
		commitPaths = append(commitPaths, filepath.Join(brain.Dir, "skills", name))
	}

	if dryRun {
		fmt.Fprintln(stdout, "Dry run complete; no files were modified.")
		return 0
	}

	if len(updatedNames) == 0 {
		fmt.Fprintln(stdout, "No skills updated.")
		return 0
	}

	if err := skill.SaveLockfile(brain.Dir, lf); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	commitPaths = append(commitPaths, filepath.Join(brain.Dir, skill.LockfileName))

	if _, err := loadAndValidateBrain(brain.Dir); err != nil {
		fmt.Fprintf(stderr, "error: brain validation failed after updating skill(s): %v\n", err)
		return 1
	}

	commitMsg := fmt.Sprintf("skill: update %s", strings.Join(updatedNames, ", "))
	summary := fmt.Sprintf("Updated skill(s) %s", strings.Join(updatedNames, ", "))
	commitProjectChanges(entry, commitPaths, commitMsg, summary, push, stdout, stderr)
	return 0
}

func runSkillRemove(args []string, stdout, stderr io.Writer) int {
	var push bool
	var positional []string

	for _, arg := range args {
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stdout, "Usage: relic skill remove <name> [--push]")
			return 0
		case arg == "--push":
			push = true
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	if len(positional) != 1 {
		fmt.Fprintln(stderr, "Usage: relic skill remove <name> [--push]")
		return 2
	}

	name := strings.TrimSpace(positional[0])
	if err := skill.ValidateNameSlug(name); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	entry, brain, err := resolveBrain("", "", false)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	skillAbsPath := filepath.Join(brain.Dir, "skills", name)
	skillRelInRepo := relativePaths(entry.LocalPath, []string{skillAbsPath})
	skillTrackedInGit := len(skillRelInRepo) == 1 && gitops.IsTracked(entry.LocalPath, skillRelInRepo[0])

	removedLockEntry, err := skill.RemoveSkill(brain.Dir, name)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	var commitPaths []string
	if skillTrackedInGit {
		commitPaths = append(commitPaths, skillAbsPath)
	}
	if removedLockEntry {
		commitPaths = append(commitPaths, filepath.Join(brain.Dir, skill.LockfileName))
	}

	summary := fmt.Sprintf("Removed skill %q", name)
	if len(commitPaths) == 0 {
		fmt.Fprintf(stdout, "%s.\n", summary)
		return 0
	}

	commitProjectChanges(
		entry,
		commitPaths,
		fmt.Sprintf("skill: remove %s", name),
		summary,
		push,
		stdout,
		stderr,
	)
	return 0
}

func prepareSkillSourceDir(parsed *config.ParsedSource) (string, error) {
	if !parsed.IsRemote {
		info, err := os.Stat(parsed.LocalPath)
		if err != nil {
			return "", fmt.Errorf("stat local source %q: %w", parsed.LocalPath, err)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("local source %q is not a directory", parsed.LocalPath)
		}
		if parsed.Branch != "" && gitops.IsGitRepo(parsed.LocalPath) {
			if err := gitops.SwitchBranch(parsed.LocalPath, parsed.Branch); err != nil {
				return "", err
			}
		}
		return parsed.LocalPath, nil
	}

	sourcesRoot, err := config.SkillSourcesDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(sourcesRoot, 0o700); err != nil {
		return "", fmt.Errorf("create skill source cache dir: %w", err)
	}
	cachePath, err := config.SkillSourceCachePath(parsed)
	if err != nil {
		return "", err
	}
	if _, _, err := gitops.CloneOrPull(parsed.CloneURL, cachePath, parsed.Branch, true); err != nil {
		return "", err
	}
	return cachePath, nil
}

func formatProvenance(e skill.LockEntry) string {
	var parts []string
	if e.Source != "" {
		parts = append(parts, e.Source)
	} else if e.CloneURL != "" {
		parts = append(parts, e.CloneURL)
	}
	if e.Subpath != "" {
		parts = append(parts, "subpath="+e.Subpath)
	}
	if e.CommitSHA != "" {
		parts = append(parts, "@"+e.CommitSHA)
	}
	if len(parts) == 0 {
		return "tracked"
	}
	return strings.Join(parts, " ")
}

func formatCommitChange(oldSHA, newSHA string) string {
	switch {
	case oldSHA != "" && newSHA != "" && oldSHA != newSHA:
		return fmt.Sprintf("%s -> %s", oldSHA, newSHA)
	case newSHA != "":
		return newSHA
	default:
		return "content changed"
	}
}
