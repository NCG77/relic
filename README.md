# Relic

Relic is a **Git-first personal AI engineering brain**. Keep your engineering rules (`AGENTS.md`), personal coding style (`STYLE.md`), and modular skills (`skills/*/SKILL.md`) in your own GitHub repository — then connect **Claude Code**, **Cursor**, **Codex**, and **Antigravity** using a single zero-dependency Go binary (`relic`).

No web app, no database, and no background HTTP server required.

---

## How It Works

```text
Your Brain Repo (or NCG77/relic starter-brain blueprint)
  │   AGENTS.md + STYLE.md + skills/<name>/SKILL.md
  │
  ├──► relic init [dir] [--from <url|path>]              ──► scaffolds full blueprint (embedded starter-brain)
  ├──► relic use <url | owner/repo[@branch] | path>      ──► clones & pins brain (manual pull with diff)
  ├──► relic layer add / list / remove / clear           ──► composes read-only team/framework skill packs
  ├──► relic sync [--project | --global] [--layer ...]   ──► safe sync (.relic-managed, skips scripts/ by default)
  ├──► relic unsync [--project | --global]               ──► removes Relic-managed blocks & marked skills cleanly
  ├──► relic handoff save / note / show / clear          ──► local cross-agent memory (.relic/memory.md)
  ├──► relic project init / status / plan / decide / style / export ──► brain-backed shared project memory (projects/<slug>/)
  ├──► relic learn / forget / replace                    ──► manages STYLE.md + local git commit
  ├──► relic pull [--dry-run] / relic push               ──► previews & pulls diffs or pushes to GitHub
  └──► relic mcp [--allow-writes]                        ──► local stdio MCP server (read-only by default)
```

---

## Quickstart

### 1. Install `relic`

**Option A — Prebuilt Binary (no Go required):**
Download the binary for your OS/architecture from [Releases](https://github.com/NCG77/relic/releases), verify its SHA-256 against `checksums.txt`, rename it to `relic` (or `relic.exe`), and place it on your `PATH`.

**Option B — Direct `go install` (Go 1.25+ and Git):**

```bash
go install github.com/NCG77/relic/engine/cmd/relic@latest
```

**Option C — Build from source (Go 1.25+ and Git):**

```bash
cd engine
go build -trimpath -ldflags="-s -w" -o relic ./cmd/relic
```

On Windows PowerShell:

```powershell
cd engine
go build -trimpath -ldflags="-s -w" -o relic.exe ./cmd/relic
```

See [docs/usage.md](./docs/usage.md) for checksum verification, `PATH` setup, and publishing GitHub Releases.

### 2. Create or Select Your Personal Brain Repo

`NCG77/relic` stays the clean parent engine + `starter-brain` blueprint. Create your own isolated brain repo (zero `engine/` code inside, no merge conflicts) and use branches for different workflows (`main`, `work`, etc.):

```bash
# Scaffold the full starter-brain blueprint offline (embedded inside relic)
relic init my-brain
cd my-brain && git init && git add . && git commit -m "init brain"
relic use .
```

Or point directly at a GitHub URL, branch, or subpath:

```bash
# Auto-detects starter-brain/ inside NCG77/relic
relic use https://github.com/NCG77/relic

# Specific branch and subpath
relic use https://github.com/owner/my-brain/tree/work/my-brain
relic use owner/my-brain@work

# Local clone with branch selection
relic use ./my-brain --branch work
```

Remote GitHub clones are stored under `~/.relic/brains/` (override root with `RELIC_HOME`) and **stay pinned** at their cloned commit — Relic never silently auto-pulls. Run `relic pull --dry-run` to preview incoming commits and file diffs, `relic pull` to apply them, or pass `--refresh`.

### 3. Sync Into Your Coding Agents (and Stealth Mode for Team Repos)

```bash
# Sync into current repository (Claude Code, Cursor, Codex, Antigravity)
relic sync --project

# Keep team repos clean by hiding synced files in .git/info/exclude (does not edit .gitignore)
relic sync --project --exclude

# Sync globally into user agent directories
relic sync --global

# Target specific agents or filter by skill profile
relic sync --project --agents claude,cursor --profile coding

# Overwrite existing unmanaged skill folders with the same name (skipped by default)
relic sync --project --force

# Include scripts/ and executable files from skills (skipped by default)
relic sync --project --allow-scripts

# Remove Relic-managed blocks, synced skill folders, and .git/info/exclude entries
relic unsync --project
```

By default, `relic sync` writes a `.relic-managed` marker into every skill folder it creates, **refuses to overwrite existing unmanaged folders** (unless `--force` is passed), and **skips `scripts/` and executable/script files** (unless `--allow-scripts` is passed).

| Agent | `--project` Targets | `--global` Targets |
| :--- | :--- | :--- |
| **Codex / Universal** | `AGENTS.md`, `.agents/skills/<name>/` | `~/.codex/AGENTS.md`, `~/.agents/skills/<name>/` |
| **Claude Code** | `CLAUDE.md`, `.claude/skills/<name>/` | `~/.claude/CLAUDE.md`, `~/.claude/skills/<name>/` |
| **Cursor** | `.cursor/rules/relic.mdc` (`alwaysApply: true`), `.cursor/skills/<name>/` | `~/.cursor/skills/<name>/` |
| **Antigravity** | `AGENTS.md`, `.agents/skills/<name>/` | `~/.gemini/GEMINI.md`, `~/.gemini/config/skills/<name>/` |

Relic wraps injected rules in `<!-- relic:start -->` / `<!-- relic:end -->` markers so existing instructions in `AGENTS.md`, `CLAUDE.md`, and `GEMINI.md` are preserved.

### 4. Manage Your Coding Style (`STYLE.md`)

Every change writes atomically to `STYLE.md` and creates a local `git commit` (when inside a Git repository):

```bash
relic learn "Prefer early returns over deeply nested conditionals."
relic learn --section "Error Handling" "Always wrap errors with %w and actionable context."
relic replace "Prefer early returns" "Use guard clauses with early returns."
relic forget "guard clauses"
relic push
```

Relic warns when `STYLE.md` grows past the recommended soft budget (40 rules / 100 lines) so agent context stays lean.

### 5. Cross-Agent Project Memory & Handoff (`relic handoff`)

Save project state to `.relic/memory.md` when switching agents (e.g., Antigravity → Claude Code) or hitting token limits. It stays hidden from team commits via `.git/info/exclude` unless `--track` is passed:

```bash
relic handoff save --agent antigravity --goal "Finish OAuth callback" \
  --done "Added PKCE helper" --next "Fix retry test" --sync
relic handoff note --section blockers "Refresh token mock expires early"
relic handoff show
```

When `.relic/memory.md` exists, `relic sync --project` appends it inside the synced instruction block (`AGENTS.md`, `CLAUDE.md`, `.cursor/rules/relic.mdc`). Projects without it are unchanged.

### 5b. Brain-Backed Shared Project Memory (`relic project`)

Store live, Git-versioned project context inside your Relic brain repo at `projects/<project>/` (`STATUS.md`, `PLAN.md`, `DECISIONS.md`, `STYLE.md`). The slug is auto-detected from the Git `origin` repo name (or folder basename) and can be overridden with `--project <name>`. Updates auto-commit locally just like `STYLE.md`:

```bash
relic project init
relic project status --goal "Finish OAuth callback" --done "Added PKCE helper" --next "Fix retry test" --agent antigravity
relic project decide --agent antigravity "Use PKCE without client secret for CLI login"
relic project plan --file roadmap.md
relic project style add --section "Auth" "Always verify state parameter before exchanging code."

# Export one paste-ready bundle (brain + project) for Claude.ai / ChatGPT web
relic project export --copy
relic project export --project-only --out handoff.md
```

When `projects/<project>/` exists in the active brain, `relic sync --project` auto-injects it after `AGENTS.md` + `STYLE.md` and before local `.relic/memory.md` (pass `--no-project-memory` to opt out, or `--project-name <name>` to override the slug). `relic compile` also generates `dist/projects/<project>.md` and lists them under `## Projects` in `dist/llms.txt`.

### 5c. Composable Brain Layers & Skill Packs (`relic layer`)

Compose your personal brain with one or more external team or framework skill packs as **strictly read-only overlays**. Overlay packs may contain any subset of `AGENTS.md`, `STYLE.md`, and/or `skills/*/SKILL.md`:

```bash
# Register read-only overlay packs in $RELIC_HOME/config.json
relic layer add ./team-brain
relic layer add ./go-skill-pack --name go-pack
relic layer list

# Inspect effective layers, skill origins, and overrides
relic status
relic validate

# Or attach ad-hoc layers on a single command (--pack is an alias for --layer)
relic sync --project --layer ./nextjs-pack
relic compile --out dist --pack ./team-brain --pack ./go-skill-pack

# Temporarily ignore configured layers from $RELIC_HOME/config.json
relic validate --no-layers
```

**Deterministic precedence (`primary > layer_1 > layer_2 > ...`):**
- Your **primary personal brain** always wins on skill name conflicts, followed by configured layers in order, then CLI `--layer` / `--pack` flags in command-line order.
- Overlay instructions (`AGENTS.md`) and style rules (`STYLE.md`) are appended cleanly under `## Overlay Layer: <name> (read-only)` sections during `sync`, `compile`, and `mcp`.
- **Read-only guarantee**: Write commands (`learn`, `forget`, `replace`, `project`, `handoff`, `pull`, `push`, and MCP write tools) always target only your primary personal brain and never mutate overlay packs.
- `relic status`, `relic validate`, and `relic compile` surface which layer contributed each skill and any skills overridden by a higher-precedence layer.

### 6. Connect via Local Stdio MCP (Optional)

Add this snippet to Antigravity, Claude Code, Cursor, or Codex. Your agent spawns `relic mcp` directly over `stdin`/`stdout` (no port or background server) in **read-only mode by default**:

```json
{
  "mcpServers": {
    "relic": {
      "command": "relic",
      "args": ["mcp"]
    }
  }
}
```

Pass `"--allow-writes"` in `args` only if you want the agent to modify `STYLE.md`, `.relic/memory.md`, or `projects/<project>/`, or pin to a specific repo and branch:

```json
{
  "mcpServers": {
    "relic": {
      "command": "relic",
      "args": ["mcp", "--source", "owner/my-brain", "--branch", "work", "--allow-writes"]
    }
  }
}
```

#### Exposed MCP Tools

Read-only mode exposes **7** tools by default; `--allow-writes` exposes **12** tools.

| Tool | Mode | Arguments | Purpose |
| :--- | :--- | :--- | :--- |
| `get_style` | Read (default) | `source?`, `branch?`, `refresh?` | Returns merged `AGENTS.md` + `STYLE.md` (with budget warnings if exceeded). |
| `list_skills` | Read (default) | `source?`, `branch?`, `refresh?` | Lists available skills, descriptions, and profiles. |
| `load_skill` | Read (default) | `skill_name`, `source?`, `branch?`, `refresh?` | Loads full `SKILL.md` instructions for `<skill_name>`. |
| `load_profile` | Read (default) | `profile`, `source?`, `branch?`, `refresh?` | Returns merged instructions + all active skills tagged with `<profile>`. |
| `get_project_memory` | Read (default) | `project_dir?` | Loads `.relic/memory.md` so the agent can resume work from another agent. |
| `list_projects` | Read (default) | `source?`, `branch?`, `refresh?` | Lists shared project folders under `projects/<project>/` in the brain repo. |
| `get_project_context` | Read (default) | `project?`, `project_dir?`, `file?`, `include_brain?`, `source?`, `branch?`, `refresh?` | Loads `projects/<project>/` (`STATUS.md`, `PLAN.md`, `DECISIONS.md`, `STYLE.md`; project-only unless `include_brain: true`). |
| `save_style_rule` | `--allow-writes` | `rule`, `section?` | Appends a single-line rule to the active brain's `STYLE.md` and commits locally. |
| `replace_style_rule` | `--allow-writes` | `old_match`, `new_rule`, `section?` | Replaces a uniquely matching rule in `STYLE.md` and commits locally. |
| `forget_style_rule` | `--allow-writes` | `match` | Removes a uniquely matching rule from `STYLE.md` and commits locally. |
| `save_project_memory` | `--allow-writes` | `project_dir?`, `goal?`, `decisions?`, `completed?`, `next_steps?`, `blockers?`, `agent?`, `track?` | Writes a handoff snapshot to `.relic/memory.md` (hidden in `.git/info/exclude` unless `track: true`). |
| `save_project_context` | `--allow-writes` | `project?`, `project_dir?`, `goal?`, `status_decisions?`, `completed?`, `next_steps?`, `blockers?`, `decisions?`, `plan?`, `plan_append?`, `style_rules?`, `style_section?`, `agent?` | Updates `projects/<project>/` inside the active brain and commits locally. |

---

## CLI Command Reference

| Command | Description |
| :--- | :--- |
| `relic init [dir] [--from <url\|path>] [--branch <b>]` | Scaffold the embedded `starter-brain` blueprint or copy from another brain (`-b`) |
| `relic use <url \| owner/repo[@b] \| path> [--branch <b>] [--refresh]` | Clone/pull a GitHub brain or register a local clone as active (`-b`) |
| `relic list` | List registered brains (`*` marks active; alias: `ls`) |
| `relic layer [list\|add\|remove\|clear] [...]` | Manage read-only overlay brain/skill packs in `$RELIC_HOME/config.json` (alias: `pack`) |
| `relic sync [--project \| --global] [--agents ...] [--profile <p>] [--project-name <n>] [--no-project-memory] [--layer <url\|path>] [--no-layers] [--exclude] [--force] [--allow-scripts] [--dry-run] [--source <s>] [--branch <b>] [--refresh]` | Sync rules, skills, optional project memory, and composed overlay layers safely into coding agents (`-g`, `-b`, `--pack` alias for `--layer`; `--agents` supports `all`, `gemini`) |
| `relic unsync [--project \| --global] [--agents ...] [--dry-run]` | Remove Relic-managed instruction blocks, `.relic-managed` skill dirs, unmodified `relic.mdc`, and exclude entries (`-g`) |
| `relic handoff [show\|save\|note\|clear\|path] [...]` | Manage `.relic/memory.md` cross-agent handoff state (alias: `memory`) |
| `relic project [list\|init\|show\|path\|status\|note\|decide\|plan\|style\|export] [...]` | Manage brain-backed shared project memory at `projects/<project>/` (alias: `proj`) |
| `relic learn [--section <name>] "<rule>"` | Append a rule to `STYLE.md` and commit locally (`-s`, default `General`) |
| `relic replace [--section <name>] "<old-match>" "<new-rule>"` | Replace a matching rule in `STYLE.md` and commit locally (`-s` moves to section) |
| `relic forget "<rule-or-match>"` | Remove a matching rule from `STYLE.md` and commit locally |
| `relic pull [--dry-run]` / `relic push` / `relic status [--layer ...] [--no-layers]` | Preview/apply remote diffs, push local commits, or inspect pinned commit, layers, overrides & budget |
| `relic validate [dir] [--layer ...] [--no-layers]` | Validate `AGENTS.md`, optional `STYLE.md`, `skills/*/SKILL.md`, optional `projects/*/`, and composed overlay layers |
| `relic compile [dir] [--out <dir>] [--layer ...] [--no-layers]` | Compile `brain-full.md`, `llms.txt`, `profiles/*.md`, and `projects/*.md` with optional overlay layers (`-o`, default `dist`) |
| `relic mcp [--source <url\|path>] [--branch <b>] [--layer ...] [--no-layers] [--allow-writes]` | Run the local stdio MCP server (read-only by default; `-b`) |
| `relic version` | Print CLI version (`-v`, `--version`) |

---

## Security Notes

- **Transport & URL restrictions**: Remote sources accept only `https://github.com/...` and `git@github.com:...` (`http://`, `ext::`, `fd::`, `git::`, and non-GitHub hosts are rejected).
- **Git hardening**: Every `git` call runs with `GIT_TERMINAL_PROMPT=0`, disabled hooks (`core.hooksPath=`), disabled `ext`/`fd` protocols, and `submodule.recurse=false`; `clone` and `fetch` also pass `--no-recurse-submodules`, branch/subpath names are validated, and `clone`, `add`, and `diff --cached` pass `--` option terminators.
- **Symlink & path-traversal protection**: `validator`, `ValidateLayerDir`, `syncer`, `memory`, `project`, `copyBrainBlueprint`, and `load_skill` reject symlinks; `ResolveBrainSubdir`, `ValidateLayerDir`, `syncer`, `project`, and `load_skill` enforce path containment; and `validator`, `ValidateLayerDir`, `memory`, `project`, and `load_skill` enforce a `5 MiB` file-size cap on Markdown files. Overlay layers are strictly read-only and `sync` refuses to write into an overlay layer directory.
- **Safe sync & surgical `unsync`**: Skill folders created by Relic carry a `.relic-managed` marker; `sync` refuses to overwrite existing unmanaged directories unless `--force` is passed, `unsync` removes only marked directories recorded in `$RELIC_HOME/sync-state.json` (`0600` permissions), and `scripts/` plus executable/script files are skipped unless `--allow-scripts` is passed.
- **Pinned remotes & read-only MCP default**: Remote brains never silently auto-pull (`relic pull --dry-run` previews commit and diff stat before applying), and `relic mcp` registers only the 7 read-only tools unless `--allow-writes` is explicitly passed (12 tools with `--allow-writes`).

---

## Related Documentation

- [Usage & Step-by-Step Guide](./docs/usage.md)
- [Complete Command Reference](./docs/commands.md)
- [Architecture](./docs/architecture.md)
- [Contributing Guidelines](./CONTRIBUTING.md)
- [Code of Conduct](./CODE_OF_CONDUCT.md)
- [Security Policy](./SECURITY.md)
- [License (MIT)](./LICENSE)
