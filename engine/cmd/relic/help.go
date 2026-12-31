package main

import (
	"fmt"
	"io"
	"strings"
)

func runHelp(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}
	if len(args) == 1 && (isHelpFlag(args[0]) || args[0] == "help") {
		printUsage(stdout)
		return 0
	}

	switch args[0] {
	case "init":
		return printLeafHelp(args[1:], printInitHelp, stdout, stderr)
	case "use":
		return printLeafHelp(args[1:], printUseHelp, stdout, stderr)
	case "list", "ls":
		return printLeafHelp(args[1:], printListHelp, stdout, stderr)
	case "sync":
		return printLeafHelp(args[1:], printSyncHelp, stdout, stderr)
	case "unsync":
		return printLeafHelp(args[1:], printUnsyncHelp, stdout, stderr)
	case "handoff", "memory":
		return runHandoffHelp(args[1:], stdout, stderr)
	case "project", "proj":
		return runProjectHelp(args[1:], stdout, stderr)
	case "learn":
		return printLeafHelp(args[1:], printLearnHelp, stdout, stderr)
	case "forget":
		return printLeafHelp(args[1:], printForgetHelp, stdout, stderr)
	case "replace":
		return printLeafHelp(args[1:], printReplaceHelp, stdout, stderr)
	case "pull":
		return printLeafHelp(args[1:], printPullHelp, stdout, stderr)
	case "push":
		return printLeafHelp(args[1:], printPushHelp, stdout, stderr)
	case "status":
		return printLeafHelp(args[1:], printStatusHelp, stdout, stderr)
	case "validate":
		return printLeafHelp(args[1:], printValidateHelp, stdout, stderr)
	case "compile":
		return printLeafHelp(args[1:], printCompileHelp, stdout, stderr)
	case "mcp":
		return printLeafHelp(args[1:], printMCPHelp, stdout, stderr)
	case "version":
		return printLeafHelp(args[1:], printVersionHelp, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printLeafHelp(rest []string, printer func(io.Writer), stdout, stderr io.Writer) int {
	if len(rest) > 0 && !isHelpFlag(rest[0]) {
		fmt.Fprintf(stderr, "unknown help topic %q\n\n", strings.Join(rest, " "))
		printer(stderr)
		return 2
	}
	printer(stdout)
	return 0
}

func runHandoffHelp(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || isHelpFlag(args[0]) {
		printHandoffHelp(stdout)
		return 0
	}
	switch args[0] {
	case "show":
		return printLeafHelp(args[1:], printHandoffShowHelp, stdout, stderr)
	case "save":
		return printLeafHelp(args[1:], printHandoffSaveHelp, stdout, stderr)
	case "note":
		return printLeafHelp(args[1:], printHandoffNoteHelp, stdout, stderr)
	case "clear":
		return printLeafHelp(args[1:], printHandoffClearHelp, stdout, stderr)
	case "path":
		return printLeafHelp(args[1:], printHandoffPathHelp, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: unknown handoff subcommand %q\n\n", args[0])
		printHandoffHelp(stderr)
		return 2
	}
}

func runProjectHelp(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || isHelpFlag(args[0]) {
		printProjectHelp(stdout)
		return 0
	}
	switch args[0] {
	case "list", "ls":
		return printLeafHelp(args[1:], printProjectListHelp, stdout, stderr)
	case "init":
		return printLeafHelp(args[1:], printProjectInitHelp, stdout, stderr)
	case "show":
		return printLeafHelp(args[1:], printProjectShowHelp, stdout, stderr)
	case "path":
		return printLeafHelp(args[1:], printProjectPathHelp, stdout, stderr)
	case "status":
		return printLeafHelp(args[1:], printProjectStatusHelp, stdout, stderr)
	case "note":
		return printLeafHelp(args[1:], printProjectNoteHelp, stdout, stderr)
	case "decide":
		return printLeafHelp(args[1:], printProjectDecideHelp, stdout, stderr)
	case "plan":
		return printLeafHelp(args[1:], printProjectPlanHelp, stdout, stderr)
	case "style":
		if len(args) > 1 && !isHelpFlag(args[1]) {
			switch strings.ToLower(args[1]) {
			case "list", "show", "add", "learn", "replace", "forget", "remove":
				printProjectStyleHelp(stdout)
				return 0
			default:
				fmt.Fprintf(stderr, "error: unknown style subcommand %q\n\n", args[1])
				printProjectStyleHelp(stderr)
				return 2
			}
		}
		printProjectStyleHelp(stdout)
		return 0
	case "export":
		return printLeafHelp(args[1:], printProjectExportHelp, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: unknown project subcommand %q\n\n", args[0])
		printProjectHelp(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `relic — Git-first personal AI engineering brain & skill manager

Usage:
  relic <command> [arguments]

Brain Setup & Sync:
  init       Scaffold a new brain from starter-brain or an existing source
  use        Clone, update, or activate a brain repository
  list       List registered brains (alias: ls)
  sync       Sync rules, skills, and project memory into coding agents
  unsync     Remove Relic-managed blocks, skills, and exclude entries

Coding Style:
  learn      Append a coding-style rule to STYLE.md and commit locally
  replace    Replace a matching rule in STYLE.md
  forget     Remove a matching rule from STYLE.md

Project Memory & Handoff:
  handoff    Manage local cross-agent memory in .relic/memory.md (alias: memory)
  project    Manage shared brain-backed project memory (alias: proj)

Repository & Tooling:
  pull       Preview or pull incoming commits for the active brain
  push       Push local brain commits to the Git remote
  status     Show active brain details, pinned commit, rules, and skills
  validate   Validate AGENTS.md, STYLE.md, skills, and project memory
  compile    Compile brain-full.md, llms.txt, profiles, and project bundles
  mcp        Run the local stdio MCP server (read-only by default)
  version    Print the Relic CLI version

Run 'relic help <command>' or 'relic <command> --help' for flags and details.
`)
}

func printInitHelp(w io.Writer) {
	fmt.Fprint(w, `Scaffold a new Relic brain directory from the embedded starter blueprint or a source.

Usage:
  relic init [dir] [flags]

Arguments:
  dir                    Target directory to initialize (default: ".")

Flags:
  --from <source>        Copy blueprint from a GitHub URL, owner/repo[@branch],
                         or local path (default: embedded starter-brain)
  -b, --branch <name>    Branch to use when copying from --from
  -h, --help             Show this help message
`)
}

func printUseHelp(w io.Writer) {
	fmt.Fprint(w, `Clone a remote GitHub brain or register a local clone as the active brain.

Usage:
  relic use <source> [flags]

Arguments:
  source                 GitHub URL, owner/repo[@branch], or local directory path

Flags:
  -b, --branch <name>    Branch to clone or switch to
  --refresh              Pull latest commits from origin for a cached remote brain
  -h, --help             Show this help message
`)
}

func printListHelp(w io.Writer) {
	fmt.Fprint(w, `List all registered Relic brains (* marks the active brain).

Usage:
  relic list (alias: ls)

Flags:
  -h, --help             Show this help message
`)
}

func printSyncHelp(w io.Writer) {
	fmt.Fprint(w, `Sync brain instructions, skills, and optional project memory into coding agents.

Usage:
  relic sync [flags]

Flags:
  --project              Sync into the current project directory (default)
  -g, --global           Sync into global user agent directories
  --agents <list>        Comma-separated targets: claude, cursor, codex,
                         antigravity, all (default), or gemini (alias: antigravity)
  --profile <name>       Only sync skills tagged with this profile
  --project-name <slug>  Override auto-detected project memory slug
  --no-project-memory    Skip injecting projects/<slug>/ memory
  --exclude              Hide synced project files in .git/info/exclude
  --force                Overwrite existing unmanaged skill directories
  --allow-scripts        Include scripts/ and executable files from skills
  --dry-run              Preview sync actions without writing files
  --source <source>      Override active brain (GitHub URL, owner/repo[@b], path)
  -b, --branch <name>    Branch override for --source
  --refresh              Pull latest commits from origin before syncing
  -h, --help             Show this help message
`)
}

func printUnsyncHelp(w io.Writer) {
	fmt.Fprint(w, `Remove Relic-managed instruction blocks, marked skill dirs, and exclude entries.

Usage:
  relic unsync [flags]

Flags:
  --project              Unsync from the current project directory (default)
  -g, --global           Unsync from global user agent directories
  --agents <list>        Comma-separated targets: claude, cursor, codex,
                         antigravity, all (default), or gemini (alias: antigravity)
  --dry-run              Preview removals without modifying files
  -h, --help             Show this help message
`)
}

func printLearnHelp(w io.Writer) {
	fmt.Fprint(w, `Append a single-line coding-style rule to the active brain's STYLE.md.

Usage:
  relic learn [flags] "<rule>"

Flags:
  -s, --section <name>   Section heading in STYLE.md (default: "General")
  -h, --help             Show this help message
`)
}

func printForgetHelp(w io.Writer) {
	fmt.Fprint(w, `Remove a uniquely matching coding-style rule from the active brain's STYLE.md.

Usage:
  relic forget "<rule-or-match>"

Arguments:
  rule-or-match          Exact rule text or unique case-insensitive substring

Flags:
  -h, --help             Show this help message
`)
}

func printReplaceHelp(w io.Writer) {
	fmt.Fprint(w, `Replace a uniquely matching coding-style rule in the active brain's STYLE.md.

Usage:
  relic replace [flags] "<old-match>" "<new-rule>"

Flags:
  -s, --section <name>   Move the updated rule into this section
                         (default: replace in place)
  -h, --help             Show this help message
`)
}

func printPullHelp(w io.Writer) {
	fmt.Fprint(w, `Preview or pull incoming Git updates for the active brain.

Usage:
  relic pull [flags]

Flags:
  --dry-run              Preview incoming commits and diff stat without pulling
  -h, --help             Show this help message
`)
}

func printPushHelp(w io.Writer) {
	fmt.Fprint(w, `Push local commits from the active brain repository to its Git remote.

Usage:
  relic push

Flags:
  -h, --help             Show this help message
`)
}

func printStatusHelp(w io.Writer) {
	fmt.Fprint(w, `Show the active brain's path, branch, pinned commit, style budget, and skills.

Usage:
  relic status

Flags:
  -h, --help             Show this help message
`)
}

func printValidateHelp(w io.Writer) {
	fmt.Fprint(w, `Validate AGENTS.md, optional STYLE.md, skills/*/SKILL.md, and projects/*/.

Usage:
  relic validate [dir]

Arguments:
  dir                    Brain directory to validate (default: active brain)

Flags:
  -h, --help             Show this help message
`)
}

func printCompileHelp(w io.Writer) {
	fmt.Fprint(w, `Compile brain-full.md, llms.txt, profiles/*.md, and projects/*.md bundles.

Usage:
  relic compile [dir] [flags]

Arguments:
  dir                    Brain directory to compile (default: active brain)

Flags:
  -o, --out <dir>        Output directory for compiled files (default: "dist")
  -h, --help             Show this help message
`)
}

func printMCPHelp(w io.Writer) {
	fmt.Fprint(w, `Run the local stdio MCP server for coding agents (read-only by default).

Usage:
  relic mcp [flags]

Flags:
  --source <source>      Default brain (GitHub URL, owner/repo[@branch], or path)
  -b, --branch <name>    Default branch override for --source
  --allow-writes         Expose write tools for STYLE.md and project memory
                         (default: read-only, 7 tools; 12 tools with writes)
  -h, --help             Show this help message
`)
}

func printVersionHelp(w io.Writer) {
	fmt.Fprint(w, `Print the Relic CLI version.

Usage:
  relic version (aliases: -v, --version)

Flags:
  -h, --help             Show this help message
`)
}

func printHandoffHelp(w io.Writer) {
	fmt.Fprint(w, `Manage local cross-agent handoff memory in .relic/memory.md.

Usage:
  relic handoff [subcommand] [flags]   (alias: memory)

Subcommands:
  show       Print .relic/memory.md (default when no subcommand is given)
  save       Write a structured handoff snapshot to .relic/memory.md
  note       Append a single note to a section in .relic/memory.md
  clear      Remove .relic/memory.md
  path       Print the resolved path to .relic/memory.md

Run 'relic help handoff <subcommand>' for flags and details.
`)
}

func printHandoffShowHelp(w io.Writer) {
	fmt.Fprint(w, `Display the current project's .relic/memory.md handoff file.

Usage:
  relic handoff show [flags]

Flags:
  --dir <path>           Project directory (default: current working directory)
  -h, --help             Show this help message
`)
}

func printHandoffSaveHelp(w io.Writer) {
	fmt.Fprint(w, `Save a structured cross-agent handoff snapshot to .relic/memory.md.

Usage:
  relic handoff save [flags] ["<goal>"]

Flags:
  --goal <text>          Current task or goal (also accepted as positional text)
  --decision <text>      Add a decision/context bullet (repeatable)
  --done <text>          Add a completed item bullet (repeatable)
  --next <text>          Add a next-step bullet (repeatable)
  --blocker <text>       Add a blocker/note bullet (repeatable)
  --agent <name>         Agent saving this handoff (e.g. claude, cursor, codex)
  --dir <path>           Project directory (default: current working directory)
  --track                Keep .relic/memory.md tracked in git instead of excluded
  --sync                 Immediately sync updated memory into agent files
  -h, --help             Show this help message
`)
}

func printHandoffNoteHelp(w io.Writer) {
	fmt.Fprint(w, `Append a note to a section in .relic/memory.md.

Usage:
  relic handoff note [flags] "<text>"

Flags:
  -s, --section <name>   Target section (default: "next"). Accepted aliases:
                         goal (current goal, current_goal),
                         decisions (decision, context), done (completed),
                         next (next steps, next_steps, todo),
                         blockers (blocker, notes)
  --agent <name>         Agent saving this note
  --dir <path>           Project directory (default: current working directory)
  --track                Keep .relic/memory.md tracked in git instead of excluded
  --sync                 Immediately sync updated memory into agent files
  -h, --help             Show this help message
`)
}

func printHandoffClearHelp(w io.Writer) {
	fmt.Fprint(w, `Delete .relic/memory.md from the project directory.

Usage:
  relic handoff clear [flags]

Flags:
  --dir <path>           Project directory (default: current working directory)
  -h, --help             Show this help message
`)
}

func printHandoffPathHelp(w io.Writer) {
	fmt.Fprint(w, `Print the resolved path to .relic/memory.md.

Usage:
  relic handoff path [flags]

Flags:
  --dir <path>           Project directory (default: current working directory)
  -h, --help             Show this help message
`)
}

func printProjectHelp(w io.Writer) {
	fmt.Fprint(w, `Manage brain-backed shared project memory under projects/<slug>/.

Usage:
  relic project [subcommand] [flags]   (alias: proj)

Subcommands:
  list       List projects in the active brain (alias: ls)
  init       Initialize STATUS.md, PLAN.md, DECISIONS.md, and STYLE.md
  show       Print project memory (default when no subcommand is given)
  path       Print the resolved projects/<slug>/ directory path
  status     Show or update STATUS.md
  note       Append a note to a section in STATUS.md
  decide     Append a timestamped decision to DECISIONS.md
  plan       Show, replace, or append to PLAN.md
  style      Manage project-specific coding style rules in STYLE.md
  export     Export a paste-ready handoff bundle for web chats

Run 'relic help project <subcommand>' for flags and details.
`)
}

func printProjectListHelp(w io.Writer) {
	fmt.Fprint(w, `List shared project folders under projects/ in the active brain.

Usage:
  relic project list [flags]   (alias: ls)

Flags:
  --dir <path>           Local directory used to mark the current project (*)
  -h, --help             Show this help message
`)
}

func printProjectInitHelp(w io.Writer) {
	fmt.Fprint(w, `Initialize projects/<slug>/ files in the active brain and commit locally.

Usage:
  relic project init [flags]

Flags:
  --project <slug>       Project slug override (default: auto-detected from git/dir)
  --dir <path>           Local directory used for slug detection (default: ".")
  --push                 Push the local brain commit to its Git remote
  -h, --help             Show this help message
`)
}

func printProjectShowHelp(w io.Writer) {
	fmt.Fprint(w, `Display shared project memory from projects/<slug>/ in the active brain.

Usage:
  relic project show [flags]

Flags:
  --project <slug>       Project slug override (default: auto-detected from git/dir)
  --dir <path>           Local directory used for slug detection (default: ".")
  --file <name>          Show one file: status, plan, decisions (alias: decision),
                         style, or exact filename (e.g. STATUS.md)
  -h, --help             Show this help message
`)
}

func printProjectPathHelp(w io.Writer) {
	fmt.Fprint(w, `Print the resolved projects/<slug>/ path inside the active brain.

Usage:
  relic project path [flags]

Flags:
  --project <slug>       Project slug override (default: auto-detected from git/dir)
  --dir <path>           Local directory used for slug detection (default: ".")
  -h, --help             Show this help message
`)
}

func printProjectStatusHelp(w io.Writer) {
	fmt.Fprint(w, `Show or update projects/<slug>/STATUS.md in the active brain.

Usage:
  relic project status [flags]

Flags:
  --project <slug>       Project slug override (default: auto-detected from git/dir)
  --dir <path>           Local directory used for slug/branch detection (default: ".")
  --goal <text>          Set current goal (triggers write)
  --decision <text>      Add a decision/context bullet (repeatable, triggers write)
  --done <text>          Add a completed item bullet (repeatable, triggers write)
  --next <text>          Add a next-step bullet (repeatable, triggers write)
  --blocker <text>       Add a blocker/note bullet (repeatable, triggers write)
  --agent <name>         Agent saving this status update
  --push                 Push the local brain commit to its Git remote
  -h, --help             Show this help message
`)
}

func printProjectNoteHelp(w io.Writer) {
	fmt.Fprint(w, `Append a note to a section in projects/<slug>/STATUS.md.

Usage:
  relic project note [flags] "<text>"

Flags:
  --project <slug>       Project slug override (default: auto-detected from git/dir)
  --dir <path>           Local directory used for slug/branch detection (default: ".")
  -s, --section <name>   Target section (default: "next"). Accepted aliases:
                         goal (current goal, current_goal),
                         decisions (decision, context), done (completed),
                         next (next steps, next_steps, todo),
                         blockers (blocker, notes)
  --agent <name>         Agent saving this note
  --push                 Push the local brain commit to its Git remote
  -h, --help             Show this help message
`)
}

func printProjectDecideHelp(w io.Writer) {
	fmt.Fprint(w, `Append a timestamped decision to projects/<slug>/DECISIONS.md.

Usage:
  relic project decide [flags] "<text>"

Flags:
  --project <slug>       Project slug override (default: auto-detected from git/dir)
  --dir <path>           Local directory used for slug detection (default: ".")
  --agent <name>         Agent recording this decision
  --push                 Push the local brain commit to its Git remote
  -h, --help             Show this help message
`)
}

func printProjectPlanHelp(w io.Writer) {
	fmt.Fprint(w, `Show, replace, or append to projects/<slug>/PLAN.md.

Usage:
  relic project plan [flags] ["<text>"]

Flags:
  --project <slug>       Project slug override (default: auto-detected from git/dir)
  --dir <path>           Local directory used for slug detection (default: ".")
  -f, --file <path>      Read plan Markdown content from a local file
  --append               Append to existing PLAN.md instead of replacing
  --push                 Push the local brain commit to its Git remote
  -h, --help             Show this help message
`)
}

func printProjectStyleHelp(w io.Writer) {
	fmt.Fprint(w, `Manage project-specific coding-style rules in projects/<slug>/STYLE.md.

Usage:
  relic project style [list] [flags]
  relic project style add [flags] "<rule>"
  relic project style replace [flags] "<old-match>" "<new-rule>"
  relic project style forget [flags] "<rule-or-match>"

Subcommands:
  list       Show project style rules (default; alias: show)
  add        Append a rule to projects/<slug>/STYLE.md (alias: learn)
  replace    Replace a uniquely matching rule
  forget     Remove a uniquely matching rule (alias: remove)

Flags:
  --project <slug>       Project slug override (default: auto-detected from git/dir)
  --dir <path>           Local directory used for slug detection (default: ".")
  -s, --section <name>   Section heading (default: "General" for add;
                         keep in place for replace unless specified)
  --push                 Push the local brain commit to its Git remote
  -h, --help             Show this help message
`)
}

func printProjectExportHelp(w io.Writer) {
	fmt.Fprint(w, `Export a paste-ready Markdown bundle of brain + project memory.

Usage:
  relic project export [flags]

Flags:
  --project <slug>       Project slug override (default: auto-detected from git/dir)
  --dir <path>           Local directory used for slug detection (default: ".")
  --project-only         Omit global AGENTS.md and STYLE.md from the bundle
  -o, --out <file>       Write the exported bundle to a file
  --copy                 Copy the exported bundle to the system clipboard
  -h, --help             Show this help message
`)
}
