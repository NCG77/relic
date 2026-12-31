package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/NCG77/relic/engine/internal/memory"
	"github.com/NCG77/relic/engine/internal/syncer"
)

func runHandoff(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runHandoffShow(nil, stdout, stderr)
	}
	switch args[0] {
	case "-h", "--help", "help":
		printHandoffUsage(stdout)
		return 0
	case "show":
		return runHandoffShow(args[1:], stdout, stderr)
	case "save":
		return runHandoffSave(args[1:], stdout, stderr)
	case "note":
		return runHandoffNote(args[1:], stdout, stderr)
	case "clear":
		return runHandoffClear(args[1:], stdout, stderr)
	case "path":
		return runHandoffPath(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: unknown handoff subcommand %q\n", args[0])
		printHandoffUsage(stderr)
		return 2
	}
}

func printHandoffUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, `  relic handoff [show] [--dir <path>]`)
	fmt.Fprintln(w, `  relic handoff save [--goal "..."] [--decision "..."] [--done "..."] [--next "..."] [--blocker "..."] [--agent <name>] [--dir <path>] [--track] [--sync] [--allow-secrets]`)
	fmt.Fprintln(w, `  relic handoff note [--section <name>] [--agent <name>] [--dir <path>] [--track] [--sync] [--allow-secrets] "<text>"`)
	fmt.Fprintln(w, `  relic handoff clear [--dir <path>]`)
	fmt.Fprintln(w, `  relic handoff path [--dir <path>]`)
}

func resolveProjectDir(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return os.Getwd()
	}
	return filepath.Abs(raw)
}

func runHandoffShow(args []string, stdout, stderr io.Writer) int {
	dirArg := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printHandoffUsage(stdout)
			return 0
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, nextIdx, err := readFlagValue(args, i, "--dir")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			dirArg = val
		default:
			fmt.Fprintf(stderr, "error: unexpected argument %q\n", arg)
			return 2
		}
	}

	dir, err := resolveProjectDir(dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	content, exists, err := memory.Read(dir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if !exists {
		fmt.Fprintf(stdout, "No project memory saved in %s.\nRun `relic handoff save --goal \"...\" --next \"...\"` to create one.\n", memory.Path(dir))
		return 0
	}
	fmt.Fprint(stdout, content)
	return 0
}

func runHandoffPath(args []string, stdout, stderr io.Writer) int {
	dirArg := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printHandoffUsage(stdout)
			return 0
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, nextIdx, err := readFlagValue(args, i, "--dir")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			dirArg = val
		default:
			fmt.Fprintf(stderr, "error: unexpected argument %q\n", arg)
			return 2
		}
	}
	dir, err := resolveProjectDir(dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, memory.Path(dir))
	return 0
}

func runHandoffSave(args []string, stdout, stderr io.Writer) int {
	var entry memory.Entry
	var dirArg string
	var track, doSync, allowSecrets bool
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printHandoffUsage(stdout)
			return 0
		case arg == "--track":
			track = true
		case arg == "--sync":
			doSync = true
		case arg == "--allow-secrets":
			allowSecrets = true
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, nextIdx, err := readFlagValue(args, i, "--dir")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			dirArg = val
		case arg == "--goal" || strings.HasPrefix(arg, "--goal="):
			val, nextIdx, err := readFlagValue(args, i, "--goal")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			entry.Goal = val
		case arg == "--agent" || strings.HasPrefix(arg, "--agent="):
			val, nextIdx, err := readFlagValue(args, i, "--agent")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			entry.Agent = val
		case arg == "--decision" || strings.HasPrefix(arg, "--decision="):
			val, nextIdx, err := readFlagValue(args, i, "--decision")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			entry.Decisions = append(entry.Decisions, val)
		case arg == "--done" || strings.HasPrefix(arg, "--done="):
			val, nextIdx, err := readFlagValue(args, i, "--done")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			entry.Completed = append(entry.Completed, val)
		case arg == "--next" || strings.HasPrefix(arg, "--next="):
			val, nextIdx, err := readFlagValue(args, i, "--next")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			entry.NextSteps = append(entry.NextSteps, val)
		case arg == "--blocker" || strings.HasPrefix(arg, "--blocker="):
			val, nextIdx, err := readFlagValue(args, i, "--blocker")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			entry.Blockers = append(entry.Blockers, val)
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	if len(positional) > 0 && entry.Goal == "" {
		entry.Goal = strings.Join(positional, " ")
	}

	dir, err := resolveProjectDir(dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	savedPath, err := memory.SaveWithOptions(dir, entry, memory.WriteOptions{
		AllowSecrets: allowSecrets,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	return finishHandoffWrite(dir, savedPath, track, doSync, stdout, stderr)
}

func runHandoffNote(args []string, stdout, stderr io.Writer) int {
	section := memory.SectionNext
	var agent, dirArg string
	var track, doSync, allowSecrets bool
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printHandoffUsage(stdout)
			return 0
		case arg == "--track":
			track = true
		case arg == "--sync":
			doSync = true
		case arg == "--allow-secrets":
			allowSecrets = true
		case arg == "--section" || arg == "-s" || strings.HasPrefix(arg, "--section=") || strings.HasPrefix(arg, "-s="):
			name := flagBaseName(arg, "--section", "-s")
			val, nextIdx, err := readFlagValue(args, i, name)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			section = val
		case arg == "--agent" || strings.HasPrefix(arg, "--agent="):
			val, nextIdx, err := readFlagValue(args, i, "--agent")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			agent = val
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, nextIdx, err := readFlagValue(args, i, "--dir")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			dirArg = val
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	text := strings.TrimSpace(strings.Join(positional, " "))
	if text == "" {
		fmt.Fprintln(stderr, `Usage: relic handoff note [--section <name>] [--agent <name>] "<text>"`)
		return 2
	}

	dir, err := resolveProjectDir(dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	savedPath, err := memory.AppendNoteWithOptions(dir, section, text, agent, memory.WriteOptions{
		AllowSecrets: allowSecrets,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	return finishHandoffWrite(dir, savedPath, track, doSync, stdout, stderr)
}

func runHandoffClear(args []string, stdout, stderr io.Writer) int {
	dirArg := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printHandoffUsage(stdout)
			return 0
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, nextIdx, err := readFlagValue(args, i, "--dir")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			dirArg = val
		default:
			fmt.Fprintf(stderr, "error: unexpected argument %q\n", arg)
			return 2
		}
	}
	dir, err := resolveProjectDir(dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	removed, err := memory.Clear(dir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if !removed {
		fmt.Fprintln(stdout, "No project memory file found to clear.")
		return 0
	}
	fmt.Fprintf(stdout, "Cleared project memory: %s\n", memory.Path(dir))
	return 0
}

func finishHandoffWrite(dir, savedPath string, track, doSync bool, stdout, stderr io.Writer) int {
	if track {
		_, _ = memory.RemoveGitExclude(dir)
		fmt.Fprintf(stdout, "Saved project memory (tracked in git): %s\n", savedPath)
	} else {
		excluded, err := memory.EnsureGitExclude(dir)
		if err != nil {
			fmt.Fprintf(stderr, "warning: saved memory, but failed to update .git/info/exclude: %v\n", err)
		} else if excluded {
			fmt.Fprintf(stdout, "Saved project memory (hidden via .git/info/exclude): %s\n", savedPath)
		} else {
			fmt.Fprintf(stdout, "Saved project memory: %s\n", savedPath)
		}
	}

	if doSync {
		_, brain, err := resolveBrain("", "", false)
		if err != nil {
			fmt.Fprintf(stderr, "warning: memory saved, but sync skipped: %v\n", err)
			return 0
		}
		res, err := syncer.Sync(brain, syncer.Options{
			Scope:     syncer.ScopeProject,
			TargetDir: dir,
			Agents:    syncer.DefaultAgents,
		})
		if err != nil {
			fmt.Fprintf(stderr, "warning: memory saved, but sync failed: %v\n", err)
			return 0
		}
		fmt.Fprintf(stdout, "Synced project memory into %d agent instruction file(s).\n", len(res.InstructionFiles))
	}
	return 0
}
