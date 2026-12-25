package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/NCG77/relic/engine/internal/compiler"
	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/skill"
	"github.com/NCG77/relic/engine/internal/style"
	"github.com/NCG77/relic/engine/internal/syncer"
)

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
	case "init":
		return runInit(args[1:], stdout, stderr)
	case "use":
		return runUse(args[1:], stdout, stderr)
	case "sync":
		return runSync(args[1:], stdout, stderr)
	case "learn":
		return runLearn(args[1:], stdout, stderr)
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
	if len(args) == 1 && isHelpFlag(args[0]) {
		fmt.Fprintln(stdout, "Usage: relic init [dir]")
		return 0
	}
	if len(args) > 1 {
		fmt.Fprintln(stderr, "Usage: relic init [dir]")
		return 2
	}

	dir := "."
	if len(args) == 1 {
		dir = args[0]
	}

	created, err := scaffoldBrain(dir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	absDir, _ := filepath.Abs(dir)
	if len(created) == 0 {
		fmt.Fprintf(stdout, "Brain already initialized at %s\n", absDir)
		return 0
	}

	sort.Strings(created)
	fmt.Fprintf(stdout, "Initialized Relic brain at %s:\n", absDir)
	for _, rel := range created {
		fmt.Fprintf(stdout, "  + %s\n", rel)
	}
	fmt.Fprintf(stdout, "\nNext: relic use %s\n", absDir)
	return 0
}

func runUse(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && isHelpFlag(args[0]) {
		fmt.Fprintln(stdout, "Usage: relic use <github-url | owner/repo | local-path>")
		return 0
	}
	if len(args) != 1 {
		fmt.Fprintln(stderr, "Usage: relic use <github-url | owner/repo | local-path>")
		return 2
	}

	entry, brain, cloned, err := useSource(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	action := "Activated"
	if entry.IsRemote {
		if cloned {
			action = "Cloned and activated"
		} else {
			action = "Updated and activated"
		}
	}
	fmt.Fprintf(stdout, "%s brain %q (%s)\n", action, entry.Name, entry.LocalPath)
	fmt.Fprintf(stdout, "  Skills: %d | Style rules: %d\n", len(brain.Skills), style.CountRules(brain.StyleMD))
	return 0
}

func runSync(args []string, stdout, stderr io.Writer) int {
	opts, sourceOverride, helpRequested, err := parseSyncArgs(args)
	if helpRequested {
		fmt.Fprintln(stdout, "Usage: relic sync [--project | --global] [--agents claude,cursor,codex,antigravity] [--profile <name>] [--source <url|path>]")
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	entry, brain, err := resolveBrain(sourceOverride)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	res, err := syncer.Sync(brain, opts)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Synced brain %q (%d skill(s), scope: %s)\n", entry.Name, res.SkillsSynced, opts.Scope)
	for _, f := range res.InstructionFiles {
		fmt.Fprintf(stdout, "  - %s\n", f)
	}
	for _, d := range res.SkillDirs {
		fmt.Fprintf(stdout, "  - %s\n", d)
	}
	return 0
}

func parseSyncArgs(args []string) (syncer.Options, string, bool, error) {
	opts := syncer.Options{
		Scope:  syncer.ScopeProject,
		Agents: syncer.DefaultAgents,
	}
	var sourceOverride string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			return opts, "", true, nil
		case arg == "--project":
			opts.Scope = syncer.ScopeProject
		case arg == "--global" || arg == "-g":
			opts.Scope = syncer.ScopeGlobal
		case arg == "--agents" || strings.HasPrefix(arg, "--agents="):
			val, nextIdx, err := readFlagValue(args, i, "--agents")
			if err != nil {
				return opts, "", false, err
			}
			i = nextIdx
			parsed, err := syncer.ParseAgents(val)
			if err != nil {
				return opts, "", false, err
			}
			opts.Agents = parsed
		case arg == "--profile" || strings.HasPrefix(arg, "--profile="):
			val, nextIdx, err := readFlagValue(args, i, "--profile")
			if err != nil {
				return opts, "", false, err
			}
			i = nextIdx
			opts.Profile = val
		case arg == "--source" || strings.HasPrefix(arg, "--source="):
			val, nextIdx, err := readFlagValue(args, i, "--source")
			if err != nil {
				return opts, "", false, err
			}
			i = nextIdx
			sourceOverride = val
		default:
			return opts, "", false, fmt.Errorf("unexpected argument %q", arg)
		}
	}

	return opts, sourceOverride, false, nil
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
			name := "--section"
			if strings.HasPrefix(arg, "-s") {
				name = "-s"
			}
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

	entry, brain, err := resolveBrain("")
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

	committed, commitErr := gitops.CommitFile(entry.LocalPath, "STYLE.md", "style: "+rule)
	if commitErr != nil {
		fmt.Fprintf(stderr, "warning: updated %s, but git commit failed: %v\n", brain.StylePath, commitErr)
		return 0
	}

	if committed {
		fmt.Fprintf(stdout, "Saved rule to %s under %q and committed locally.\n", brain.StylePath, section)
	} else {
		fmt.Fprintf(stdout, "Saved rule to %s under %q.\n", brain.StylePath, section)
	}
	if entry.IsRemote {
		fmt.Fprintf(stdout, "Note: %q is a cached clone of %s; fork/clone it locally if you want to push changes.\n", entry.Name, entry.Source)
	} else if gitops.IsGitRepo(entry.LocalPath) {
		fmt.Fprintln(stdout, "Run `relic push` when ready to push to GitHub.")
	}
	return 0
}

func runPull(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && isHelpFlag(args[0]) {
		fmt.Fprintln(stdout, "Usage: relic pull")
		return 0
	}
	if len(args) > 0 {
		fmt.Fprintln(stderr, "Usage: relic pull")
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

	if err := gitops.Pull(entry.LocalPath); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	brain, err := loadAndValidateBrain(entry.LocalPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Pulled latest brain %q (%d skill(s), %d style rule(s))\n", entry.Name, len(brain.Skills), style.CountRules(brain.StyleMD))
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

func runStatus(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && isHelpFlag(args[0]) {
		fmt.Fprintln(stdout, "Usage: relic status")
		return 0
	}
	if len(args) > 0 {
		fmt.Fprintln(stderr, "Usage: relic status")
		return 2
	}

	entry, brain, err := resolveBrain("")
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Active brain: %s\n", entry.Name)
	fmt.Fprintf(stdout, "Source:       %s\n", entry.Source)
	fmt.Fprintf(stdout, "Local path:   %s\n", entry.LocalPath)
	if origin := gitops.OriginURL(entry.LocalPath); origin != "" {
		fmt.Fprintf(stdout, "Git origin:   %s\n", origin)
	}
	fmt.Fprintf(stdout, "Style rules:  %d (%s)\n", style.CountRules(brain.StyleMD), brain.StylePath)
	fmt.Fprintf(stdout, "Skills (%d):\n", len(brain.Skills))
	for _, s := range brain.Skills {
		if len(s.Profiles) > 0 {
			fmt.Fprintf(stdout, "  - %s [%s]\n", s.Name, strings.Join(s.Profiles, ", "))
		} else {
			fmt.Fprintf(stdout, "  - %s\n", s.Name)
		}
	}
	return 0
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
		dir = args[0]
	} else {
		entry, _, err := resolveBrain("")
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		dir = entry.LocalPath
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

	fmt.Fprintf(stdout, "Valid brain: %s (%d skill(s), %d style rule(s))\n", brain.Dir, len(brain.Skills), style.CountRules(brain.StyleMD))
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
		entry, _, err := resolveBrain("")
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		dir = entry.LocalPath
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
			name := "--out"
			if strings.HasPrefix(arg, "-o") {
				name = "-o"
			}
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
	fmt.Fprintln(w, "  relic init [dir]")
	fmt.Fprintln(w, "  relic use <github-url | owner/repo | local-path>")
	fmt.Fprintln(w, "  relic sync [--project | --global] [--agents claude,cursor,codex,antigravity] [--profile <name>]")
	fmt.Fprintln(w, `  relic learn [--section <name>] "<rule>"`)
	fmt.Fprintln(w, "  relic pull | push | status")
	fmt.Fprintln(w, "  relic validate [dir]")
	fmt.Fprintln(w, "  relic compile [dir] [--out <out-dir>]")
	fmt.Fprintln(w, "  relic mcp [--source <github-url | local-path>]")
}
