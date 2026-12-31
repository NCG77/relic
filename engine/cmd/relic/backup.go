package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/NCG77/relic/engine/internal/syncer"
)

func runBackup(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runBackupList(nil, stdout, stderr)
	}

	switch args[0] {
	case "-h", "--help", "help":
		printBackupUsage(stdout)
		return 0
	case "list", "ls":
		return runBackupList(args[1:], stdout, stderr)
	case "restore":
		return runBackupRestore(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: unknown backup subcommand %q\n", args[0])
		printBackupUsage(stderr)
		return 2
	}
}

func runBackupList(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && isHelpFlag(args[0]) {
		fmt.Fprintln(stdout, "Usage: relic backup list")
		return 0
	}
	if len(args) > 0 {
		fmt.Fprintln(stderr, "Usage: relic backup list")
		return 2
	}

	summaries, err := syncer.ListBackups()
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if len(summaries) == 0 {
		fmt.Fprintln(stdout, "No backup snapshots found.")
		return 0
	}

	for _, s := range summaries {
		if s.BrainName != "" {
			fmt.Fprintf(stdout, "%s  %s  scope=%s  entries=%d  brain=%s  target=%s\n",
				s.ID, s.CreatedAt.UTC().Format(time.RFC3339), s.Scope, s.EntryCount, s.BrainName, s.TargetDir)
		} else {
			fmt.Fprintf(stdout, "%s  %s  scope=%s  entries=%d  target=%s\n",
				s.ID, s.CreatedAt.UTC().Format(time.RFC3339), s.Scope, s.EntryCount, s.TargetDir)
		}
	}
	return 0
}

func runBackupRestore(args []string, stdout, stderr io.Writer) int {
	var dryRun bool
	var positional []string

	for _, arg := range args {
		switch {
		case isHelpFlag(arg):
			fmt.Fprintln(stdout, "Usage: relic backup restore <snapshot-id | latest> [--dry-run]")
			return 0
		case arg == "--dry-run":
			dryRun = true
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	if len(positional) != 1 {
		fmt.Fprintln(stderr, "Usage: relic backup restore <snapshot-id | latest> [--dry-run]")
		return 2
	}

	res, err := syncer.RestoreBackup(positional[0], dryRun)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	restoreVerb, removeVerb := "restored", "removed"
	if res.DryRun {
		restoreVerb, removeVerb = "restore", "remove"
		fmt.Fprintf(stdout, "Dry-run restore plan for snapshot %q (target: %s):\n", res.SnapshotID, res.TargetDir)
	} else {
		fmt.Fprintf(stdout, "Restored snapshot %q (target: %s):\n", res.SnapshotID, res.TargetDir)
	}
	for _, f := range res.RestoredFiles {
		fmt.Fprintf(stdout, "  - %s %s\n", restoreVerb, f)
	}
	for _, d := range res.RestoredDirs {
		fmt.Fprintf(stdout, "  - %s %s\n", restoreVerb, d)
	}
	for _, f := range res.RemovedFiles {
		fmt.Fprintf(stdout, "  - %s %s\n", removeVerb, f)
	}
	for _, d := range res.RemovedDirs {
		fmt.Fprintf(stdout, "  - %s %s\n", removeVerb, d)
	}
	return 0
}

func printBackupUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: relic backup [list | restore <snapshot-id | latest> [--dry-run]]")
}
