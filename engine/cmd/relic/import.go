package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/importer"
	"github.com/NCG77/relic/engine/internal/syncer"
)

const importUsageLine = "Usage: relic import [--project | --global] [--agents claude,cursor,codex,antigravity,copilot] [--target <brain-dir>] [--dry-run] [--force] [--allow-scripts]"

func runImport(args []string, stdout, stderr io.Writer) int {
	opts, helpRequested, err := parseImportArgs(args)
	if helpRequested {
		fmt.Fprintln(stdout, importUsageLine)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	if strings.TrimSpace(opts.TargetBrainDir) == "" {
		cfg, cfgErr := config.Load()
		if cfgErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", cfgErr)
			return 1
		}
		entry, activeErr := config.ActiveEntry(cfg)
		if activeErr != nil {
			fmt.Fprintf(stderr, "error: %v (or pass --target <brain-dir>)\n", activeErr)
			return 1
		}
		brainDir, subErr := config.ResolveBrainSubdir(entry.LocalPath, entry.Subpath)
		if subErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", subErr)
			return 1
		}
		opts.TargetBrainDir = brainDir
	}

	res, err := importer.Import(opts)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	printImportSummary(stdout, stderr, res)
	return 0
}

func parseImportArgs(args []string) (importer.Options, bool, error) {
	opts := importer.Options{
		Scope:          syncer.ScopeProject,
		Agents:         syncer.DefaultAgents,
		IncludeCopilot: true,
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			return opts, true, nil
		case arg == "--project":
			opts.Scope = syncer.ScopeProject
		case arg == "--global" || arg == "-g":
			opts.Scope = syncer.ScopeGlobal
		case arg == "--dry-run":
			opts.DryRun = true
		case arg == "--force":
			opts.Force = true
		case arg == "--allow-scripts":
			opts.AllowScripts = true
		case arg == "--agents" || strings.HasPrefix(arg, "--agents="):
			val, nextIdx, err := readFlagValue(args, i, "--agents")
			if err != nil {
				return opts, false, err
			}
			i = nextIdx
			agents, includeCopilot, err := importer.ParseAgents(val)
			if err != nil {
				return opts, false, err
			}
			opts.Agents = agents
			opts.IncludeCopilot = includeCopilot
		case arg == "--target" || strings.HasPrefix(arg, "--target="):
			val, nextIdx, err := readFlagValue(args, i, "--target")
			if err != nil {
				return opts, false, err
			}
			i = nextIdx
			opts.TargetBrainDir = val
		default:
			return opts, false, fmt.Errorf("unexpected argument %q", arg)
		}
	}

	return opts, false, nil
}

func printImportSummary(stdout, stderr io.Writer, res *importer.Result) {
	if res.DryRun {
		fmt.Fprintf(stdout, "Dry-run import plan (scope: %s, target: %s):\n", res.Scope, res.TargetBrainDir)
	} else {
		fmt.Fprintf(stdout, "Imported agent configs (scope: %s, target: %s):\n", res.Scope, res.TargetBrainDir)
	}
	if res.InitializedBrain {
		if res.DryRun {
			fmt.Fprintln(stdout, "  Target brain: would initialize new brain directory")
		} else if len(res.ImportedInstructions) > 0 || len(res.ImportedSkills) > 0 {
			fmt.Fprintln(stdout, "  Target brain: initialized new brain directory")
		}
	}

	fmt.Fprintf(stdout, "Instruction sources (%d):\n", len(res.ImportedInstructions))
	if len(res.ImportedInstructions) == 0 {
		fmt.Fprintln(stdout, "  (none)")
	} else {
		for _, item := range res.ImportedInstructions {
			action := "add"
			if item.Replaced {
				action = "replace"
			}
			fmt.Fprintf(stdout, "  - [%s] %s (%s)\n", action, item.Label, item.SourcePath)
		}
	}

	fmt.Fprintf(stdout, "Skills (%d):\n", len(res.ImportedSkills))
	if len(res.ImportedSkills) == 0 {
		fmt.Fprintln(stdout, "  (none)")
	} else {
		for _, item := range res.ImportedSkills {
			action := "add"
			if item.Replaced {
				action = "replace"
			}
			fmt.Fprintf(stdout, "  - [%s] %s <- %s\n", action, item.Slug, item.SourceDir)
		}
	}

	if len(res.SkippedConflicts) > 0 {
		fmt.Fprintf(stdout, "Skipped conflicts (%d):\n", len(res.SkippedConflicts))
		for _, c := range res.SkippedConflicts {
			fmt.Fprintf(stdout, "  - %s\n", c)
		}
	}

	if len(res.SkippedManaged) > 0 {
		fmt.Fprintf(stdout, "Skipped Relic-managed (%d):\n", len(res.SkippedManaged))
		for _, m := range res.SkippedManaged {
			fmt.Fprintf(stdout, "  - %s\n", m)
		}
	}

	if len(res.SkippedScripts) > 0 {
		fmt.Fprintln(stderr, "warning: skipped script/executable file(s) (pass --allow-scripts to copy):")
		for _, s := range res.SkippedScripts {
			fmt.Fprintf(stderr, "  - %s\n", s)
		}
	}

	switch {
	case res.DryRun:
		fmt.Fprintln(stdout, "Validation: dry-run (no files written)")
	case res.Validated:
		fmt.Fprintf(stdout, "Validation: passed (%d skill(s))\n", res.ValidatedSkills)
	default:
		fmt.Fprintln(stdout, "Validation: skipped (no changes written)")
	}
}
