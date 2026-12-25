# Relic

Relic is a **Git-first personal AI engineering brain**. Store your engineering rules (`AGENTS.md`), personal coding style (`STYLE.md`), and modular skills (`skills/*/SKILL.md`) in a GitHub repository — then point **Claude Code**, **Cursor**, **Codex**, and **Antigravity** at any public GitHub URL or local clone with a single zero-dependency Go binary (`relic`).

No web app, no database, and no background HTTP server required.

---

## How It Works

```text
GitHub Repo or Local Clone (AGENTS.md + STYLE.md + skills/*/SKILL.md)
  │
  ├──► relic use <github-url | local-path>   ──► clones/registers active brain (~/.relic/config.json, or $RELIC_HOME)
  ├──► relic sync [--project | --global]     ──► syncs rules & skills to Claude, Cursor, Codex, Antigravity
  ├──► relic learn "<style rule>"            ──► appends to STYLE.md + local git commit
  ├──► relic push / relic pull               ──► syncs your brain repo with GitHub
  └──► relic mcp                             ──► local stdio MCP server (get_style, list_skills, load_skill, load_profile, save_style_rule)
```

---

## Quickstart

### 1. Build or Install `relic`

Prerequisites: Go 1.25+ and Git.

```bash
cd engine
go build -o relic ./cmd/relic
# Or install onto your GOPATH/bin:
go install ./cmd/relic
```

On Windows PowerShell:

```powershell
cd engine
go build -o relic.exe ./cmd/relic
```

### 2. Point Relic at a Brain Repo

Clone someone else's public GitHub brain or use your own fork/local clone:

```bash
# Public GitHub repo URL or owner/repo slug (cached in ~/.relic/brains/ or $RELIC_HOME/brains/)
relic use https://github.com/NCG77/relic
# Or use your own cloned repo / starter-brain locally
relic use ./starter-brain
```

Or scaffold a brand-new personal brain repository from scratch:

```bash
relic init my-brain
cd my-brain && git init && git add . && git commit -m "init brain"
relic use .
```

### 3. Sync Into Your Coding Agents

Sync merged `AGENTS.md` + `STYLE.md` + active `skills/` into the current project or globally:

```bash
# Sync into current repository (Claude Code, Cursor, Codex, Antigravity)
relic sync --project

# Sync globally into user agent directories
relic sync --global

# Target specific agents or filter by skill profile
relic sync --project --agents claude,cursor --profile coding
```

| Agent | `--project` Targets | `--global` Targets |
| :--- | :--- | :--- |
| **Codex / Universal** | `AGENTS.md`, `.agents/skills/<name>/` | `~/.codex/AGENTS.md`, `~/.agents/skills/<name>/` |
| **Claude Code** | `CLAUDE.md`, `.claude/skills/<name>/` | `~/.claude/CLAUDE.md`, `~/.claude/skills/<name>/` |
| **Cursor** | `.cursor/rules/relic.mdc`, `.cursor/skills/<name>/` | `~/.cursor/skills/<name>/` |
| **Antigravity** | `AGENTS.md`, `.agents/skills/<name>/` | `~/.gemini/GEMINI.md`, `~/.gemini/antigravity/skills/<name>/` |

Relic wraps injected rules in `<!-- relic:start -->` / `<!-- relic:end -->` markers so existing project instructions in `AGENTS.md`, `CLAUDE.md`, or `GEMINI.md` are preserved (Cursor uses `.cursor/rules/relic.mdc` with `alwaysApply: true`). Set `RELIC_HOME` to override the default `~/.relic` config and cache directory.

### 4. Save Your Coding Style (`STYLE.md`)

Record preferences from your terminal — Relic updates `STYLE.md` and creates a local `git commit`:

```bash
relic learn "Prefer early returns over deeply nested conditionals."
relic learn --section "Error Handling" "Always wrap errors with %w and actionable context."
relic push
```

### 5. Connect via Local Stdio MCP (Optional)

Add this snippet to Antigravity, Claude Code, Cursor, or Codex. Your agent spawns `relic mcp` directly over stdio (no port or server process):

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

To pin MCP directly to a specific GitHub repo or path without running `relic use` first:

```json
{
  "mcpServers": {
    "relic": {
      "command": "relic",
      "args": ["mcp", "--source", "https://github.com/owner/my-brain"]
    }
  }
}
```

#### Exposed MCP Tools

| Tool | Arguments | Purpose |
| :--- | :--- | :--- |
| `get_style` | `source?` | Returns merged `AGENTS.md` + `STYLE.md` from active brain or an ad-hoc GitHub URL/path. |
| `list_skills` | `source?` | Lists available skills, descriptions, and profiles. |
| `load_skill` | `skill_name`, `source?` | Loads full `SKILL.md` instructions for `<skill_name>`. |
| `load_profile` | `profile`, `source?` | Returns merged instructions + all active skills tagged with `<profile>`. |
| `save_style_rule` | `rule`, `section?` | Appends a coding-style rule you mention during a session to `STYLE.md` and creates a local `git commit`. |

---

## Brain Repository Structure

```text
starter-brain/
├── AGENTS.md                   # General engineering standards
├── STYLE.md                    # Personal coding style & preferences
└── skills/
    ├── no-comments/SKILL.md
    ├── docs-over-comments/
    │   ├── SKILL.md
    │   └── references/doc-style.md
    └── change-summary/
        ├── SKILL.md
        └── assets/summary-template.md
```

Validate or compile static bundles anytime:

```bash
relic validate ./starter-brain
relic compile ./starter-brain --out dist
```

---

## CLI Command Reference

| Command | Description |
| :--- | :--- |
| `relic init [dir]` | Scaffold `AGENTS.md`, `STYLE.md`, and a starter `code-review` skill |
| `relic use <github-url \| owner/repo \| local-path>` | Clone/pull a GitHub brain or register a local clone as active |
| `relic sync [--project \| --global] [--agents ...] [--profile ...] [--source ...]` | Sync rules and skills into coding agents (`-g` aliases `--global`; `--agents` accepts `claude,cursor,codex,antigravity`, `gemini`, or `all`) |
| `relic learn [--section <name>] "<rule>"` | Append a rule to `STYLE.md` and commit locally (`-s` aliases `--section`, defaults to `General`) |
| `relic pull` / `relic push` | Pull remote updates or push local style commits to GitHub |
| `relic status` | Show active brain, origin, style rule count, and skills |
| `relic validate [dir]` | Validate `AGENTS.md`, `STYLE.md`, and `skills/*/SKILL.md` |
| `relic compile [dir] [--out <dir>]` | Compile `brain-full.md`, `llms.txt`, and `profiles/*.md` (`-o` aliases `--out`, defaults to `dist`) |
| `relic mcp [--source <github-url \| owner/repo \| local-path>]` | Run the local stdio MCP server |

---

## Related Documentation

- [Architecture](./docs/architecture.md)
