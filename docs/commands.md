# Relic — Complete Command Reference

A single-page cheatsheet of every `relic` CLI command, flag, environment variable, MCP tool, and common workflow recipe.

---

## Quick Command Matrix

| Command | Synopsis | Default / Aliases |
| :--- | :--- | :--- |
| `init` | `relic init [dir] [--from <url\|path>] [--branch <b>]` | `dir` defaults to `.`; `-b` alias for `--branch` |
| `use` | `relic use <url \| owner/repo[@b] \| path> [--branch <b>] [--refresh]` | `-b` alias for `--branch` |
| `sync` | `relic sync [--project \| --global] [--agents <list>] [--profile <p>] [--exclude] [--source <s>] [--branch <b>] [--refresh]` | `--project` default; `-g` for `--global`; `-b` for `--branch`; `--agents` defaults to `all` |
| `unsync` | `relic unsync [--project \| --global] [--agents <list>]` | `--project` default; `-g` for `--global` |
| `learn` | `relic learn [--section <name>] "<rule>"` | `-s` alias for `--section` (default: `General`) |
| `replace` | `relic replace [--section <name>] "<old-match>" "<new-rule>"` | `-s` moves updated rule to `<name>`; omit to replace in place |
| `forget` | `relic forget "<rule-or-match>"` | Exact or unique substring match |
| `pull` | `relic pull` | Fast-forward pulls active brain and updates cache timestamp |
| `push` | `relic push` | Pushes local commits in active brain to remote |
| `status` | `relic status` | Shows active brain, branch, origin, cache TTL, style budget, and skills |
| `validate` | `relic validate [dir]` | Defaults to active brain if `[dir]` omitted |
| `compile` | `relic compile [dir] [--out <dir>]` | Defaults to active brain; `-o` alias for `--out` (default: `dist`) |
| `mcp` | `relic mcp [--source <url\|path>] [--branch <b>]` | `-b` alias for `--branch`; runs over `stdin`/`stdout` |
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
Register a local clone or clone/pull a public GitHub repo (cached with a **5-minute TTL**).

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

# Bypass 5-minute TTL cache and force a git pull
relic use NCG77/relic@personal --refresh
```

**Supported source formats:** `https://github.com/<owner>/<repo>[.git]`, `https://github.com/<owner>/<repo>/tree/<branch>[/<subpath>]`, `git@github.com:<owner>/<repo>[.git]`, `<owner>/<repo>[@<branch>]`, and local directory paths. (`http://`, `ext::`, `fd::`, `git::`, and non-GitHub hosts are rejected.)

### `relic status` / `relic pull` / `relic push`

```bash
relic status    # Inspect active brain path, branch, origin, last pull, style rules & budget, skills
relic pull      # Force fast-forward git pull on active brain and refresh TTL timestamp
relic push      # Push local STYLE.md commits to origin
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

# One-off sync from another repo/branch without switching active brain
relic sync --project --exclude --source NCG77/relic --branch personal --refresh
```

| Agent Flag | `--project` Targets | `--global` Targets |
| :--- | :--- | :--- |
| `claude` | `CLAUDE.md`, `.claude/skills/<name>/` | `~/.claude/CLAUDE.md`, `~/.claude/skills/<name>/` |
| `cursor` | `.cursor/rules/relic.mdc`, `.cursor/skills/<name>/` | `~/.cursor/skills/<name>/` |
| `codex` | `AGENTS.md`, `.agents/skills/<name>/` | `~/.codex/AGENTS.md`, `~/.agents/skills/<name>/` |
| `antigravity` (alias: `gemini`) | `AGENTS.md`, `.agents/skills/<name>/` | `~/.gemini/GEMINI.md`, `~/.gemini/antigravity/skills/<name>/` |

### `relic unsync`
Removes Relic-managed `<!-- relic:start --> ... <!-- relic:end -->` blocks (deleting files only if emptied), Cursor's `.cursor/rules/relic.mdc` (if it has Relic's header), skill folders tracked in `$RELIC_HOME/sync-state.json`, and Relic's `# relic:start ... # relic:end` block in `.git/info/exclude` (in `--project` scope).

```bash
relic unsync --project
relic unsync --global
relic unsync --project --agents claude,cursor
```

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

# Compile static bundles: brain-full.md, llms.txt, profiles/*.md
relic compile
relic compile ./my-brain --out dist
relic compile ./my-brain -o build/brain
```

---

## Local Stdio MCP Server (`relic mcp`)

```bash
# Serve active brain over stdin/stdout
relic mcp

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

| Tool | Arguments | Behavior |
| :--- | :--- | :--- |
| `get_style` | `source?`, `branch?`, `refresh?` | Returns merged `AGENTS.md` + `STYLE.md` (with budget warnings if exceeded). |
| `list_skills` | `source?`, `branch?`, `refresh?` | Lists skill names, descriptions, profiles, and manual-only flags. |
| `load_skill` | `skill_name`, `source?`, `branch?`, `refresh?` | Returns full `SKILL.md` instructions (symlink- & size-guarded). |
| `load_profile` | `profile`, `source?`, `branch?`, `refresh?` | Returns merged instructions + all active skills matching `<profile>`. |
| `save_style_rule` | `rule`, `section?` | Appends a single-line rule to `STYLE.md` and commits locally. |
| `replace_style_rule` | `old_match`, `new_rule`, `section?` | Replaces a uniquely matching rule in `STYLE.md` and commits locally. |
| `forget_style_rule` | `match` | Removes a uniquely matching rule from `STYLE.md` and commits locally. |

*(Write tools always target the server's configured `--source`/`--branch` or active brain — never an arbitrary per-call override.)*

---

## Environment Variables & Local Files

| Variable / Path | Purpose |
| :--- | :--- |
| `RELIC_HOME` | Override Relic config and cache directory (defaults to `~/.relic`). |
| `$RELIC_HOME/config.json` | Active brain pointer, registered brains, and TTL timestamps (`0600` perms). |
| `$RELIC_HOME/sync-state.json` | Tracks Relic-synced files and skill dirs for surgical `unsync` (`0600` perms). |
| `$RELIC_HOME/brains/<owner>/<repo>[@<key>]` | Cached shallow clones of remote GitHub brain repos (`5m` TTL). |

---

## Common Recipes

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
