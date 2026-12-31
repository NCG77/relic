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
	fmt.Fprintln(w, `  relic handoff save [--goal "..."] [--decision "..."] [--done "..."] [--next "..."] [--blocker "..."] [--agent <name>] [--dir <path>] [--track] [--sync]`)
	fmt.Fprintln(w, `  relic handoff note [--section <name>] [--agent <name>] [--dir <path>] [--track] [--sync] "<text>"`)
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
	fs := newFlagSet()
	fs.String(&dirArg, "--dir")

	positional, help, err := fs.Parse(args)
	if help {
		printHandoffUsage(stdout)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if len(positional) > 0 {
		fmt.Fprintf(stderr, "error: unexpected argument %q\n", positional[0])
		return 2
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
	fs := newFlagSet()
	fs.String(&dirArg, "--dir")

	positional, help, err := fs.Parse(args)
	if help {
		printHandoffUsage(stdout)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if len(positional) > 0 {
		fmt.Fprintf(stderr, "error: unexpected argument %q\n", positional[0])
		return 2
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
	var track, doSync bool

	fs := newFlagSet()
	fs.Bool(&track, "--track")
	fs.Bool(&doSync, "--sync")
	fs.String(&dirArg, "--dir")
	fs.String(&entry.Goal, "--goal")
	fs.String(&entry.Agent, "--agent")
	fs.StringSlice(&entry.Decisions, "--decision")
	fs.StringSlice(&entry.Completed, "--done")
	fs.StringSlice(&entry.NextSteps, "--next")
	fs.StringSlice(&entry.Blockers, "--blocker")

	positional, help, err := fs.Parse(args)
	if help {
		printHandoffUsage(stdout)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	if len(positional) > 0 {
		if fs.Seen("--goal") {
			fmt.Fprintf(stderr, "error: cannot combine --goal with positional arguments (%q)\n", strings.Join(positional, " "))
			return 2
		}
		entry.Goal = strings.Join(positional, " ")
	}

	dir, err := resolveProjectDir(dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	savedPath, err := memory.Save(dir, entry)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	return finishHandoffWrite(dir, savedPath, track, doSync, stdout, stderr)
}

func runHandoffNote(args []string, stdout, stderr io.Writer) int {
	section := memory.SectionNext
	var agent, dirArg string
	var track, doSync bool

	fs := newFlagSet()
	fs.Bool(&track, "--track")
	fs.Bool(&doSync, "--sync")
	fs.String(&section, "--section", "-s")
	fs.String(&agent, "--agent")
	fs.String(&dirArg, "--dir")

	positional, help, err := fs.Parse(args)
	if help {
		printHandoffUsage(stdout)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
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

	savedPath, err := memory.AppendNote(dir, section, text, agent)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	return finishHandoffWrite(dir, savedPath, track, doSync, stdout, stderr)
}

func runHandoffClear(args []string, stdout, stderr io.Writer) int {
	dirArg := ""
	fs := newFlagSet()
	fs.String(&dirArg, "--dir")

	positional, help, err := fs.Parse(args)
	if help {
		printHandoffUsage(stdout)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if len(positional) > 0 {
		fmt.Fprintf(stderr, "error: unexpected argument %q\n", positional[0])
		return 2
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
