# Relic — Complete Command Reference

A single-page cheatsheet of every `relic` CLI command, flag, environment variable, MCP tool, and common workflow recipe.

---

## Quick Command Matrix

| Command | Synopsis | Default / Aliases |
| :--- | :--- | :--- |
| `init` | `relic init [dir] [--from <url\|path>] [--branch <b>]` | `dir` defaults to `.`; `-b` alias for `--branch` |
| `use` | `relic use <url \| owner/repo[@b] \| path> [--branch <b>] [--refresh]` | `-b` alias for `--branch` |
| `list` | `relic list` | Alias: `ls`; lists registered brains (`*` marks active) |
| `sync` | `relic sync [--project \| --global] [--agents <list>] [--profile <p>] [--project-name <n>] [--no-project-memory] [--exclude] [--force] [--allow-scripts] [--dry-run] [--source <s>] [--branch <b>] [--refresh]` | `--project` default; `-g` for `--global`; `-b` for `--branch`; `--agents` defaults to `all` |
| `unsync` | `relic unsync [--project \| --global] [--agents <list>] [--dry-run]` | `--project` default; `-g` for `--global`; removes only `.relic-managed` dirs & unmodified `relic.mdc` |
| `handoff` | `relic handoff [show\|save\|note\|clear\|path] [...]` | Alias: `memory`; default subcommand: `show` |
| `project` | `relic project [list\|init\|show\|path\|status\|note\|decide\|plan\|style\|export] [...]` | Alias: `proj`; manages `<brain>/projects/<slug>/` |
| `skill` | `relic skill [init\|list\|add\|update\|remove] [...]` | Alias: `skills`; manages `skills/<name>/` and `<brain>/skills-lock.json` |
| `learn` | `relic learn [--section <name>] "<rule>"` | `-s` alias for `--section` (default: `General`) |
| `replace` | `relic replace [--section <name>] "<old-match>" "<new-rule>"` | `-s` moves updated rule to `<name>`; omit to replace in place |
| `forget` | `relic forget "<rule-or-match>"` | Exact or unique substring match |
| `pull` | `relic pull [--dry-run]` | Fetches, prints commit log + diff stat, and fast-forwards (unless `--dry-run`) |
| `push` | `relic push` | Pushes local commits in active brain to remote |
| `status` | `relic status` | Shows active brain, branch, origin, pinned SHA, style budget, skills, and projects |
| `validate` | `relic validate [dir]` | Defaults to active brain if `[dir]` omitted |
| `compile` | `relic compile [dir] [--out <dir>]` | Defaults to active brain; `-o` alias for `--out` (default: `dist`); emits `brain-full.md`, `llms.txt`, `profiles/*.md`, `projects/*.md` |
| `mcp` | `relic mcp [--source <url\|path>] [--branch <b>] [--allow-writes]` | `-b` alias for `--branch`; read-only over `stdin`/`stdout` unless `--allow-writes` |
| `version` | `relic version` | Aliases: `-v`, `--version` |
| `help` | `relic help` / `relic --help` / `relic <cmd> --help` | `-h` / `--help` |

---

## Install & Build

```bash
# Install via Go (Go 1.25+ & Git)
go install github.com/NCG77/relic/engine/cmd/relic@latest

# Build locally (macOS / Linux)
cd engine && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o relic ./cmd/relic
```

```powershell
# Build locally (Windows PowerShell)
cd engine
$env:CGO_ENABLED = "0"
go build -trimpath -ldflags="-s -w" -o relic.exe ./cmd/relic
Remove-Item Env:CGO_ENABLED

# Verify install
relic --help
```

---

## Brain Setup & Switching

### `relic init`
Scaffold a new personal brain repository from the embedded `starter-brain/` blueprint (works offline) or copy from another repo/branch.

```bash
relic init my-brain
relic init .
relic init my-brain --from https://github.com/NCG77/relic
relic init work-brain --from owner/my-brain --branch work
relic init work-brain --from owner/my-brain -b work
```

### `relic use`
Register a local clone or clone a public GitHub repo (**stays pinned** at the cloned commit — no silent auto-pull).

```bash
# Local brain repo
relic use ./my-brain
relic use ./my-brain --branch work

# Public GitHub repo (auto-detects starter-brain/ when root has no AGENTS.md)
relic use https://github.com/NCG77/relic

# Specific branch (inline or flag)
relic use NCG77/relic@personal
relic use NCG77/relic --branch personal

# Specific branch + subpath inside a repo
relic use https://github.com/owner/repo/tree/work/my-brain

# SSH URL
relic use git@github.com:owner/my-brain.git

# Explicitly pull latest updates from origin
relic use NCG77/relic@personal --refresh
```

**Supported source formats:** `https://github.com/<owner>/<repo>[.git]`, `https://github.com/<owner>/<repo>/tree/<branch>[/<subpath>]`, `git@github.com:<owner>/<repo>[.git]`, `<owner>/<repo>[@<branch>]`, and local directory paths. (`http://`, `ext::`, `fd::`, `git::`, and non-GitHub hosts are rejected.)

### `relic status` / `relic pull` / `relic push`

```bash
relic status           # Inspect active brain path, branch, origin, pinned SHA, style rules & budget, skills, projects
relic list             # List all registered brains (* marks active; alias: ls)
relic version          # Print Relic CLI version (-v, --version)
relic pull --dry-run   # Fetch & print incoming commits + diff stat without applying
relic pull             # Fetch, print incoming commits + diff stat, and fast-forward
relic push             # Push local STYLE.md commits to origin
```

---

## Agent Sync & Cleanup

### `relic sync`
Writes merged `AGENTS.md` + `STYLE.md` + active `skills/` (skipping `disable-model-invocation: true` skills) to coding agent directories.

```bash
# Sync into current project (Claude Code, Cursor, Codex, Antigravity)
relic sync --project

# Stealth mode for team/work repos: hides synced paths in .git/info/exclude (does not edit .gitignore)
relic sync --project --exclude

# Sync globally into user home agent folders
relic sync --global
relic sync -g

# Target specific agents (claude, cursor, codex, antigravity, gemini, all)
relic sync --project --agents claude,cursor
relic sync --project --agents gemini

# Sync only skills belonging to a profile
relic sync --project --exclude --profile ui
relic sync --project --exclude --profile planning
relic sync --project --exclude --profile security
relic sync --project --exclude --profile review

# Preview exact sync writes, skips, and exclude entries without modifying disk
relic sync --project --exclude --dry-run

# Explicitly overwrite existing unmanaged skill dirs with the same name
relic sync --project --force

# Explicitly copy scripts/ and executable/script files from skills (skipped by default)
relic sync --project --allow-scripts

# Override shared project memory slug or disable injection for this sync
relic sync --project --project-name my-app
relic sync --project --no-project-memory

# One-off sync from another repo/branch without switching active brain
relic sync --project --exclude --source NCG77/relic --branch personal --refresh
```

| Agent Flag | `--project` Targets | `--global` Targets |
| :--- | :--- | :--- |
| `claude` | `CLAUDE.md`, `.claude/skills/<name>/` | `~/.claude/CLAUDE.md`, `~/.claude/skills/<name>/` |
| `cursor` | `.cursor/rules/relic.mdc`, `.cursor/skills/<name>/` | `~/.cursor/skills/<name>/` |
| `codex` | `AGENTS.md`, `.agents/skills/<name>/` | `~/.codex/AGENTS.md`, `~/.agents/skills/<name>/` |
| `antigravity` (alias: `gemini`) | `AGENTS.md`, `.agents/skills/<name>/` | `~/.gemini/GEMINI.md`, `~/.gemini/config/skills/<name>/` |

### `relic unsync`
Removes Relic-managed `<!-- relic:start --> ... <!-- relic:end -->` blocks (deleting files only if emptied), Cursor's `.cursor/rules/relic.mdc` (only if its SHA-256 hash matches `file_hashes` in `sync-state.json`), skill folders tracked in `$RELIC_HOME/sync-state.json` that still carry `.relic-managed`, and Relic's `# relic:start ... # relic:end` block in `.git/info/exclude` (in `--project` scope).

```bash
relic unsync --project --dry-run
relic unsync --project
relic unsync --global
relic unsync --project --agents claude,cursor
```

---

## Cross-Agent Project Memory (`relic handoff` / `relic memory`)

Stores structured handoff state in `<project>/.relic/memory.md` (`0600` atomic write, `5 MiB` cap, symlinks rejected). Hidden in `.git/info/exclude` via `# relic:memory:start` / `# relic:memory:end` unless `--track` is passed.

```bash
# Show current project memory (default subcommand)
relic handoff
relic handoff show [--dir <path>]

# Save a structured handoff snapshot (flags are repeatable for lists)
relic handoff save \
  [--goal "..."] \
  [--decision "..."] \
  [--done "..."] \
  [--next "..."] \
  [--blocker "..."] \
  [--agent <name>] \
  [--dir <path>] \
  [--track] \
  [--sync]

# Quick goal shorthand (positional text used as goal when --goal is omitted)
relic handoff save "Finish OAuth callback refactor"

# Append a single-line bullet to a section (-s defaults to "Next Steps")
relic handoff note [--section <name>] [--agent <name>] [--dir <path>] [--track] [--sync] "<text>"

# Print absolute path to <project>/.relic/memory.md
relic handoff path [--dir <path>]

# Delete .relic/memory.md (and .relic/ if empty) and remove its .git/info/exclude block
relic handoff clear [--dir <path>]
```

- **Sections & aliases** (`--section` / `-s`, case-insensitive): `goal` (`current goal`, `current_goal`), `decision` (`decisions`, `context`), `done` (`completed`), `next` (`next steps`, `next_steps`, `todo`, default), `blocker` (`blockers`, `notes`). Custom heading names are kept as-is.
- **Line sanitization**: Bullet items must be single-line without `\r`, `\n`, or NUL bytes (leading `- ` / `* ` markers are stripped). Goal text rejects NUL bytes.
- **`--track`**: Opts out of `.git/info/exclude` (and removes any existing Relic memory exclude block).
- **`--sync`**: Immediately runs `relic sync --project` on `--dir` for all default agents, embedding `.relic/memory.md` inside the synced instruction block.
- **Automatic sync injection**: When `<project>/.relic/memory.md` exists, `relic sync --project` appends it inside `<!-- relic:start --> ... <!-- relic:end -->` in `AGENTS.md`, `CLAUDE.md`, and `.cursor/rules/relic.mdc`. Projects without it are unchanged.

---

## Shared Project Memory (`relic project` / `relic proj`)

Stores Git-versioned project context inside the active Relic brain repo at `projects/<project>/` across four modular files: `STATUS.md`, `PLAN.md`, `DECISIONS.md`, and `STYLE.md`. The `<project>` slug is auto-detected from Git `origin` repo name (or folder basename) and can be overridden with `--project <name>`. All mutations auto-commit locally (pass `--push` to push immediately).

```bash
relic project list [--dir <path>]
relic project init [--project <name>] [--dir <path>] [--push]
relic project show [--project <name>] [--dir <path>] [--file status|plan|decisions|style]
relic project path [--project <name>] [--dir <path>]
relic project status [--project <name>] [--dir <path>] [--goal "..."] [--decision "..."] [--done "..."] [--next "..."] [--blocker "..."] [--agent <name>] [--push]
relic project note [--project <name>] [--dir <path>] [--section <name>] [--agent <name>] [--push] "<text>"
relic project decide [--project <name>] [--dir <path>] [--agent <name>] [--push] "<text>"
relic project plan [--project <name>] [--dir <path>] [--file <path>] [--append] [--push] ["<text>"]
relic project style [list|add|replace|forget] [--project <name>] [--dir <path>] [--section <name>] [--push] ...
relic project export [--project <name>] [--dir <path>] [--project-only] [--out <file>] [--copy]
```

- **`relic sync --project`**: Automatically injects `<brain>/projects/<project>/` after `AGENTS.md` + `STYLE.md` and before local `.relic/memory.md` (opt out with `--no-project-memory`, override slug with `--project-name <name>`).
- **`relic compile`**: Emits `dist/projects/<project>.md` (full brain + project handoff bundle) and indexes them under `## Projects` in `dist/llms.txt`.

---

## Skill Management (`relic skill` / `relic skills`)

Scaffold, install, list, update, and remove individual skills inside the active brain (`skills/<name>/SKILL.md`), with upstream provenance tracked in `<brain>/skills-lock.json`. All mutations auto-commit locally in Git brains (pass `--push` to push immediately).

```bash
# Scaffold a new local skill under skills/<name>/SKILL.md
relic skill init <name> [--description <text>] [--profile <slug>] [--license <id>] [--push]

# List discovered skills with profiles, descriptions, and lockfile provenance (alias: ls)
relic skill list

# Install one or more skills from a GitHub repo, tree subpath, or local directory
relic skill add <source> [--skill <name>...] [--branch <branch>] [--force] [--push]

# Preview or apply upstream updates for tracked skills (protects locally edited skills unless --force)
relic skill update [<name> | --all] [--dry-run] [--force] [--push]

# Remove a skill directory and clean its skills-lock.json entry (alias: rm)
relic skill remove <name> [--push]
```

- **Supported source layouts**: Root `SKILL.md`, `skills/<name>/SKILL.md`, or an explicit GitHub `/tree/<branch>/<subpath>` URL. Remote clones are cached under `~/.relic/skill-sources/` (`0700` permissions) and `.git` metadata is never copied into the brain.
- **`skills-lock.json` fields**: Records `version`, and per-skill `source`, `clone_url`, `branch`, `subpath`, `commit_sha`, `content_hash` (`sha256:...`), and `installed_at`.
- **Security**: Enforces GitHub-only remote transports (`https://github.com`, `git@github.com:`, or local paths), `os.Root` path confinement, symlink rejection, and Agent Skills Spec validation before modifying the brain. `relic sync` continues to skip `scripts/` and executables by default.

---

## Coding Style Memory (`STYLE.md`)

All commands write atomically and create a local `git commit` when inside a Git repository. `relic learn` prints soft budget warnings above **40 rules** or **100 lines**.

```bash
# Append a rule (defaults to ## General)
relic learn "Prefer early returns over deeply nested conditionals."

# Append under a specific ## section
relic learn --section "Error Handling" "Always wrap errors with %w and actionable context."
relic learn -s "UI & Visual Design" "Prefer subtle 1px borders over heavy drop shadows."

# Replace an existing rule (requires exact or unique substring match)
relic replace "Prefer early returns" "Use guard clauses with early returns."

# Replace and move to a different section
relic replace --section "General" "guard clauses" "Keep control flow flat with guard clauses."

# Remove a rule (requires exact or unique substring match)
relic forget "Keep control flow flat"
```

---

## Validate & Compile

```bash
# Validate active brain
relic validate

# Validate a specific directory (auto-detects starter-brain/ when root has no AGENTS.md)
relic validate ./my-brain
relic validate .

# Compile static bundles: brain-full.md, llms.txt (with ## Projects), profiles/*.md, projects/*.md
relic compile
relic compile ./my-brain --out dist
relic compile ./my-brain -o build/brain
```

---

## Local Stdio MCP Server (`relic mcp`)

```bash
# Serve active brain over stdin/stdout (read-only by default: 7 tools)
relic mcp

# Opt into write tools (12 tools: STYLE.md rules + save_project_memory + save_project_context)
relic mcp --allow-writes

# Pin default source and branch
relic mcp --source NCG77/relic --branch personal
relic mcp --source ./my-brain -b work
```

### MCP Client Configuration JSON

```json
{
  "mcpServers": {
    "relic": {
      "command": "relic",
      "args": ["mcp", "--source", "NCG77/relic", "--branch", "personal"]
    }
  }
}
```

*(On Windows, if `relic.exe` is not on `PATH`, set `"command"` to the full executable path, e.g. `"C:\\Users\\you\\go\\bin\\relic.exe"`.)*

### MCP Tools

| Tool | Mode | Arguments | Behavior |
| :--- | :--- | :--- | :--- |
| `get_style` | Read (default) | `source?`, `branch?`, `refresh?` | Returns merged `AGENTS.md` + `STYLE.md` (with budget warnings if exceeded). |
| `list_skills` | Read (default) | `source?`, `branch?`, `refresh?` | Lists skill names, descriptions, profiles, and manual-only flags. |
| `load_skill` | Read (default) | `skill_name`, `source?`, `branch?`, `refresh?` | Returns full `SKILL.md` instructions (symlink- & size-guarded). |
| `load_profile` | Read (default) | `profile`, `source?`, `branch?`, `refresh?` | Returns merged instructions + all active skills matching `<profile>`. |
| `get_project_memory` | Read (default) | `project_dir?` | Loads `<project_dir>/.relic/memory.md` (defaults to current working directory). |
| `list_projects` | Read (default) | `source?`, `branch?`, `refresh?` | Lists shared project memory folders under `projects/<project>/` in the brain repo. |
| `get_project_context` | Read (default) | `project?`, `project_dir?`, `file?`, `include_brain?`, `source?`, `branch?`, `refresh?` | Loads `projects/<project>/` (`STATUS.md`, `PLAN.md`, `DECISIONS.md`, `STYLE.md`; project-only unless `include_brain: true`). |
| `save_style_rule` | `--allow-writes` | `rule`, `section?` | Appends a single-line rule to `STYLE.md` and commits locally. |
| `replace_style_rule` | `--allow-writes` | `old_match`, `new_rule`, `section?` | Replaces a uniquely matching rule in `STYLE.md` and commits locally. |
| `forget_style_rule` | `--allow-writes` | `match` | Removes a uniquely matching rule from `STYLE.md` and commits locally. |
| `save_project_memory` | `--allow-writes` | `project_dir?`, `goal?`, `decisions?`, `completed?`, `next_steps?`, `blockers?`, `agent?`, `track?` | Saves a handoff snapshot to `.relic/memory.md` (hidden in `.git/info/exclude` unless `track: true`). |
| `save_project_context` | `--allow-writes` | `project?`, `project_dir?`, `goal?`, `status_decisions?`, `completed?`, `next_steps?`, `blockers?`, `decisions?`, `plan?`, `plan_append?`, `style_rules?`, `style_section?`, `agent?` | Updates `projects/<project>/` in the active brain and commits locally. |

*(Brain write tools — `save_style_rule`, `replace_style_rule`, `forget_style_rule`, and `save_project_context` — always target the server's configured `--source`/`--branch` or active brain — never an arbitrary per-call override.)*

---

## Environment Variables & Local Files

| Variable / Path | Purpose |
| :--- | :--- |
| `RELIC_HOME` | Override Relic config and cache directory (defaults to `~/.relic`). |
| `$RELIC_HOME/config.json` | Active brain pointer, registered brains, and last pull timestamps (`0600` perms). |
| `$RELIC_HOME/sync-state.json` | Tracks Relic-synced files and skill dirs for surgical `unsync` (`0600` perms). |
| `$RELIC_HOME/brains/<owner>/<repo>[@<key>]` | Pinned shallow clones of remote GitHub brain repos (updated only via `relic pull` / `--refresh`). |
| `<project>/.relic/memory.md` | Cross-agent project handoff state (`0600` perms; excluded via `.git/info/exclude` unless `--track`). |
| `<brain>/projects/<slug>/` | Shared, Git-versioned project memory (`STATUS.md`, `PLAN.md`, `DECISIONS.md`, `STYLE.md`). |

---

## Common Recipes

### Resume on Claude / ChatGPT When Your Agent Limit Expires
```bash
# Save live status + push to your brain repo
relic project status --agent antigravity --goal "Finish OAuth callback" --next "Fix retry test" --push

# Web chat (Claude.ai / ChatGPT): copy full brain + project bundle to clipboard
relic project export --copy

# CLI/IDE agents (Claude Code / Cursor / Codex): pull & sync into instruction files
relic pull
relic sync --project
```

### Use a Live Branch (`NCG77/relic@personal`) in Any Project
```powershell
relic use NCG77/relic@personal
cd path\to\your-project
relic sync --project --exclude
```

### Edit & Push Updates Back to Your `personal` Branch (Using a Worktree)
```powershell
git -C path\to\Relic worktree add ..\relic-personal personal
relic use path\to\relic-personal
relic learn "Your new preference here."
relic push
```

### Publish a New GitHub Release (Maintainers)
```bash
git tag v0.1.1
git push origin v0.1.1
```

---

## Related Documentation

- [README](../README.md)
- [Usage & Step-by-Step Guide](./usage.md)
- [Architecture](./architecture.md)
