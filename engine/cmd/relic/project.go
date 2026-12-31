package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/NCG77/relic/engine/internal/config"
	"github.com/NCG77/relic/engine/internal/gitops"
	"github.com/NCG77/relic/engine/internal/memory"
	"github.com/NCG77/relic/engine/internal/project"
	"github.com/NCG77/relic/engine/internal/skill"
	"github.com/NCG77/relic/engine/internal/style"
	"github.com/NCG77/relic/engine/internal/syncer"
)

func runProject(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runProjectShow(nil, stdout, stderr)
	}
	switch args[0] {
	case "-h", "--help", "help":
		printProjectUsage(stdout)
		return 0
	case "list", "ls":
		return runProjectList(args[1:], stdout, stderr)
	case "init":
		return runProjectInit(args[1:], stdout, stderr)
	case "show":
		return runProjectShow(args[1:], stdout, stderr)
	case "path":
		return runProjectPath(args[1:], stdout, stderr)
	case "status":
		return runProjectStatus(args[1:], stdout, stderr)
	case "note":
		return runProjectNote(args[1:], stdout, stderr)
	case "clear-status":
		return runProjectClearStatus(args[1:], stdout, stderr)
	case "promote":
		return runProjectPromote(args[1:], stdout, stderr)
	case "decide":
		return runProjectDecide(args[1:], stdout, stderr)
	case "plan":
		return runProjectPlan(args[1:], stdout, stderr)
	case "style":
		return runProjectStyle(args[1:], stdout, stderr)
	case "export":
		return runProjectExport(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: unknown project subcommand %q\n", args[0])
		printProjectUsage(stderr)
		return 2
	}
}

func printProjectUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  relic project list")
	fmt.Fprintln(w, "  relic project init [--project <name>] [--dir <path>] [--push]")
	fmt.Fprintln(w, "  relic project show [--project <name>] [--dir <path>] [--file status|plan|decisions|style]")
	fmt.Fprintln(w, "  relic project path [--project <name>] [--dir <path>]")
	fmt.Fprintln(w, `  relic project status [--project <name>] [--dir <path>] [--goal "..."] [--decision "..."] [--done "..."] [--next "..."] [--blocker "..."] [--agent <name>] [--clear] [--sync] [--push]`)
	fmt.Fprintln(w, `  relic project note [--project <name>] [--dir <path>] [--section <name>] [--agent <name>] [--sync] [--push] "<text>"`)
	fmt.Fprintln(w, "  relic project clear-status [--project <name>] [--dir <path>] [--sync] [--push]")
	fmt.Fprintln(w, "  relic project promote [--project <name>] [--dir <path>] [--clear] [--push]")
	fmt.Fprintln(w, `  relic project decide [--project <name>] [--dir <path>] [--agent <name>] [--push] "<text>"`)
	fmt.Fprintln(w, `  relic project plan [--project <name>] [--dir <path>] [--file <path>] [--append] [--push] ["<text>"]`)
	fmt.Fprintln(w, `  relic project style [list | add | replace | forget] [--project <name>] [--dir <path>] [--section <name>] [--push] ...`)
	fmt.Fprintln(w, "  relic project export [--project <name>] [--dir <path>] [--project-only] [--out <file>] [--copy]")
}

func runProjectList(args []string, stdout, stderr io.Writer) int {
	var dirArg string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printProjectUsage(stdout)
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

	entry, brain, err := resolveBrain("", "", false)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	slugs, err := project.List(brain.Dir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if len(slugs) == 0 {
		fmt.Fprintf(stdout, "No projects found in %s.\nRun `relic project init` to create one.\n", project.Root(brain.Dir))
		return 0
	}

	dir, _ := resolveProjectDir(dirArg)
	currentSlug, _ := project.DetectSlug(dir)
	for _, slug := range slugs {
		marker := " "
		if slug == currentSlug {
			marker = "*"
		}
		projDir, _ := project.Dir(brain.Dir, slug)
		fmt.Fprintf(stdout, "%s %s (%s) -> %s\n", marker, slug, entry.Name, projDir)
	}
	return 0
}

func runProjectInit(args []string, stdout, stderr io.Writer) int {
	var projectArg, dirArg string
	var push bool
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printProjectUsage(stdout)
			return 0
		case arg == "--push":
			push = true
		case arg == "--project" || strings.HasPrefix(arg, "--project="):
			val, nextIdx, err := readFlagValue(args, i, "--project")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			projectArg = val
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

	entry, brain, dir, slug, err := resolveBrainAndProject(projectArg, dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	_ = dir

	created, err := project.Init(brain.Dir, slug)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	projDir, _ := project.Dir(brain.Dir, slug)
	if len(created) == 0 {
		fmt.Fprintf(stdout, "Shared project context %q already initialized at %s\n", slug, projDir)
		return 0
	}

	fmt.Fprintf(stdout, "Initialized shared project context %q at %s:\n", slug, projDir)
	for _, p := range created {
		fmt.Fprintf(stdout, "  + %s\n", filepath.Base(p))
	}
	commitProjectChanges(entry, created, "project("+slug+"): init memory", fmt.Sprintf("Project %q initialized", slug), push, stdout, stderr)
	return 0
}

func runProjectShow(args []string, stdout, stderr io.Writer) int {
	var projectArg, dirArg, fileArg string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printProjectUsage(stdout)
			return 0
		case arg == "--project" || strings.HasPrefix(arg, "--project="):
			val, nextIdx, err := readFlagValue(args, i, "--project")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			projectArg = val
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, nextIdx, err := readFlagValue(args, i, "--dir")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			dirArg = val
		case arg == "--file" || strings.HasPrefix(arg, "--file="):
			val, nextIdx, err := readFlagValue(args, i, "--file")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			fileArg = val
		default:
			fmt.Fprintf(stderr, "error: unexpected argument %q\n", arg)
			return 2
		}
	}

	_, brain, _, slug, err := resolveBrainAndProject(projectArg, dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	ctx, exists, err := project.Read(brain.Dir, slug)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if !exists {
		projDir, _ := project.Dir(brain.Dir, slug)
		fmt.Fprintf(stdout, "No shared project context found for %q (%s).\nRun `relic project init --project %s` to create it.\n", slug, projDir, slug)
		return 0
	}

	if strings.TrimSpace(fileArg) != "" {
		filename, content, fileErr := ctx.FileContent(fileArg)
		if fileErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", fileErr)
			return 2
		}
		if strings.TrimSpace(content) == "" {
			fmt.Fprintf(stdout, "%s is empty for project %q.\n", filename, slug)
			return 0
		}
		fmt.Fprint(stdout, strings.TrimRight(content, "\n")+"\n")
		return 0
	}

	if !ctx.HasContent() {
		fmt.Fprintf(stdout, "Shared project context %q exists at %s, but all files are empty.\n", slug, ctx.Dir)
		return 0
	}
	fmt.Fprint(stdout, project.RenderProject(ctx))
	return 0
}

func runProjectPath(args []string, stdout, stderr io.Writer) int {
	var projectArg, dirArg string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printProjectUsage(stdout)
			return 0
		case arg == "--project" || strings.HasPrefix(arg, "--project="):
			val, nextIdx, err := readFlagValue(args, i, "--project")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			projectArg = val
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

	_, brain, _, slug, err := resolveBrainAndProject(projectArg, dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	projDir, err := project.Dir(brain.Dir, slug)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, projDir)
	return 0
}

func runProjectStatus(args []string, stdout, stderr io.Writer) int {
	var entry memory.Entry
	var projectArg, dirArg string
	var push, doSync, clearStatus bool
	hasWrite := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printProjectUsage(stdout)
			return 0
		case arg == "--push":
			push = true
		case arg == "--sync":
			doSync = true
		case arg == "--clear":
			clearStatus = true
		case arg == "--project" || strings.HasPrefix(arg, "--project="):
			val, nextIdx, err := readFlagValue(args, i, "--project")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			projectArg = val
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, nextIdx, err := readFlagValue(args, i, "--dir")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			dirArg = val
		case arg == "--agent" || strings.HasPrefix(arg, "--agent="):
			val, nextIdx, err := readFlagValue(args, i, "--agent")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			entry.Agent = val
		case arg == "--goal" || strings.HasPrefix(arg, "--goal="):
			val, nextIdx, err := readFlagValue(args, i, "--goal")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			entry.Goal = val
			hasWrite = true
		case arg == "--decision" || strings.HasPrefix(arg, "--decision="):
			val, nextIdx, err := readFlagValue(args, i, "--decision")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			entry.Decisions = append(entry.Decisions, val)
			hasWrite = true
		case arg == "--done" || strings.HasPrefix(arg, "--done="):
			val, nextIdx, err := readFlagValue(args, i, "--done")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			entry.Completed = append(entry.Completed, val)
			hasWrite = true
		case arg == "--next" || strings.HasPrefix(arg, "--next="):
			val, nextIdx, err := readFlagValue(args, i, "--next")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			entry.NextSteps = append(entry.NextSteps, val)
			hasWrite = true
		case arg == "--blocker" || strings.HasPrefix(arg, "--blocker="):
			val, nextIdx, err := readFlagValue(args, i, "--blocker")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			entry.Blockers = append(entry.Blockers, val)
			hasWrite = true
		default:
			fmt.Fprintf(stderr, "error: unexpected argument %q\n", arg)
			return 2
		}
	}

	if clearStatus && hasWrite {
		fmt.Fprintln(stderr, "error: --clear cannot be combined with status update flags")
		return 2
	}

	brainEntry, brain, dir, slug, err := resolveBrainAndProject(projectArg, dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if clearStatus {
		return clearProjectStatus(brainEntry, brain, dir, slug, push, doSync, stdout, stderr)
	}

	if !hasWrite {
		ctx, exists, readErr := project.Read(brain.Dir, slug)
		if readErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", readErr)
			return 1
		}
		if !exists || strings.TrimSpace(ctx.Status) == "" {
			fmt.Fprintf(stdout, "No STATUS.md saved for project %q.\n", slug)
			return 0
		}
		fmt.Fprint(stdout, strings.TrimRight(ctx.Status, "\n")+"\n")
		return 0
	}

	savedPath, err := project.SaveStatus(brain.Dir, slug, entry, dir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	commitProjectChanges(brainEntry, []string{savedPath}, "project("+slug+"): update status", fmt.Sprintf("Saved status to %s", savedPath), push, stdout, stderr)
	if doSync {
		syncProjectAfterWrite(brain, dir, slug, stdout, stderr)
	}
	return 0
}

func runProjectClearStatus(args []string, stdout, stderr io.Writer) int {
	var projectArg, dirArg string
	var push, doSync bool

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printProjectUsage(stdout)
			return 0
		case arg == "--push":
			push = true
		case arg == "--sync":
			doSync = true
		case arg == "--project" || strings.HasPrefix(arg, "--project="):
			val, nextIdx, err := readFlagValue(args, i, "--project")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			projectArg = val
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

	brainEntry, brain, dir, slug, err := resolveBrainAndProject(projectArg, dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return clearProjectStatus(brainEntry, brain, dir, slug, push, doSync, stdout, stderr)
}

func clearProjectStatus(brainEntry *config.BrainEntry, brain *skill.Brain, dir, slug string, push, doSync bool, stdout, stderr io.Writer) int {
	statusPath, removed, err := project.ClearStatus(brain.Dir, slug)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if !removed {
		fmt.Fprintf(stdout, "No STATUS.md found to clear for project %q.\n", slug)
		return 0
	}
	commitProjectChanges(brainEntry, []string{statusPath}, "project("+slug+"): clear status", fmt.Sprintf("Cleared shared project status %s", statusPath), push, stdout, stderr)
	if doSync {
		syncProjectAfterWrite(brain, dir, slug, stdout, stderr)
	}
	return 0
}

func runProjectPromote(args []string, stdout, stderr io.Writer) int {
	var projectArg, dirArg string
	var clearLocal, push bool

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printProjectUsage(stdout)
			return 0
		case arg == "--clear":
			clearLocal = true
		case arg == "--push":
			push = true
		case arg == "--project" || strings.HasPrefix(arg, "--project="):
			val, nextIdx, err := readFlagValue(args, i, "--project")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			projectArg = val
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

	brainEntry, brain, dir, slug, err := resolveBrainAndProject(projectArg, dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	memContent, exists, err := memory.Read(dir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if !exists || strings.TrimSpace(memContent) == "" {
		fmt.Fprintf(stderr, "error: no local handoff found at %s to promote\n", memory.Path(dir))
		return 1
	}

	savedPath, err := project.PromoteStatus(brain.Dir, slug, memContent)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	commitProjectChanges(brainEntry, []string{savedPath}, "project("+slug+"): promote local handoff", fmt.Sprintf("Promoted local handoff to shared project context %s", savedPath), push, stdout, stderr)

	if clearLocal {
		removed, clearErr := memory.Clear(dir)
		if clearErr != nil {
			fmt.Fprintf(stderr, "error: promoted status, but failed to clear local handoff: %v\n", clearErr)
			return 1
		}
		if removed {
			fmt.Fprintf(stdout, "Cleared local handoff: %s\n", memory.Path(dir))
		}
	}
	return 0
}

func runProjectNote(args []string, stdout, stderr io.Writer) int {
	section := memory.SectionNext
	var projectArg, dirArg, agent string
	var push, doSync bool
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printProjectUsage(stdout)
			return 0
		case arg == "--push":
			push = true
		case arg == "--sync":
			doSync = true
		case arg == "--project" || strings.HasPrefix(arg, "--project="):
			val, nextIdx, err := readFlagValue(args, i, "--project")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			projectArg = val
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, nextIdx, err := readFlagValue(args, i, "--dir")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			dirArg = val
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
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	text := strings.TrimSpace(strings.Join(positional, " "))
	if text == "" {
		fmt.Fprintln(stderr, `Usage: relic project note [--project <name>] [--section <name>] [--agent <name>] [--sync] [--push] "<text>"`)
		return 2
	}

	brainEntry, brain, dir, slug, err := resolveBrainAndProject(projectArg, dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	savedPath, err := project.AppendStatusNote(brain.Dir, slug, section, text, agent, dir)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	commitProjectChanges(brainEntry, []string{savedPath}, "project("+slug+"): note "+text, fmt.Sprintf("Added note to %s", savedPath), push, stdout, stderr)
	if doSync {
		syncProjectAfterWrite(brain, dir, slug, stdout, stderr)
	}
	return 0
}

func syncProjectAfterWrite(brain *skill.Brain, dir, slug string, stdout, stderr io.Writer) {
	res, err := syncer.Sync(brain, syncer.Options{
		Scope:       syncer.ScopeProject,
		TargetDir:   dir,
		Agents:      syncer.DefaultAgents,
		ProjectName: slug,
	})
	if err != nil {
		fmt.Fprintf(stderr, "warning: shared project context saved, but sync failed: %v\n", err)
		return
	}
	fmt.Fprintf(stdout, "Synced shared project context into %d agent instruction file(s).\n", len(res.InstructionFiles))
	for _, notice := range res.Notices {
		fmt.Fprintf(stdout, "note: %s\n", notice)
	}
}

func runProjectDecide(args []string, stdout, stderr io.Writer) int {
	var projectArg, dirArg, agent string
	var push bool
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printProjectUsage(stdout)
			return 0
		case arg == "--push":
			push = true
		case arg == "--project" || strings.HasPrefix(arg, "--project="):
			val, nextIdx, err := readFlagValue(args, i, "--project")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			projectArg = val
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, nextIdx, err := readFlagValue(args, i, "--dir")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			dirArg = val
		case arg == "--agent" || strings.HasPrefix(arg, "--agent="):
			val, nextIdx, err := readFlagValue(args, i, "--agent")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			agent = val
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	text := strings.TrimSpace(strings.Join(positional, " "))
	if text == "" {
		fmt.Fprintln(stderr, `Usage: relic project decide [--project <name>] [--agent <name>] "<text>"`)
		return 2
	}

	brainEntry, brain, _, slug, err := resolveBrainAndProject(projectArg, dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	savedPath, added, err := project.AppendDecision(brain.Dir, slug, text, agent)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if !added {
		fmt.Fprintf(stdout, "Decision already recorded in %s\n", savedPath)
		return 0
	}
	commitProjectChanges(brainEntry, []string{savedPath}, "project("+slug+"): decision "+text, fmt.Sprintf("Recorded decision in %s", savedPath), push, stdout, stderr)
	return 0
}

func runProjectPlan(args []string, stdout, stderr io.Writer) int {
	var projectArg, dirArg, fileArg string
	var appendMode, push bool
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printProjectUsage(stdout)
			return 0
		case arg == "--append":
			appendMode = true
		case arg == "--push":
			push = true
		case arg == "--project" || strings.HasPrefix(arg, "--project="):
			val, nextIdx, err := readFlagValue(args, i, "--project")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			projectArg = val
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, nextIdx, err := readFlagValue(args, i, "--dir")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			dirArg = val
		case arg == "--file" || arg == "-f" || strings.HasPrefix(arg, "--file=") || strings.HasPrefix(arg, "-f="):
			name := flagBaseName(arg, "--file", "-f")
			val, nextIdx, err := readFlagValue(args, i, name)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			fileArg = val
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "error: unknown flag %q\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	brainEntry, brain, _, slug, err := resolveBrainAndProject(projectArg, dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	var content string
	switch {
	case fileArg != "":
		data, readErr := os.ReadFile(fileArg)
		if readErr != nil {
			fmt.Fprintf(stderr, "error: read %q: %v\n", fileArg, readErr)
			return 1
		}
		content = string(data)
	case len(positional) > 0:
		content = strings.Join(positional, " ")
	default:
		ctx, exists, readErr := project.Read(brain.Dir, slug)
		if readErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", readErr)
			return 1
		}
		if !exists || strings.TrimSpace(ctx.Plan) == "" {
			fmt.Fprintf(stdout, "No PLAN.md saved for project %q.\n", slug)
			return 0
		}
		fmt.Fprint(stdout, strings.TrimRight(ctx.Plan, "\n")+"\n")
		return 0
	}

	savedPath, err := project.SavePlan(brain.Dir, slug, content, appendMode)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	verb := "Updated"
	msg := "project(" + slug + "): update plan"
	if appendMode {
		verb = "Appended to"
		msg = "project(" + slug + "): append plan"
	}
	commitProjectChanges(brainEntry, []string{savedPath}, msg, fmt.Sprintf("%s %s", verb, savedPath), push, stdout, stderr)
	return 0
}

func runProjectStyle(args []string, stdout, stderr io.Writer) int {
	sub := "list"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = strings.ToLower(args[0])
		rest = args[1:]
	}

	var projectArg, dirArg string
	section := "General"
	var push bool
	var positional []string

	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		switch {
		case isHelpFlag(arg):
			printProjectUsage(stdout)
			return 0
		case arg == "--push":
			push = true
		case arg == "--project" || strings.HasPrefix(arg, "--project="):
			val, nextIdx, err := readFlagValue(rest, i, "--project")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			projectArg = val
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, nextIdx, err := readFlagValue(rest, i, "--dir")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			dirArg = val
		case arg == "--section" || arg == "-s" || strings.HasPrefix(arg, "--section=") || strings.HasPrefix(arg, "-s="):
			name := flagBaseName(arg, "--section", "-s")
			val, nextIdx, err := readFlagValue(rest, i, name)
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

	brainEntry, brain, _, slug, err := resolveBrainAndProject(projectArg, dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	stylePath, err := project.StylePath(brain.Dir, slug)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	switch sub {
	case "list", "show":
		ctx, exists, readErr := project.Read(brain.Dir, slug)
		if readErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", readErr)
			return 1
		}
		if !exists || strings.TrimSpace(ctx.Style) == "" {
			fmt.Fprintf(stdout, "No project style rules saved for %q.\n", slug)
			return 0
		}
		fmt.Fprint(stdout, strings.TrimRight(ctx.Style, "\n")+"\n")
		printBudgetWarnings(stderr, ctx.Style)
		return 0
	case "add", "learn":
		rule := strings.TrimSpace(strings.Join(positional, " "))
		if rule == "" {
			fmt.Fprintln(stderr, `Usage: relic project style add [--project <name>] [--section <name>] "<rule>"`)
			return 2
		}
		_, added, addErr := project.AppendStyleRule(brain.Dir, slug, section, rule)
		if addErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", addErr)
			return 1
		}
		if !added {
			fmt.Fprintf(stdout, "Rule already present in %s\n", stylePath)
			return 0
		}
		commitProjectChanges(brainEntry, []string{stylePath}, "project("+slug+"): style "+rule, fmt.Sprintf("Saved rule to %s under %q", stylePath, section), push, stdout, stderr)
		if updated, readErr := os.ReadFile(stylePath); readErr == nil {
			printBudgetWarnings(stderr, string(updated))
		}
		return 0
	case "replace":
		if len(positional) != 2 {
			fmt.Fprintln(stderr, `Usage: relic project style replace [--project <name>] [--section <name>] "<old-match>" "<new-rule>"`)
			return 2
		}
		sectionArg := section
		if !hasSectionFlag(rest) {
			sectionArg = ""
		}
		oldText, repErr := style.ReplaceRule(stylePath, positional[0], positional[1], sectionArg)
		if repErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", repErr)
			return 1
		}
		commitProjectChanges(brainEntry, []string{stylePath}, "project("+slug+"): update style "+positional[1], fmt.Sprintf("Replaced %q with %q in %s", oldText, positional[1], stylePath), push, stdout, stderr)
		if updated, readErr := os.ReadFile(stylePath); readErr == nil {
			printBudgetWarnings(stderr, string(updated))
		}
		return 0
	case "forget", "remove":
		query := strings.TrimSpace(strings.Join(positional, " "))
		if query == "" {
			fmt.Fprintln(stderr, `Usage: relic project style forget [--project <name>] "<rule-or-match>"`)
			return 2
		}
		removed, rmErr := style.ForgetRule(stylePath, query)
		if rmErr != nil {
			fmt.Fprintf(stderr, "error: %v\n", rmErr)
			return 1
		}
		commitProjectChanges(brainEntry, []string{stylePath}, "project("+slug+"): remove style "+removed, fmt.Sprintf("Removed rule %q from %s", removed, stylePath), push, stdout, stderr)
		return 0
	default:
		fmt.Fprintf(stderr, "error: unknown style subcommand %q (expected list, add, replace, or forget)\n", sub)
		return 2
	}
}

func runProjectExport(args []string, stdout, stderr io.Writer) int {
	var projectArg, dirArg, outPath string
	var projectOnly, copyClip bool

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case isHelpFlag(arg):
			printProjectUsage(stdout)
			return 0
		case arg == "--project-only":
			projectOnly = true
		case arg == "--copy":
			copyClip = true
		case arg == "--project" || strings.HasPrefix(arg, "--project="):
			val, nextIdx, err := readFlagValue(args, i, "--project")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			projectArg = val
		case arg == "--dir" || strings.HasPrefix(arg, "--dir="):
			val, nextIdx, err := readFlagValue(args, i, "--dir")
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			dirArg = val
		case arg == "--out" || arg == "-o" || strings.HasPrefix(arg, "--out=") || strings.HasPrefix(arg, "-o="):
			name := flagBaseName(arg, "--out", "-o")
			val, nextIdx, err := readFlagValue(args, i, name)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
			i = nextIdx
			outPath = val
		default:
			fmt.Fprintf(stderr, "error: unexpected argument %q\n", arg)
			return 2
		}
	}

	_, brain, _, slug, err := resolveBrainAndProject(projectArg, dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	ctx, exists, err := project.Read(brain.Dir, slug)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if !exists || !ctx.HasContent() {
		fmt.Fprintf(stderr, "error: no shared project context found for %q in %s\n", slug, project.Root(brain.Dir))
		return 1
	}

	bundle := project.RenderBundle(brain.CombinedInstructions(), ctx, !projectOnly)

	if outPath != "" {
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			fmt.Fprintf(stderr, "error: create directory for %q: %v\n", outPath, err)
			return 1
		}
		if err := os.WriteFile(outPath, []byte(bundle), 0o644); err != nil {
			fmt.Fprintf(stderr, "error: write %q: %v\n", outPath, err)
			return 1
		}
		fmt.Fprintf(stdout, "Exported handoff bundle for %q to %s\n", slug, outPath)
	}
	if copyClip {
		if err := copyToClipboard(bundle); err != nil {
			fmt.Fprintf(stderr, "error: copy to clipboard: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Copied handoff bundle for %q to clipboard (%d bytes).\n", slug, len(bundle))
	}
	if outPath == "" && !copyClip {
		fmt.Fprint(stdout, bundle)
	}
	return 0
}

func resolveBrainAndProject(projectArg, dirArg string) (*config.BrainEntry, *skill.Brain, string, string, error) {
	entry, brain, err := resolveBrain("", "", false)
	if err != nil {
		return nil, nil, "", "", err
	}
	dir, err := resolveProjectDir(dirArg)
	if err != nil {
		return nil, nil, "", "", err
	}
	slug, err := project.ResolveSlug(projectArg, dir)
	if err != nil {
		return nil, nil, "", "", err
	}
	return entry, brain, dir, slug, nil
}

func relativePaths(repoRoot string, absPaths []string) []string {
	base := repoRoot
	if realBase, err := filepath.EvalSymlinks(repoRoot); err == nil {
		base = realBase
	}
	seen := make(map[string]bool, len(absPaths))
	var rels []string
	for _, abs := range absPaths {
		if strings.TrimSpace(abs) == "" {
			continue
		}
		target := abs
		if realTarget, err := filepath.EvalSymlinks(abs); err == nil {
			target = realTarget
		} else if realDir, dirErr := filepath.EvalSymlinks(filepath.Dir(abs)); dirErr == nil {
			target = filepath.Join(realDir, filepath.Base(abs))
		}
		rel, err := filepath.Rel(base, target)
		if err != nil {
			continue
		}
		if !seen[rel] {
			seen[rel] = true
			rels = append(rels, rel)
		}
	}
	sort.Strings(rels)
	return rels
}

func commitProjectChanges(entry *config.BrainEntry, absPaths []string, commitMsg, summary string, push bool, stdout, stderr io.Writer) {
	rels := relativePaths(entry.LocalPath, absPaths)
	committed, commitErr := gitops.CommitFiles(entry.LocalPath, rels, commitMsg)
	if commitErr != nil {
		fmt.Fprintf(stderr, "warning: %s, but git commit failed: %v\n", summary, commitErr)
		return
	}
	if committed {
		fmt.Fprintf(stdout, "%s and committed locally.\n", summary)
	} else {
		fmt.Fprintf(stdout, "%s.\n", summary)
	}

	if push {
		if entry.IsRemote {
			fmt.Fprintf(stderr, "warning: %q is a cached clone of %s; skipping push (use a local clone via `relic use <local-path>` to push).\n", entry.Name, entry.Source)
			return
		}
		if !gitops.IsGitRepo(entry.LocalPath) {
			fmt.Fprintf(stderr, "warning: %s is not a git repository; skipping push.\n", entry.LocalPath)
			return
		}
		if err := gitops.Push(entry.LocalPath); err != nil {
			fmt.Fprintf(stderr, "warning: committed locally, but git push failed: %v\n", err)
			return
		}
		fmt.Fprintf(stdout, "Pushed %q to remote.\n", entry.Name)
		return
	}

	if entry.IsRemote {
		fmt.Fprintf(stdout, "Note: %q is a cached clone of %s; use your own clone via `relic use <local-path>` if you want to push.\n", entry.Name, entry.Source)
	} else if gitops.IsGitRepo(entry.LocalPath) {
		fmt.Fprintln(stdout, "Run `relic push` when ready to push to GitHub.")
	}
}

func hasSectionFlag(args []string) bool {
	for _, a := range args {
		if a == "--section" || a == "-s" || strings.HasPrefix(a, "--section=") || strings.HasPrefix(a, "-s=") {
			return true
		}
	}
	return false
}

func copyToClipboard(text string) error {
	var candidates [][]string
	switch runtime.GOOS {
	case "windows":
		candidates = [][]string{
			{"powershell", "-NoProfile", "-Command", "[Console]::InputEncoding = [System.Text.Encoding]::UTF8; Set-Clipboard -Value ([Console]::In.ReadToEnd())"},
			{"clip"},
		}
	case "darwin":
		candidates = [][]string{{"pbcopy"}}
	default:
		candidates = [][]string{
			{"wl-copy"},
			{"xclip", "-selection", "clipboard"},
			{"xsel", "--clipboard", "--input"},
		}
	}

	var lastErr error
	for _, c := range candidates {
		path, err := exec.LookPath(c[0])
		if err != nil {
			lastErr = err
			continue
		}
		cmd := exec.Command(path, c[1:]...)
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	if lastErr != nil {
		return fmt.Errorf("no working clipboard command found: %w", lastErr)
	}
	return fmt.Errorf("no clipboard command available on %s", runtime.GOOS)
}
