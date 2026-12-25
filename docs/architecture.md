# Relic Architecture

Relic is a Git-first personal AI engineering brain built as a single Go module (`github.com/NCG77/relic/engine`, Go 1.25). Any GitHub repository or local directory containing `AGENTS.md`, optional `STYLE.md`, and `skills/*/SKILL.md` acts as the single source of truth.

## System Overview

```text
Brain Repository (GitHub URL or local clone)
  ├── AGENTS.md                 (general engineering standards)
  ├── STYLE.md                  (personal coding style & preferences)
  └── skills/<name>/SKILL.md    (Agent Skills Spec v1 modules + references/assets)
         │
         ▼
  engine/cmd/relic (single Go binary)
    ├── internal/config   ──► ~/.relic/config.json + ~/.relic/brains/<owner>/<repo>
    ├── internal/gitops   ──► git clone / pull / add+commit / push
    ├── internal/skill    ──► Parse & ValidateBrainDir (AGENTS.md, STYLE.md, skills/)
    ├── internal/style    ──► AppendRule into STYLE.md sections
    ├── internal/syncer   ──► Sync merged rules + skills to Claude, Cursor, Codex, Antigravity
    ├── internal/compiler ──► Compile dist/{brain-full.md, llms.txt, profiles/*.md}
    └── mcp.go            ──► Local stdio MCP server (mcp.StdioTransport)
```

## Packages

### 1. Skill Parser & Validator (`engine/internal/skill`)

- **`parser.go`**: `ParseFile` and `Parse` strip UTF-8 BOM (`\uFEFF`), normalize `\r\n`/`\r` to `\n`, require opening and closing `---` YAML frontmatter delimiters, unmarshal `Frontmatter` (`name`, `description`, `license`, `profiles`, `disable-model-invocation`), and preserve the trimmed Markdown body.
- **`validator.go`**: `ValidateBrainDir(dir)` requires a readable, non-empty `AGENTS.md` and a `skills/` directory, optionally loads `STYLE.md`, and validates every subdirectory under `skills/` (sorted alphabetically):
  - `name`: `^[a-z0-9]+(-[a-z0-9]+)*$`, `<= 64` runes/bytes, must match parent folder name, unique across the brain.
  - `description`: non-empty, `<= 1024` runes.
  - `profiles`: each slug `<= 64` chars, matching `^[a-z0-9]+([_-][a-z0-9]+)*$`, no path traversal characters.
  - `body`: non-empty Markdown body.
- `Brain.CombinedInstructions()` merges `AGENTS.md` and `STYLE.md` into a single Markdown document used by both `syncer` and `compiler`.

### 2. Config & Source Resolution (`engine/internal/config`)

- Stores configuration in `$RELIC_HOME/config.json` (defaults to `~/.relic/config.json`).
- `ParseSource(raw)` accepts:
  - `https://github.com/<owner>/<repo>[.git]`
  - `git@github.com:<owner>/<repo>.git`
  - `<owner>/<repo>` slugs (when no matching relative local directory exists)
  - Any local directory path (resolved via `filepath.Abs`)
- Remote GitHub repositories are cached under `$RELIC_HOME/brains/<owner>/<repo>`.

### 3. Git Operations (`engine/internal/gitops`)

Wraps the local `git` CLI cleanly without storing credentials inside Relic:
- `CloneOrPull(repoURL, destDir)`: `git clone --depth 1` on first use, or `git pull --ff-only` when cached.
- `CommitFile(repoDir, relPath, message)`: stages `relPath` (used for `STYLE.md`) and creates a local commit only when `repoDir` is a Git working tree with staged diffs.
- `Pull(repoDir)` / `Push(repoDir)`: explicit remote synchronization controlled by the user.

### 4. Personal Coding Style Store (`engine/internal/style`)

- `AppendRule(stylePath, section, rule)` creates `STYLE.md` if absent, locates `## <section>` (case-insensitive, defaulting to `## General`, or creates a new `## <section>` block), deduplicates existing bullet items, and appends `- <rule>`.
- Both `relic learn` and the MCP `save_style_rule` tool call `AppendRule` followed by `gitops.CommitFile(..., "STYLE.md", "style: <rule>")`.

### 5. Multi-Agent Syncer (`engine/internal/syncer`)

`Sync(brain, opts)` distributes `brain.CombinedInstructions()` and active skill directories (skipping `disable-model-invocation: true` skills, copying `SKILL.md` plus `references/`, `assets/`, `scripts/`) across:

| Agent | `--project` Targets | `--global` Targets |
| :--- | :--- | :--- |
| **Codex / Universal** | `AGENTS.md`, `.agents/skills/<name>/` | `~/.codex/AGENTS.md`, `~/.agents/skills/<name>/` |
| **Claude Code** | `CLAUDE.md`, `.claude/skills/<name>/` | `~/.claude/CLAUDE.md`, `~/.claude/skills/<name>/` |
| **Cursor** | `.cursor/rules/relic.mdc`, `.cursor/skills/<name>/` | `~/.cursor/skills/<name>/` |
| **Antigravity** | `AGENTS.md`, `.agents/skills/<name>/` | `~/.gemini/GEMINI.md`, `~/.gemini/antigravity/skills/<name>/` |

- Instruction files (`AGENTS.md`, `CLAUDE.md`, `GEMINI.md`) use `<!-- relic:start -->` / `<!-- relic:end -->` markers so project-specific instructions outside those markers are preserved on re-sync. Cursor project rules are written to `.cursor/rules/relic.mdc` with `alwaysApply: true` frontmatter.
- Sync skips overwriting `brain.AgentsPath` if `relic sync --project` is run directly inside the brain repository itself.

### 6. Compiler (`engine/internal/compiler`)

`Compile(brainDir, outDir)` validates the brain and writes static bundles into `outDir` (default `dist`):
- `brain-full.md`: `CombinedInstructions()` followed by all active skills (`disable-model-invocation: false`).
- `llms.txt`: Title/summary from `AGENTS.md`, link to `brain-full.md`, all skills (marking `manual-only` when `disable-model-invocation: true`), and profile links.
- `profiles/<profile>.md`: `CombinedInstructions()` followed by active skills tagged with `<profile>`.

### 7. Unified CLI & Local Stdio MCP (`engine/cmd/relic`)

- `main.go` + `resolve.go`: CLI subcommands (`init`, `use`, `sync`, `learn`, `pull`, `push`, `status`, `validate`, `compile`, `mcp`).
- `mcp.go`: Uses `github.com/modelcontextprotocol/go-sdk/mcp` (`&mcp.StdioTransport{}`) to expose:
  - `get_style(source?)`
  - `list_skills(source?)`
  - `load_skill(skill_name, source?)`
  - `load_profile(profile, source?)`
  - `save_style_rule(rule, section?)`

## References

- [Root README](../README.md)
- [CLI & Stdio MCP](../engine/cmd/relic/main.go)
- [Brain Config](../engine/internal/config/config.go)
- [Git Operations](../engine/internal/gitops/gitops.go)
- [Style Store](../engine/internal/style/style.go)
- [Agent Syncer](../engine/internal/syncer/syncer.go)
- [Skill Validator](../engine/internal/skill/validator.go)
- [Brain Compiler](../engine/internal/compiler/compiler.go)
- [Starter Brain](../starter-brain/AGENTS.md)
