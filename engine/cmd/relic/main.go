package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NCG77/relic/engine/internal/compiler"
	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/skill"
	"github.com/NCG77/relic/engine/internal/starter"
	"github.com/NCG77/relic/engine/internal/style"
	"github.com/NCG77/relic/engine/internal/syncer"
)

// version is overridden at release build time via -ldflags "-X main.version=<tag>".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}

	switch args[0] {
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	case "-v", "--version", "version":
		fmt.Fprintf(stdout, "relic %s\n", version)
		return 0
	case "init":
		return runInit(args[1:], stdout, stderr)
	case "use":
		return runUse(args[1:], stdout, stderr)
	case "list", "ls":
		return runList(args[1:], stdout, stderr)
	case "sync":
		return runSync(args[1:], stdout, stderr)
	case "unsync":
		return runUnsync(args[1:], stdout, stderr)
	case "handoff", "memory":
		return runHandoff(args[1:], stdout, stderr)
	case "project", "proj":
		return runProject(args[1:], stdout, stderr)
	case "learn":
		return runLearn(args[1:], stdout, stderr)
	case "forget":
		return runForget(args[1:], stdout, stderr)
	case "replace":
		return runReplace(args[1:], stdout, stderr)
	case "pull":
		return runPull(args[1:], stdout, stderr)
	case "push":
		return runPush(args[1:], stdout, stderr)
	case "status":
		return runStatus(args[1:], stdout, stderr)
	case "validate":
		return runValidate(args[1:], stdout, stderr)
	case "compile":
		return runCompile(args[1:], stdout, stderr)
	case "mcp":
		return runMCP(args[1:], stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func runInit(args []string, stdout, stderr io.Writer) int {
	dir := "."
	var fromSource, branch string
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stdout, "Usage: relic init [dir] [--from <github-url | owner/repo[@branch] | local-path>] [--branch <branch>]")
			return 0
		case arg == "--from" || strings.HasPrefix(arg, "--from="):
			val, nextIdx, err := readFlagValue(args, i, "--from")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			fromSource = val
		case arg == "--branch" || arg == "-b" || strings.HasPrefix(arg, "--branch=") || strings.HasPrefix(arg, "-b="):
			name := flagBaseName(arg, "--branch", "-b")
			val, nextIdx, err := readFlagValue(args, i, name)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			branch = val
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	if len(positional) > 1 {
		fmt.Fprintln(stderr, "Usage: relic init [dir] [--from <github-url | owner/repo[@branch] | local-path>] [--branch <branch>]")
		return 2
	}
	if len(positional) == 1 {
		dir = positional[0]
	}

	var created []string
	var err error
	if fromSource != "" {
		_, brain, resolveErr := resolveBrain(fromSource, branch, false)
		if resolveErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", resolveErr)
			return 1
		}
		created, err = copyBrainBlueprint(brain.Dir, dir)
	} else {
		created, err = starter.CopyTo(dir)
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	absDir, _ := filepath.Abs(dir)
	if len(created) == 0 {
		fmt.Fprintf(stdout, "Brain already initialized at %s\n", absDir)
		return 0
	}

	fmt.Fprintf(stdout, "Initialized Relic brain at %s:\n", absDir)
	for _, rel := range created {
		fmt.Fprintf(stdout, "  + %s\n", rel)
	}
	fmt.Fprintf(stdout, "\nNext: relic use %s\n", absDir)
	return 0
}

func runUse(args []string, stdout, stderr io.Writer) int {
	var branch string
	var forceRefresh bool
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stdout, "Usage: relic use <github-url | owner/repo[@branch] | local-path> [--branch <branch>] [--refresh]")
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
		fmt.Fprintln(stderr, "Usage: relic use <github-url | owner/repo[@branch] | local-path> [--branch <branch>] [--refresh]")
		return 2
	}

	entry, brain, cloned, pulled, err := useSource(positional[0], branch, forceRefresh)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	action := "Activated"
	if entry.IsRemote {
		switch {
		case cloned:
			action = "Cloned and activated"
		case pulled:
			action = "Updated and activated"
		default:
			action = "Activated cached"
		}
	}
	fmt.Fprintf(stdout, "%s brain %q (%s)\n", action, entry.Name, entry.EffectiveBrainDir())
	fmt.Fprintf(stdout, "  Skills: %d | Style rules: %d\n", len(brain.Skills), style.CountRules(brain.StyleMD))
	printBudgetWarnings(stderr, brain.StyleMD)
	return 0
}

func runList(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && isHelpFlag(args[0]) {
		fmt.Fprintln(stdout, "Usage: relic list")
		return 0
	}
	if len(args) > 0 {
		fmt.Fprintln(stderr, "Usage: relic list")
		return 2
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if len(cfg.Brains) == 0 {
		fmt.Fprintln(stdout, "No brains registered. Run `relic use <github-url | local-path>` to add one.")
		return 0
	}

	names := make([]string, 0, len(cfg.Brains))
	for name := range cfg.Brains {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entry := cfg.Brains[name]
		marker := " "
		if name == cfg.ActiveBrain {
			marker = "*"
		}
		kind := "local"
		if entry.IsRemote {
			kind = "remote"
		}
		if entry.Branch != "" {
			fmt.Fprintf(stdout, "%s %s (%s, branch: %s) -> %s\n", marker, name, kind, entry.Branch, entry.EffectiveBrainDir())
		} else {
			fmt.Fprintf(stdout, "%s %s (%s) -> %s\n", marker, name, kind, entry.EffectiveBrainDir())
		}
	}
	return 0
}

type syncCLIOptions struct {
	syncOpts       syncer.Options
	sourceOverride string
	branch         string
	forceRefresh   bool
	jsonOutput     bool
	helpRequested  bool
}

type syncJSONOutput struct {
	Brain          string               `json:"brain"`
	Scope          syncer.Scope         `json:"scope"`
	Mode           string               `json:"mode"`
	InSync         bool                 `json:"in_sync"`
	SkillsSynced   int                  `json:"skills_synced"`
	Targets        []syncer.TargetState `json:"targets"`
	SkippedScripts []string             `json:"skipped_scripts,omitempty"`
	Exclude        *syncer.ExcludeState `json:"exclude,omitempty"`
	BudgetWarnings []string             `json:"budget_warnings,omitempty"`
}

func runSync(args []string, stdout, stderr io.Writer) int {
	parsed, err := parseSyncArgs(args)
	if parsed.helpRequested {
		fmt.Fprintln(stdout, "Usage: relic sync [--project | --global] [--agents claude,cursor,codex,antigravity] [--profile <name>] [--project-name <name>] [--no-project-memory] [--exclude] [--force] [--allow-scripts] [--dry-run] [--check] [--diff] [--json] [--source <url|path>] [--branch <branch>] [--refresh]")
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	opts := parsed.syncOpts
	entry, brain, err := resolveBrain(parsed.sourceOverride, parsed.branch, parsed.forceRefresh)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	res, err := syncer.Sync(brain, opts)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if parsed.jsonOutput {
		mode := "sync"
		if opts.Check {
			mode = "check"
		} else if opts.DryRun {
			mode = "dry_run"
		}
		payload := syncJSONOutput{
			Brain:          entry.Name,
			Scope:          opts.Scope,
			Mode:           mode,
			InSync:         res.InSync,
			SkillsSynced:   res.SkillsSynced,
			Targets:        res.Targets,
			SkippedScripts: res.SkippedScripts,
			Exclude:        res.Exclude,
			BudgetWarnings: style.CheckBudget(brain.StyleMD),
		}
		if err := writeJSON(stdout, payload); err != nil {
			fmt.Fprintf(stderr, "error: encode json: %v\n", err)
			return 1
		}
		if opts.Check && !res.InSync {
			return 1
		}
		return 0
	}

	if opts.Check {
		if res.InSync {
			fmt.Fprintf(stdout, "In sync for brain %q (%d skill(s), scope: %s)\n", entry.Name, res.SkillsSynced, opts.Scope)
		} else {
			fmt.Fprintf(stdout, "Drift detected for brain %q (%d skill(s), scope: %s):\n", entry.Name, res.SkillsSynced, opts.Scope)
		}
		for _, t := range res.Targets {
			if res.InSync || t.Status != syncer.StatusUpToDate {
				fmt.Fprintf(stdout, "  - [%s] %s%s\n", t.Status, t.Path, formatTargetDetail(t))
			}
		}
		if res.Exclude != nil && (res.InSync || res.Exclude.Status != syncer.StatusUpToDate) {
			fmt.Fprintf(stdout, "  - [%s] %s (%d exclude path(s))\n", res.Exclude.Status, res.Exclude.Path, len(res.Exclude.Entries))
		}
		if opts.Diff {
			printSyncDiffs(stdout, res)
		}
		if len(res.SkippedScripts) > 0 {
			fmt.Fprintln(stderr, "warning: skipped script/executable file(s) (pass --allow-scripts to copy):")
			for _, s := range res.SkippedScripts {
				fmt.Fprintf(stderr, "  - %s\n", s)
			}
		}
		printBudgetWarnings(stderr, brain.StyleMD)
		if !res.InSync {
			return 1
		}
		return 0
	}

	if res.DryRun {
		fmt.Fprintf(stdout, "Dry-run sync plan for brain %q (%d skill(s), scope: %s):\n", entry.Name, res.SkillsSynced, opts.Scope)
	} else {
		fmt.Fprintf(stdout, "Synced brain %q (%d skill(s), scope: %s)\n", entry.Name, res.SkillsSynced, opts.Scope)
	}
	for _, f := range res.InstructionFiles {
		fmt.Fprintf(stdout, "  - %s\n", f)
	}
	for _, d := range res.SkillDirs {
		fmt.Fprintf(stdout, "  - %s\n", d)
	}
	if len(res.SkippedSkills) > 0 {
		fmt.Fprintln(stderr, "warning: skipped existing skill directorie(s) not managed by Relic:")
		for _, s := range res.SkippedSkills {
			fmt.Fprintf(stderr, "  - %s\n", s)
		}
	}
	if len(res.SkippedScripts) > 0 {
		fmt.Fprintln(stderr, "warning: skipped script/executable file(s) (pass --allow-scripts to copy):")
		for _, s := range res.SkippedScripts {
			fmt.Fprintf(stderr, "  - %s\n", s)
		}
	}
	if res.ExcludeFile != "" && len(res.ExcludeEntries) > 0 {
		if res.DryRun {
			fmt.Fprintf(stdout, "Would exclude %d path(s) in %s\n", len(res.ExcludeEntries), res.ExcludeFile)
		} else {
			fmt.Fprintf(stdout, "Excluded %d path(s) in %s\n", len(res.ExcludeEntries), res.ExcludeFile)
		}
	}
	if opts.Diff && res.DryRun {
		printSyncDiffs(stdout, res)
	}
	printBudgetWarnings(stderr, brain.StyleMD)
	return 0
}

func formatTargetDetail(t syncer.TargetState) string {
	var parts []string
	if t.Reason != "" {
		parts = append(parts, t.Reason)
	}
	if len(t.MissingFiles) > 0 {
		parts = append(parts, fmt.Sprintf("missing: %s", strings.Join(t.MissingFiles, ", ")))
	}
	if len(t.ModifiedFiles) > 0 {
		parts = append(parts, fmt.Sprintf("modified: %s", strings.Join(t.ModifiedFiles, ", ")))
	}
	if len(t.ExtraFiles) > 0 {
		parts = append(parts, fmt.Sprintf("extra: %s", strings.Join(t.ExtraFiles, ", ")))
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, "; ") + ")"
}

func printSyncDiffs(w io.Writer, res *syncer.Result) {
	for _, t := range res.Targets {
		if t.Diff != "" {
			fmt.Fprint(w, "\n"+t.Diff)
		}
		for _, fd := range t.FileDiffs {
			if fd.Diff != "" {
				fmt.Fprint(w, "\n"+fd.Diff)
			}
		}
	}
	if res.Exclude != nil && res.Exclude.Diff != "" {
		fmt.Fprint(w, "\n"+res.Exclude.Diff)
	}
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func runUnsync(args []string, stdout, stderr io.Writer) int {
	opts := syncer.Options{
		Scope:  syncer.ScopeProject,
		Agents: syncer.DefaultAgents,
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stdout, "Usage: relic unsync [--project | --global] [--agents claude,cursor,codex,antigravity] [--dry-run]")
			return 0
		case arg == "--project":
			opts.Scope = syncer.ScopeProject
		case arg == "--global" || arg == "-g":
			opts.Scope = syncer.ScopeGlobal
		case arg == "--dry-run":
			opts.DryRun = true
		case arg == "--agents" || strings.HasPrefix(arg, "--agents="):
			val, nextIdx, err := readFlagValue(args, i, "--agents")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			parsed, err := syncer.ParseAgents(val)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			opts.Agents = parsed
		default:
			fmt.Fprintf(stderr, "error: unexpected argument %q\n", arg)
			return 2
		}
	}

	res, err := syncer.Unsync(opts)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	total := len(res.RemovedFiles) + len(res.CleanedFiles) + len(res.RemovedDirs)
	if total == 0 && !res.ExcludeCleaned && len(res.SkippedDirs) == 0 && len(res.SkippedFiles) == 0 {
		fmt.Fprintln(stdout, "No Relic-managed files or skills found to remove.")
		return 0
	}

	removeVerb, cleanVerb := "removed", "cleaned"
	if res.DryRun {
		removeVerb, cleanVerb = "remove", "clean"
		fmt.Fprintf(stdout, "Dry-run unsync plan (scope: %s):\n", opts.Scope)
	} else {
		fmt.Fprintf(stdout, "Unsynced Relic (scope: %s):\n", opts.Scope)
	}
	for _, f := range res.RemovedFiles {
		fmt.Fprintf(stdout, "  - %s %s\n", removeVerb, f)
	}
	for _, f := range res.CleanedFiles {
		fmt.Fprintf(stdout, "  - %s %s\n", cleanVerb, f)
	}
	for _, d := range res.RemovedDirs {
		fmt.Fprintf(stdout, "  - %s %s\n", removeVerb, d)
	}
	if len(res.SkippedFiles) > 0 {
		fmt.Fprintln(stderr, "warning: preserved modified instruction file(s):")
		for _, f := range res.SkippedFiles {
			fmt.Fprintf(stderr, "  - %s\n", f)
		}
	}
	if len(res.SkippedDirs) > 0 {
		fmt.Fprintln(stderr, "warning: preserved unmanaged skill directorie(s):")
		for _, d := range res.SkippedDirs {
			fmt.Fprintf(stderr, "  - %s\n", d)
		}
	}
	if res.ExcludeCleaned {
		fmt.Fprintf(stdout, "  - %s Relic entries from .git/info/exclude\n", cleanVerb)
	}
	return 0
}

func parseSyncArgs(args []string) (syncCLIOptions, error) {
	parsed := syncCLIOptions{
		syncOpts: syncer.Options{
			Scope:  syncer.ScopeProject,
			Agents: syncer.DefaultAgents,
		},
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			parsed.helpRequested = true
			return parsed, nil
		case arg == "--project":
			parsed.syncOpts.Scope = syncer.ScopeProject
		case arg == "--global" || arg == "-g":
			parsed.syncOpts.Scope = syncer.ScopeGlobal
		case arg == "--exclude":
			parsed.syncOpts.Exclude = true
		case arg == "--force":
			parsed.syncOpts.Force = true
		case arg == "--allow-scripts":
			parsed.syncOpts.AllowScripts = true
		case arg == "--dry-run":
			parsed.syncOpts.DryRun = true
		case arg == "--check":
			parsed.syncOpts.Check = true
		case arg == "--diff":
			parsed.syncOpts.Diff = true
		case arg == "--json":
			parsed.jsonOutput = true
		case arg == "--no-project-memory":
			parsed.syncOpts.NoProjectMemory = true
		case arg == "--refresh":
			parsed.forceRefresh = true
		case arg == "--project-name" || strings.HasPrefix(arg, "--project-name="):
			val, nextIdx, err := readFlagValue(args, i, "--project-name")
			if err != nil {
				return parsed, err
			}
			i = nextIdx
			parsed.syncOpts.ProjectName = val
		case arg == "--agents" || strings.HasPrefix(arg, "--agents="):
			val, nextIdx, err := readFlagValue(args, i, "--agents")
			if err != nil {
				return parsed, err
			}
			i = nextIdx
			agents, err := syncer.ParseAgents(val)
			if err != nil {
				return parsed, err
			}
			parsed.syncOpts.Agents = agents
		case arg == "--profile" || strings.HasPrefix(arg, "--profile="):
			val, nextIdx, err := readFlagValue(args, i, "--profile")
			if err != nil {
				return parsed, err
			}
			i = nextIdx
			parsed.syncOpts.Profile = val
		case arg == "--source" || strings.HasPrefix(arg, "--source="):
			val, nextIdx, err := readFlagValue(args, i, "--source")
			if err != nil {
				return parsed, err
			}
			i = nextIdx
			parsed.sourceOverride = val
		case arg == "--branch" || arg == "-b" || strings.HasPrefix(arg, "--branch=") || strings.HasPrefix(arg, "-b="):
			name := flagBaseName(arg, "--branch", "-b")
			val, nextIdx, err := readFlagValue(args, i, name)
			if err != nil {
				return parsed, err
			}
			i = nextIdx
			parsed.branch = val
		default:
			return parsed, fmt.Errorf("unexpected argument %q", arg)
		}
	}

	return parsed, nil
}

func runLearn(args []string, stdout, stderr io.Writer) int {
	section := "General"
	var ruleParts []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stdout, `Usage: relic learn [--section <name>] "<rule>"`)
			return 0
		case arg == "--section" || arg == "-s" || strings.HasPrefix(arg, "--section=") || strings.HasPrefix(arg, "-s="):
			name := flagBaseName(arg, "--section", "-s")
			val, nextIdx, err := readFlagValue(args, i, name)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			section = val
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			ruleParts = append(ruleParts, arg)
		}
	}

	rule := strings.TrimSpace(strings.Join(ruleParts, " "))
	if rule == "" {
		fmt.Fprintln(stderr, `Usage: relic learn [--section <name>] "<rule>"`)
		return 2
	}

	entry, brain, err := resolveBrain("", "", false)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	added, err := style.AppendRule(brain.StylePath, section, rule)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if !added {
		fmt.Fprintf(stdout, "Rule already present in %s\n", brain.StylePath)
		return 0
	}

	commitStyleChange(entry, brain, "style: "+rule, fmt.Sprintf("Saved rule to %s under %q", brain.StylePath, section), stdout, stderr)
	if updated, readErr := os.ReadFile(brain.StylePath); readErr == nil {
		printBudgetWarnings(stderr, string(updated))
	}
	return 0
}

func runForget(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && isHelpFlag(args[0]) {
		fmt.Fprintln(stdout, `Usage: relic forget "<rule-or-match>"`)
		return 0
	}
	query := strings.TrimSpace(strings.Join(args, " "))
	if query == "" {
		fmt.Fprintln(stderr, `Usage: relic forget "<rule-or-match>"`)
		return 2
	}

	entry, brain, err := resolveBrain("", "", false)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	removed, err := style.ForgetRule(brain.StylePath, query)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	commitStyleChange(entry, brain, "style: remove "+removed, fmt.Sprintf("Removed rule %q from %s", removed, brain.StylePath), stdout, stderr)
	return 0
}

func runReplace(args []string, stdout, stderr io.Writer) int {
	var section string
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stdout, `Usage: relic replace [--section <name>] "<old-match>" "<new-rule>"`)
			return 0
		case arg == "--section" || arg == "-s" || strings.HasPrefix(arg, "--section=") || strings.HasPrefix(arg, "-s="):
			name := flagBaseName(arg, "--section", "-s")
			val, nextIdx, err := readFlagValue(args, i, name)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			section = val
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	if len(positional) != 2 {
		fmt.Fprintln(stderr, `Usage: relic replace [--section <name>] "<old-match>" "<new-rule>"`)
		return 2
	}

	entry, brain, err := resolveBrain("", "", false)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	oldText, err := style.ReplaceRule(brain.StylePath, positional[0], positional[1], section)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	commitStyleChange(entry, brain, "style: update "+positional[1], fmt.Sprintf("Replaced %q with %q in %s", oldText, positional[1], brain.StylePath), stdout, stderr)
	if updated, readErr := os.ReadFile(brain.StylePath); readErr == nil {
		printBudgetWarnings(stderr, string(updated))
	}
	return 0
}

func commitStyleChange(entry *config.BrainEntry, brain *skill.Brain, commitMsg, summary string, stdout, stderr io.Writer) {
	relStyle := relativeStylePath(entry.LocalPath, brain.StylePath)

	committed, commitErr := gitops.CommitFile(entry.LocalPath, relStyle, commitMsg)
	if commitErr != nil {
		fmt.Fprintf(stderr, "warning: %s, but git commit failed: %v\n", summary, commitErr)
		return
	}

	if committed {
		fmt.Fprintf(stdout, "%s and committed locally.\n", summary)
	} else {
		fmt.Fprintf(stdout, "%s.\n", summary)
	}
	if entry.IsRemote {
		fmt.Fprintf(stdout, "Note: %q is a cached clone of %s; use your own clone via `relic use <local-path>` if you want to push.\n", entry.Name, entry.Source)
	} else if gitops.IsGitRepo(entry.LocalPath) {
		fmt.Fprintln(stdout, "Run `relic push` when ready to push to GitHub.")
	}
}

func printBudgetWarnings(w io.Writer, styleMD string) {
	for _, warning := range style.CheckBudget(styleMD) {
		fmt.Fprintf(w, "warning: %s\n", warning)
	}
}

func runPull(args []string, stdout, stderr io.Writer) int {
	dryRun := false
	for _, arg := range args {
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stdout, "Usage: relic pull [--dry-run]")
			return 0
		case arg == "--dry-run":
			dryRun = true
		default:
			fmt.Fprintln(stderr, "Usage: relic pull [--dry-run]")
			return 2
		}
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	entry, err := config.ActiveEntry(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	res, err := gitops.PullWithSummary(entry.LocalPath, dryRun)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if res.BeforeSHA == res.AfterSHA {
		fmt.Fprintf(stdout, "Already up to date at %s (%q).\n", res.BeforeSHA, entry.Name)
		return 0
	}

	if dryRun {
		fmt.Fprintf(stdout, "Incoming updates for %q (%s..%s, dry-run):\n", entry.Name, res.BeforeSHA, res.AfterSHA)
	} else {
		fmt.Fprintf(stdout, "Updated %q (%s..%s):\n", entry.Name, res.BeforeSHA, res.AfterSHA)
	}
	if res.Commits != "" {
		fmt.Fprintln(stdout, res.Commits)
	}
	if res.DiffStat != "" {
		fmt.Fprintln(stdout, res.DiffStat)
	}
	if dryRun {
		fmt.Fprintln(stdout, "Run `relic pull` to apply these updates.")
		return 0
	}

	entry.LastPulledAt = time.Now().UTC()
	brainDir, err := config.ResolveBrainSubdir(entry.LocalPath, entry.Subpath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	entry.BrainDir = brainDir
	cfg.Brains[entry.Name] = *entry
	if saveErr := config.Save(cfg); saveErr != nil {
		fmt.Fprintf(stderr, "error: save config: %v\n", saveErr)
		return 1
	}

	brain, err := loadAndValidateBrain(brainDir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Active brain validated (%d skill(s), %d style rule(s))\n", len(brain.Skills), style.CountRules(brain.StyleMD))
	printBudgetWarnings(stderr, brain.StyleMD)
	return 0
}

func runPush(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && isHelpFlag(args[0]) {
		fmt.Fprintln(stdout, "Usage: relic push")
		return 0
	}
	if len(args) > 0 {
		fmt.Fprintln(stderr, "Usage: relic push")
		return 2
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	entry, err := config.ActiveEntry(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if !gitops.IsGitRepo(entry.LocalPath) {
		fmt.Fprintf(stderr, "error: %s is not a git repository\n", entry.LocalPath)
		return 1
	}
	if err := gitops.Push(entry.LocalPath); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Pushed %q to remote.\n", entry.Name)
	return 0
}

type statusSkillJSON struct {
	Name     string   `json:"name"`
	Profiles []string `json:"profiles,omitempty"`
}

type statusDriftSummary struct {
	TargetDir string               `json:"target_dir"`
	InSync    bool                 `json:"in_sync"`
	UpToDate  int                  `json:"up_to_date"`
	Missing   int                  `json:"missing"`
	Modified  int                  `json:"modified"`
	Skipped   int                  `json:"skipped"`
	Targets   []syncer.TargetState `json:"targets"`
	Exclude   *syncer.ExcludeState `json:"exclude,omitempty"`
}

type statusJSONOutput struct {
	Brain          string              `json:"brain"`
	Source         string              `json:"source"`
	LocalPath      string              `json:"local_path"`
	BrainDir       string              `json:"brain_dir"`
	Branch         string              `json:"branch,omitempty"`
	GitOrigin      string              `json:"git_origin,omitempty"`
	CommitSHA      string              `json:"commit_sha,omitempty"`
	IsRemote       bool                `json:"is_remote"`
	LastPulledAt   string              `json:"last_pulled_at,omitempty"`
	StylePath      string              `json:"style_path"`
	StyleRules     int                 `json:"style_rules"`
	BudgetWarnings []string            `json:"budget_warnings,omitempty"`
	Skills         []statusSkillJSON   `json:"skills"`
	Projects       []string            `json:"projects"`
	ProjectDrift   *statusDriftSummary `json:"project_drift,omitempty"`
}

func runStatus(args []string, stdout, stderr io.Writer) int {
	jsonOutput := false
	for _, arg := range args {
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stdout, "Usage: relic status [--json]")
			return 0
		case arg == "--json":
			jsonOutput = true
		default:
			fmt.Fprintln(stderr, "Usage: relic status [--json]")
			return 2
		}
	}

	entry, brain, err := resolveBrain("", "", false)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	branch := entry.Branch
	if branch == "" {
		branch = gitops.CurrentBranch(entry.LocalPath)
	}
	origin := gitops.OriginURL(entry.LocalPath)
	head := gitops.HeadCommit(entry.LocalPath)

	if jsonOutput {
		skills := make([]statusSkillJSON, 0, len(brain.Skills))
		for _, s := range brain.Skills {
			skills = append(skills, statusSkillJSON{
				Name:     s.Name,
				Profiles: s.Profiles,
			})
		}
		projects := brain.ProjectNames
		if projects == nil {
			projects = []string{}
		}
		payload := statusJSONOutput{
			Brain:          entry.Name,
			Source:         entry.Source,
			LocalPath:      entry.LocalPath,
			BrainDir:       entry.EffectiveBrainDir(),
			Branch:         branch,
			GitOrigin:      origin,
			CommitSHA:      head,
			IsRemote:       entry.IsRemote,
			StylePath:      brain.StylePath,
			StyleRules:     style.CountRules(brain.StyleMD),
			BudgetWarnings: style.CheckBudget(brain.StyleMD),
			Skills:         skills,
			Projects:       projects,
			ProjectDrift:   buildProjectDriftSummary(brain),
		}
		if entry.IsRemote && !entry.LastPulledAt.IsZero() {
			payload.LastPulledAt = entry.LastPulledAt.Format(time.RFC3339)
		}
		if err := writeJSON(stdout, payload); err != nil {
			fmt.Fprintf(stderr, "error: encode json: %v\n", err)
			return 1
		}
		return 0
	}

	fmt.Fprintf(stdout, "Active brain: %s\n", entry.Name)
	fmt.Fprintf(stdout, "Source:       %s\n", entry.Source)
	fmt.Fprintf(stdout, "Local path:   %s\n", entry.LocalPath)
	if entry.EffectiveBrainDir() != entry.LocalPath {
		fmt.Fprintf(stdout, "Brain dir:    %s\n", entry.EffectiveBrainDir())
	}
	if branch != "" {
		fmt.Fprintf(stdout, "Branch:       %s\n", branch)
	}
	if origin != "" {
		fmt.Fprintf(stdout, "Git origin:   %s\n", origin)
	}
	if head != "" {
		fmt.Fprintf(stdout, "Pinned at:    %s\n", head)
	}
	if entry.IsRemote && !entry.LastPulledAt.IsZero() {
		fmt.Fprintf(stdout, "Last pulled:  %s (manual refresh only via `relic pull`)\n", entry.LastPulledAt.Format(time.RFC3339))
	}
	fmt.Fprintf(stdout, "Style rules:  %d (%s)\n", style.CountRules(brain.StyleMD), brain.StylePath)
	printBudgetWarnings(stdout, brain.StyleMD)
	fmt.Fprintf(stdout, "Skills (%d):\n", len(brain.Skills))
	for _, s := range brain.Skills {
		if len(s.Profiles) > 0 {
			fmt.Fprintf(stdout, "  - %s [%s]\n", s.Name, strings.Join(s.Profiles, ", "))
		} else {
			fmt.Fprintf(stdout, "  - %s\n", s.Name)
		}
	}
	if len(brain.ProjectNames) > 0 {
		fmt.Fprintf(stdout, "Projects (%d):\n", len(brain.ProjectNames))
		for _, p := range brain.ProjectNames {
			fmt.Fprintf(stdout, "  - %s\n", p)
		}
	}
	return 0
}

func buildProjectDriftSummary(brain *skill.Brain) *statusDriftSummary {
	cwd, err := os.Getwd()
	if err != nil {
		return nil
	}
	absDir, err := filepath.Abs(cwd)
	if err != nil {
		return nil
	}
	targetDir := filepath.Clean(absDir)
	syncState, err := config.LoadSyncState()
	if err != nil {
		return nil
	}
	record, ok := syncState.Targets["project:"+targetDir]
	if !ok {
		return nil
	}

	agents := inferProjectAgents(record)
	res, err := syncer.Sync(brain, syncer.Options{
		Scope:     syncer.ScopeProject,
		TargetDir: targetDir,
		Agents:    agents,
		Exclude:   record.Excluded,
		Check:     true,
	})
	if err != nil {
		return nil
	}

	summary := &statusDriftSummary{
		TargetDir: targetDir,
		InSync:    res.InSync,
		Targets:   res.Targets,
		Exclude:   res.Exclude,
	}
	for _, t := range res.Targets {
		switch t.Status {
		case syncer.StatusUpToDate:
			summary.UpToDate++
		case syncer.StatusMissing:
			summary.Missing++
		case syncer.StatusModified:
			summary.Modified++
		case syncer.StatusSkipped:
			summary.Skipped++
		}
	}
	return summary
}

func inferProjectAgents(record config.SyncRecord) []syncer.Agent {
	var hasClaude, hasCursor, hasCodex bool
	for _, f := range record.InstructionFiles {
		slash := filepath.ToSlash(f)
		switch {
		case strings.HasSuffix(slash, "/CLAUDE.md") || slash == "CLAUDE.md":
			hasClaude = true
		case strings.HasSuffix(slash, "/.cursor/rules/relic.mdc") || slash == ".cursor/rules/relic.mdc":
			hasCursor = true
		case strings.HasSuffix(slash, "/AGENTS.md") || slash == "AGENTS.md":
			hasCodex = true
		}
	}
	for _, d := range record.SkillDirs {
		slash := filepath.ToSlash(d)
		switch {
		case strings.Contains(slash, "/.claude/skills/") || strings.HasPrefix(slash, ".claude/skills/"):
			hasClaude = true
		case strings.Contains(slash, "/.cursor/skills/") || strings.HasPrefix(slash, ".cursor/skills/"):
			hasCursor = true
		case strings.Contains(slash, "/.agents/skills/") || strings.HasPrefix(slash, ".agents/skills/"):
			hasCodex = true
		}
	}
	var agents []syncer.Agent
	if hasClaude {
		agents = append(agents, syncer.AgentClaude)
	}
	if hasCursor {
		agents = append(agents, syncer.AgentCursor)
	}
	if hasCodex {
		agents = append(agents, syncer.AgentCodex)
	}
	if len(agents) == 0 {
		return syncer.DefaultAgents
	}
	return agents
}

func runValidate(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && isHelpFlag(args[0]) {
		fmt.Fprintln(stdout, "Usage: relic validate [dir]")
		return 0
	}
	if len(args) > 1 {
		fmt.Fprintln(stderr, "Usage: relic validate [dir]")
		return 2
	}

	var dir string
	if len(args) == 1 {
		resolved, err := config.ResolveBrainSubdir(args[0], "")
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		dir = resolved
	} else {
		entry, _, err := resolveBrain("", "", false)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		dir = entry.EffectiveBrainDir()
	}

	brain, valErrs, err := skill.ValidateBrainDir(dir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if len(valErrs) > 0 {
		fmt.Fprintf(stderr, "Validation failed for %s (%d error(s)):\n", dir, len(valErrs))
		for _, ve := range valErrs {
			fmt.Fprintf(stderr, "  - %s\n", ve.Error())
		}
		return 1
	}

	fmt.Fprintf(stdout, "Valid brain: %s (%d skill(s), %d style rule(s), %d project(s))\n", brain.Dir, len(brain.Skills), style.CountRules(brain.StyleMD), len(brain.ProjectNames))
	printBudgetWarnings(stderr, brain.StyleMD)
	return 0
}

func runCompile(args []string, stdout, stderr io.Writer) int {
	dir, outDir, helpRequested, err := parseCompileArgs(args)
	if helpRequested {
		fmt.Fprintln(stdout, "Usage: relic compile [dir] [--out <out-dir>]")
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\nUsage: relic compile [dir] [--out <out-dir>]\n", err)
		return 2
	}

	if dir == "" {
		entry, _, err := resolveBrain("", "", false)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		dir = entry.EffectiveBrainDir()
	} else {
		resolved, err := config.ResolveBrainSubdir(dir, "")
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		dir = resolved
	}

	res, err := compiler.Compile(dir, outDir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Compiled %s -> %s\n", res.Brain.Dir, res.OutDir)
	fmt.Fprintf(stdout, "  - %s\n", res.BrainFull)
	fmt.Fprintf(stdout, "  - %s\n", res.LLMsTxt)
	profiles := make([]string, 0, len(res.ProfileFiles))
	for profile := range res.ProfileFiles {
		profiles = append(profiles, profile)
	}
	sort.Strings(profiles)
	for _, profile := range profiles {
		fmt.Fprintf(stdout, "  - %s (%s)\n", res.ProfileFiles[profile], profile)
	}
	projects := make([]string, 0, len(res.ProjectFiles))
	for slug := range res.ProjectFiles {
		projects = append(projects, slug)
	}
	sort.Strings(projects)
	for _, slug := range projects {
		fmt.Fprintf(stdout, "  - %s (project: %s)\n", res.ProjectFiles[slug], slug)
	}
	return 0
}

func parseCompileArgs(args []string) (dir, outDir string, help bool, err error) {
	outDir = "dist"
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			return "", "", true, nil
		case arg == "--out" || arg == "-o" || strings.HasPrefix(arg, "--out=") || strings.HasPrefix(arg, "-o="):
			name := flagBaseName(arg, "--out", "-o")
			val, nextIdx, flagErr := readFlagValue(args, i, name)
			if flagErr != nil {
				return "", "", false, flagErr
			}
			i = nextIdx
			outDir = val
		case strings.HasPrefix(arg, "-"):
			return "", "", false, fmt.Errorf("unknown flag %q", arg)
		default:
			positional = append(positional, arg)
		}
	}

	if len(positional) > 1 {
		return "", "", false, fmt.Errorf("unexpected extra argument %q", positional[1])
	}
	if strings.TrimSpace(outDir) == "" {
		return "", "", false, fmt.Errorf("output directory cannot be empty")
	}
	if len(positional) == 1 {
		dir = positional[0]
	}

	return dir, outDir, false, nil
}

func flagBaseName(arg, longName, shortName string) string {
	if arg == shortName || strings.HasPrefix(arg, shortName+"=") {
		return shortName
	}
	return longName
}

func readFlagValue(args []string, idx int, flagName string) (string, int, error) {
	arg := args[idx]
	prefix := flagName + "="
	if strings.HasPrefix(arg, prefix) {
		val := strings.TrimPrefix(arg, prefix)
		if strings.TrimSpace(val) == "" {
			return "", idx, fmt.Errorf("flag %s requires a non-empty value", prefix)
		}
		return val, idx, nil
	}
	if idx+1 >= len(args) {
		return "", idx, fmt.Errorf("flag %s requires a value", flagName)
	}
	val := args[idx+1]
	if strings.TrimSpace(val) == "" {
		return "", idx + 1, fmt.Errorf("flag %s requires a non-empty value", flagName)
	}
	return val, idx + 1, nil
}

func isHelpFlag(arg string) bool {
	return arg == "-h" || arg == "--help"
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "relic — Git-first personal AI engineering brain & skill manager")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  relic init [dir] [--from <github-url | owner/repo[@branch] | local-path>] [--branch <branch>]")
	fmt.Fprintln(w, "  relic use <github-url | owner/repo[@branch] | local-path> [--branch <branch>] [--refresh]")
	fmt.Fprintln(w, "  relic list")
	fmt.Fprintln(w, "  relic sync [--project | --global] [--agents claude,cursor,codex,antigravity] [--profile <name>] [--project-name <name>] [--no-project-memory] [--exclude] [--force] [--allow-scripts] [--dry-run] [--check] [--diff] [--json] [--source <url|path>] [--branch <branch>] [--refresh]")
	fmt.Fprintln(w, "  relic unsync [--project | --global] [--agents claude,cursor,codex,antigravity] [--dry-run]")
	fmt.Fprintln(w, "  relic handoff [show | save | note | clear | path] [flags]")
	fmt.Fprintln(w, "  relic project [list | init | show | path | status | note | decide | plan | style | export] [flags]")
	fmt.Fprintln(w, `  relic learn [--section <name>] "<rule>"`)
	fmt.Fprintln(w, `  relic forget "<rule-or-match>"`)
	fmt.Fprintln(w, `  relic replace [--section <name>] "<old-match>" "<new-rule>"`)
	fmt.Fprintln(w, "  relic pull [--dry-run] | push | status [--json]")
	fmt.Fprintln(w, "  relic validate [dir]")
	fmt.Fprintln(w, "  relic compile [dir] [--out <out-dir>]")
	fmt.Fprintln(w, "  relic mcp [--source <github-url | owner/repo[@branch] | local-path>] [--branch <branch>] [--allow-writes]")
	fmt.Fprintln(w, "  relic version")
}
