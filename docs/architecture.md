# Relic Architecture

Relic is a Git-first personal AI engineering brain built as a single Go module (`github.com/NCG77/relic/engine`, Go 1.25). `NCG77/relic` serves as the engine and `starter-brain/` blueprint; each user creates or clones their own isolated brain repository (`AGENTS.md`, optional `STYLE.md`, and `skills/*/SKILL.md`) with branches for different workflows.

## System Overview

```text
Brain Repository (GitHub URL / branch / subpath, or local clone)
  ├── AGENTS.md                 (general engineering standards)
  ├── STYLE.md                  (personal coding style & preferences)
  ├── skills/<name>/SKILL.md    (Agent Skills Spec v1 modules + references/assets)
  └── projects/<slug>/          (optional shared per-project memory: STATUS/PLAN/DECISIONS/STYLE.md)
         │
         ▼
  engine/cmd/relic (single Go binary)
    ├── internal/starter  ──► Embedded starter-brain/ (go:embed) for offline `relic init`
    ├── internal/config   ──► ~/.relic/config.json, sync-state.json (0600), branch cache
    ├── internal/gitops   ──► Hardened git clone/pinned pull-with-diff/switch/commit/push/exclude
    ├── internal/skill    ──► Parse & ValidateBrainDir (symlink & 5 MiB size guards)
    ├── internal/style    ──► AppendRule, ForgetRule, ReplaceRule, CheckBudget (atomic writes)
    ├── internal/memory   ──► Local cross-agent handoff state (.relic/memory.md, 0600, git exclude)
    ├── internal/project  ──► Brain-backed shared project memory (projects/<slug>/, slug detect, export)
    ├── internal/syncer   ──► Safe Sync (.relic-managed, no scripts default, --exclude, memory inject) & Unsync
    ├── internal/compiler ──► Compile dist/{brain-full.md, llms.txt, profiles/*.md, projects/*.md}
    └── mcp.go            ──► Local stdio MCP server (7 read-only tools; 12 with --allow-writes)
```

## Packages

### 1. Skill Parser & Validator (`engine/internal/skill`)

- **`parser.go`**: `ParseFile` and `Parse` strip UTF-8 BOM (`\uFEFF`), normalize `\r\n`/`\r` to `\n`, require opening and closing `---` YAML frontmatter delimiters, unmarshal `Frontmatter`, and preserve the trimmed Markdown body.
- **`validator.go`**: `ValidateBrainDir(dir)` requires a non-empty `AGENTS.md` and a `skills/` directory, optionally loads `STYLE.md`, validates optional `projects/<slug>/` directories (`STATUS.md`, `PLAN.md`, `DECISIONS.md`, `STYLE.md`, slug pattern, and symlink/size checks), uses `os.Lstat` to reject symlinks on `AGENTS.md`, `STYLE.md`, `skills/`, `SKILL.md`, and `projects/`, and enforces `MaxMarkdownBytes` (`5 MiB`).
- `Brain.CombinedInstructions()` merges `AGENTS.md` and `STYLE.md` into a single Markdown document used by both `syncer` and `compiler`.

### 2. Config, Source Resolution & Branch Cache (`engine/internal/config`)

- Stores configuration in `$RELIC_HOME/config.json` and sync tracking in `$RELIC_HOME/sync-state.json` (including SHA-256 `FileHashes` for generated `.cursor/rules/relic.mdc`; defaults to `~/.relic/`, dir mode `0700`, atomic temp-file writes with mode `0600`).
- `ParseSource(raw, branchOverride)` accepts:
  - `https://github.com/<owner>/<repo>[.git]`
  - `https://github.com/<owner>/<repo>/tree/<branch>[/<subpath>]` (`<branch>` is parsed as a single path segment; use `owner/repo@<branch>` or `--branch <branch>` for slash-containing branch names)
  - `git@github.com:<owner>/<repo>[.git]` (normalized to `https://github.com/<owner>/<repo>.git` for cloning)
  - `<owner>/<repo>[@<branch>]` slugs (when no matching relative local directory exists)
  - Local directory paths (resolved via `filepath.Abs`)
- Rejects `http://`, non-`github.com` hosts, `ext::`/`fd::`/`git::` transports, leading `-`, `..` traversal, and invalid Git ref characters.
- Remote repositories cache under `$RELIC_HOME/brains/<owner>/<repo>[@<sanitized-branch-key>]` (hashing non-alphanumeric branches like `feat/go` to prevent collisions or nested directories). Clones stay pinned at their current commit until updated explicitly via `relic pull` or `--refresh`.
- `ResolveBrainSubdir(repoRoot, explicitSubpath)` supports explicit subpaths (verified against symlink escapes via `filepath.EvalSymlinks` + `IsWithinDir`) and auto-detects `starter-brain/AGENTS.md` when root `AGENTS.md` is absent.

### 3. Hardened Git Operations (`engine/internal/gitops`)

Wraps the local `git` CLI with:
- `GIT_TERMINAL_PROMPT=0` so stdio MCP never blocks on prompts.
- `-c core.hooksPath=`, `-c core.fsmonitor=false`, `-c diff.external=`, `-c core.askPass=`, `-c core.editor=`, `-c core.pager=cat`, `-c protocol.ext.allow=never`, `-c protocol.fd.allow=never`, `-c submodule.recurse=false`.
- Rejects executable repo-local Git config keys (including `core.sshCommand`, `core.gitproxy`, `credential.helper`, `gpg.program`, `gpg.ssh.defaultKeyCommand`, clean/smudge/process filters, diff textconv/command, remote uploadpack/receivepack, and merge drivers) while preserving global/system configuration.
- `--no-recurse-submodules`, `--branch=<branch>`, and `--` option terminators on `clone`, `add`, and `diff --cached`.
- `CloneOrPull` performs shallow single-branch clones and stays pinned unless `forcePull` is true (never silently auto-pulls); `PullWithSummary` fetches, computes commit log + diff stat, and fast-forwards unless `dryRun` is true; `HeadCommit` reports the pinned short SHA; `SwitchBranch` switches local branches (rejecting leading `-`); `ExcludeFile`, `ReadExcludeFile`, and `WriteExcludeFile` validate `.git`, `info`, and `exclude` via `os.Lstat` (rejecting symlinks and unverified external `.git` worktree pointers) and write atomically via a temp file in the validated `info/` directory; `CommitFile` validates clean relative paths and commits only when staged diffs exist.

### 4. Personal Coding Style Store (`engine/internal/style`)

- Rejects control characters, newlines (`\r`/`\n`), and rules exceeding `MaxRuleLength` (`500` chars).
- Writes atomically via temp file + rename and refuses symlinks.
- Provides `AppendRule`, `ForgetRule`, `ReplaceRule`, `ListRules`, `CountRules`, and `CheckBudget` (`MaxRecommendedRules = 40`, `MaxRecommendedLines = 100`).
- Ambiguous substring matches in `ForgetRule` and `ReplaceRule` return an error listing candidates rather than modifying unintended rules.

### 5. Multi-Agent Syncer (`engine/internal/syncer`)

- `Sync(brain, opts)` distributes `CombinedInstructions()` and active skill directories (`disable-model-invocation: true` skipped) across **Codex**, **Claude Code**, **Cursor**, and **Antigravity** (`--project` / `--global`), rejecting symlinks inside source skills and destination instruction paths. Non-dry-run `Sync` and `Unsync` calls are serialized via `syncMu`.
- In `ScopeProject`, `Sync` reads `<brain>/projects/<slug>/` (unless `NoProjectMemory` / `--no-project-memory` is set; slug overridable via `ProjectName` / `--project-name`) and then local `<project>/.relic/memory.md` (when present and non-empty), appending them in that order (separated by `---`) inside the synced instruction block (`AGENTS.md`, `CLAUDE.md`, `.cursor/rules/relic.mdc`). Projects with neither are unchanged.
- Skill folders are staged into a sibling temp directory and atomically swapped into place (`swapDir`), so mid-copy failures or source symlinks never wipe an existing destination directory.
- Every Relic-created skill directory receives a `.relic-managed` marker (`managed-by: relic`). Existing directories lacking that marker are preserved and reported in `SkippedSkills` unless `Force` (`--force`) is true; symlinked destination dirs are always refused.
- `scripts/` subdirectories and executable-mode or executable-header (shebang/ELF/PE/Mach-O/JAR) files are skipped (deduplicated) and reported in `SkippedScripts`, while other non-allowlisted files (outside the 13 allowed extensions and `LICENSE`) are skipped (deduplicated) and reported in `SkippedNonAllowlisted`, unless `AllowScripts` (`--allow-scripts`) is true.
- `DryRun` (`--dry-run`) on both `Sync` and `Unsync` computes and reports exact planned changes without touching files, `.git/info/exclude`, or `sync-state.json`.
- Uses `<!-- relic:start -->` / `<!-- relic:end -->` markers in `AGENTS.md`, `CLAUDE.md`, and `GEMINI.md`; writes `.cursor/rules/relic.mdc` with `alwaysApply: true` frontmatter and records its SHA-256 hash in `sync-state.json`.
- `--exclude` writes a `# relic:start` / `# relic:end` block into `.git/info/exclude` (merging with previously synced paths from `sync-state.json`).
- `Unsync(opts)` removes Relic-managed instruction blocks (deleting files only if emptied), deletes `.cursor/rules/relic.mdc` only if its SHA-256 still matches `FileHashes` (otherwise preserves and reports in `SkippedFiles`), deletes only skill directories recorded in `sync-state.json` that still carry `.relic-managed`, and removes the Relic block from `.git/info/exclude`.
- Errors from `LoadSyncState`, `SaveSyncState`, and `config.Save` are propagated explicitly instead of being ignored.

### 6. Cross-Agent Project Memory (`engine/internal/memory`)

- Manages per-project handoff state in `<project>/.relic/memory.md` across five ordered Markdown sections (`Current Goal`, `Decisions & Context`, `Completed So Far`, `Next Steps`, `Blockers & Notes`), automatically recording UTC timestamp and current Git branch.
- Rejects symlinks on `.relic/`, `memory.md`, and `.git/info/exclude`; rejects non-regular files on read; enforces `MaxBytes` (`5 MiB`); and sanitizes bullet items to single lines without `\r`, `\n`, or NUL bytes.
- Writes atomically via temp file (`0600`) + rename inside `.relic/` (`0700`).
- `EnsureGitExclude` / `RemoveGitExclude` manage a `# relic:memory:start` / `# relic:memory:end` block in `.git/info/exclude` (via `gitops.ReadExcludeFile` / `gitops.WriteExcludeFile` for validated, symlink-safe worktree support) so local handoff state stays out of team commits unless `--track` is passed.
- `Clear` removes `.relic/memory.md` (and `.relic/` only if empty) and removes the exclude block.

### 6b. Brain-Backed Shared Project Memory (`engine/internal/project`)

- Manages optional per-project folders at `<brain>/projects/<slug>/` with four modular Markdown documents: `STATUS.md`, `PLAN.md`, `DECISIONS.md`, and `STYLE.md`.
- Resolves `<slug>` from the project's Git `origin` repo name (or folder basename if unset) with strict slug validation (`^[a-z0-9](?:[a-z0-9._-]{0,62}[a-z0-9])?$`, max 64 chars) and symlink/path-traversal guards (`MaxBytes = 5 MiB`).
- Reuses `internal/memory` rendering for `STATUS.md` and `internal/style` for project-specific `STYLE.md` rules and budget checks.
- Provides `RenderProject` (for `relic sync --project` injection before local `.relic/memory.md`) and `RenderBundle` (for `relic project export` and `relic compile` generating `dist/projects/<slug>.md` and `## Projects` entries in `dist/llms.txt`).

### 7. Embedded Starter Blueprint (`engine/internal/starter`)

- Embeds `engine/internal/starter/brain/` via `//go:embed all:brain` so `relic init` works offline and via `go install` / release binaries without requiring a local clone of `NCG77/relic`.
- `OpenSafeRoot` and `EnsureDirInRoot` (`root.go`) confine `relic init` destination writes (both embedded `starter.CopyTo` and `copyBrainBlueprint`) with `os.Root`, rejecting symlinked components and creating files with `os.O_CREATE|os.O_WRONLY|os.O_EXCL`.

### 8. Unified CLI & Local Stdio MCP (`engine/cmd/relic`)

- `main.go`, `handoff.go`, `project.go`, and `resolve.go`: CLI subcommands (`init`, `use`, `list`/`ls`, `sync`, `unsync`, `handoff`/`memory`, `project`/`proj`, `learn`, `forget`, `replace`, `pull`, `push`, `status`, `validate`, `compile`, `mcp`, `version`).
- `mcp.go`: Uses `github.com/modelcontextprotocol/go-sdk/mcp` (`&mcp.StdioTransport{}`) to expose:
  - Read tools (**7**, always registered): `get_style`, `list_skills`, `load_skill`, `load_profile`, `list_projects`, `get_project_context` (support `source?`, `branch?`, `refresh?`), and `get_project_memory` (`project_dir?`).
  - Write tools (registered **only** when `--allow-writes` is passed, bringing the total to **12**): `save_style_rule`, `replace_style_rule`, `forget_style_rule`, `save_project_context` (scoped to server `--source`/`--branch` defaults or active brain), and `save_project_memory`. All 5 write handlers serialize execution via a `sync.Mutex` (`writeMu`).
  - `load_skill` validates symlink freedom, containment within `brain.Dir`, and `MaxMarkdownBytes`.

### 9. CI, Security Scanning & Release Automation (`.github/`)

- `workflows/ci.yml`: Least-privilege (`contents: read`) cross-platform matrix (`ubuntu-latest`, `macos-latest`, `windows-latest`) running `go vet`, `go test -v -race -count=1 ./...` on Linux/macOS (`go test -v -count=1 ./...` on Windows), `govulncheck` on Linux, `go build`, and `validate ../starter-brain`.
- `workflows/codeql.yml`: Custom CodeQL workflow (`security-extended` queries) scanning `go` and `actions` on push, PR, and weekly schedule.
- `dependabot.yml`: Weekly update checks for Go modules (`/engine`) and GitHub Actions (`/`).
- `workflows/release.yml`: Tag-triggered (`v*`) with least-privilege top-level `contents: read`. A `verify` gate job runs `go vet ./...`, `go test -race -count=1 ./...`, and builds/validates `../starter-brain` before `build-and-release` (`needs: verify`, `contents: write`) cross-compiles Linux, macOS, and Windows (`amd64`/`arm64`) binaries with `CGO_ENABLED=0`, `-trimpath`, `-ldflags="-s -w -X main.version=${VERSION}"`, and SHA-256 `checksums.txt`.

## References

- [Root README](../README.md)
- [CLI & Stdio MCP](../engine/cmd/relic/main.go)
- [Brain Config](../engine/internal/config/config.go)
- [Git Operations](../engine/internal/gitops/gitops.go)
- [Style Store](../engine/internal/style/style.go)
- [Project Memory](../engine/internal/memory/memory.go)
- [Shared Project Memory](../engine/internal/project/project.go)
- [Agent Syncer](../engine/internal/syncer/syncer.go)
- [Embedded Starter](../engine/internal/starter/starter.go)
- [Skill Validator](../engine/internal/skill/validator.go)
- [Brain Compiler](../engine/internal/compiler/compiler.go)
- [CI Workflow](../.github/workflows/ci.yml)
- [Release Workflow](../.github/workflows/release.yml)
