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
  ├──► relic use <url | owner/repo[@branch] | path>      ──► clones/caches branch (5m TTL) & sets active brain
  ├──► relic sync [--project | --global] [--exclude]     ──► syncs rules & skills (optional .git/info/exclude)
  ├──► relic unsync [--project | --global]               ──► removes Relic-managed blocks & skills cleanly
  ├──► relic learn / forget / replace                    ──► manages STYLE.md + local git commit
  ├──► relic pull / relic push                           ──► syncs your brain repo with GitHub
  └──► relic mcp                                         ──► local stdio MCP server (7 tools, zero ports)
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

Remote GitHub clones are cached under `~/.relic/brains/` (override root with `RELIC_HOME`) with a **5-minute TTL** so `relic mcp` stays fast. Pass `--refresh` or run `relic pull` to force an immediate update.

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

# Remove Relic-managed blocks, synced skill folders, and .git/info/exclude entries
relic unsync --project
```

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

### 5. Connect via Local Stdio MCP (Optional)

Add this snippet to Antigravity, Claude Code, Cursor, or Codex. Your agent spawns `relic mcp` directly over `stdin`/`stdout` (no port or background server):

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

Or pin MCP to a specific GitHub repo and branch:

```json
{
  "mcpServers": {
    "relic": {
      "command": "relic",
      "args": ["mcp", "--source", "owner/my-brain", "--branch", "work"]
    }
  }
}
```

#### Exposed MCP Tools

| Tool | Arguments | Purpose |
| :--- | :--- | :--- |
| `get_style` | `source?`, `branch?`, `refresh?` | Returns merged `AGENTS.md` + `STYLE.md` (with budget warnings if exceeded). |
| `list_skills` | `source?`, `branch?`, `refresh?` | Lists available skills, descriptions, and profiles. |
| `load_skill` | `skill_name`, `source?`, `branch?`, `refresh?` | Loads full `SKILL.md` instructions for `<skill_name>`. |
| `load_profile` | `profile`, `source?`, `branch?`, `refresh?` | Returns merged instructions + all active skills tagged with `<profile>`. |
| `save_style_rule` | `rule`, `section?` | Appends a single-line rule to the active brain's `STYLE.md` and commits locally. |
| `replace_style_rule` | `old_match`, `new_rule`, `section?` | Replaces a uniquely matching rule in `STYLE.md` and commits locally. |
| `forget_style_rule` | `match` | Removes a uniquely matching rule from `STYLE.md` and commits locally. |

---

## CLI Command Reference

| Command | Description |
| :--- | :--- |
| `relic init [dir] [--from <url\|path>] [--branch <b>]` | Scaffold the embedded `starter-brain` blueprint or copy from another brain (`-b`) |
| `relic use <url \| owner/repo[@b] \| path> [--branch <b>] [--refresh]` | Clone/pull a GitHub brain or register a local clone as active (`-b`) |
| `relic sync [--project \| --global] [--agents ...] [--profile <p>] [--exclude] [--source <s>] [--branch <b>] [--refresh]` | Sync rules and skills into coding agents (`-g`, `-b`; `--agents` supports `all`, `gemini`) |
| `relic unsync [--project \| --global] [--agents ...]` | Remove Relic-managed instruction blocks, synced skill dirs, and exclude entries (`-g`) |
| `relic learn [--section <name>] "<rule>"` | Append a rule to `STYLE.md` and commit locally (`-s`, default `General`) |
| `relic replace [--section <name>] "<old-match>" "<new-rule>"` | Replace a matching rule in `STYLE.md` and commit locally (`-s` moves to section) |
| `relic forget "<rule-or-match>"` | Remove a matching rule from `STYLE.md` and commit locally |
| `relic pull` / `relic push` / `relic status` | Pull remote updates, push local commits, or inspect active brain & budget |
| `relic validate [dir]` | Validate `AGENTS.md`, optional `STYLE.md`, and `skills/*/SKILL.md` |
| `relic compile [dir] [--out <dir>]` | Compile `brain-full.md`, `llms.txt`, and `profiles/*.md` (`-o`, default `dist`) |
| `relic mcp [--source <url\|path>] [--branch <b>]` | Run the local stdio MCP server (`-b`) |

---

## Security Notes

- **Transport & URL restrictions**: Remote sources accept only `https://github.com/...` and `git@github.com:...` (`http://`, `ext::`, `fd::`, `git::`, and non-GitHub hosts are rejected).
- **Git hardening**: Every `git` call runs with `GIT_TERMINAL_PROMPT=0` and disabled hooks (`core.hooksPath=`); network/helper commands also disable `ext`/`fd` protocols, use `--no-recurse-submodules`, validate branch/subpath names, and pass `--` option terminators on `clone`, `add`, and `diff --cached`.
- **Symlink & path-traversal protection**: `validator`, `syncer`, `copyBrainBlueprint`, and `load_skill` reject symlinks; `ResolveBrainSubdir`, `syncer`, and `load_skill` enforce path containment; and `validator` and `load_skill` enforce a `5 MiB` file-size cap on brain Markdown files.
- **Surgical `unsync`**: Relic tracks synced targets inside `$RELIC_HOME/sync-state.json` (`0600` permissions) so `relic unsync` removes only Relic-managed content and preserves unrelated user skills and repo instructions.

---

## Related Documentation

- [Usage & Step-by-Step Guide](./docs/usage.md)
- [Complete Command Reference](./docs/commands.md)
- [Architecture](./docs/architecture.md)
- [License (MIT)](./LICENSE)
