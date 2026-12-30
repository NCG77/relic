# Relic — Usage & Step-by-Step Guide

Relic is a **Git-first personal AI engineering brain**. You keep your engineering rules (`AGENTS.md`), personal coding taste (`STYLE.md`), and modular workflows (`skills/*/SKILL.md`) in your own GitHub repository, and a single Go binary (`relic`) connects them directly to **Claude Code**, **Cursor**, **Codex**, and **Antigravity**.

No web app, no database, and no background HTTP server required.

---

## Workflow Architecture

![Relic Workflow Architecture](./images/workflow-architecture.svg)

1. **Brain Repo (GitHub or Local Clone):** Holds `AGENTS.md`, `STYLE.md`, and `skills/*/SKILL.md` (with optional branches like `main`, `work`, or `frontend`).
2. **`relic` CLI (Single Go Binary):** Clones and pins remote repos (manual `relic pull --dry-run` / `relic pull` with diff), validates specs, manages `STYLE.md`, safely syncs skills (`.relic-managed`, skips `scripts/` by default), and runs a read-only local `stdio` MCP server (`--allow-writes` opt-in).
3. **Coding Agents:** Read synced rules/skills directly from disk **or** call `relic mcp` over `stdin`/`stdout`.
4. **Memory Feedback Loop:** Whenever you correct the AI or run `relic learn`, `STYLE.md` updates atomically and commits locally — run `relic push` whenever you want to publish changes to GitHub.

---

## Prerequisites

- **Git** installed and available on `PATH`.
- **No Go required** if downloading a prebuilt binary from [GitHub Releases](https://github.com/NCG77/relic/releases).
- **Go 1.25+** only if building from source.

---

## Step 1: Install `relic`

### Option A — Prebuilt Binary from GitHub Releases (No Go Required)

1. Go to [GitHub Releases](https://github.com/NCG77/relic/releases) and download the binary matching your OS and architecture plus `checksums.txt`:
   - Windows: `relic_<version>_windows_amd64.exe` or `relic_<version>_windows_arm64.exe`
   - macOS: `relic_<version>_darwin_arm64` (Apple Silicon) or `relic_<version>_darwin_amd64` (Intel)
   - Linux: `relic_<version>_linux_amd64` or `relic_<version>_linux_arm64`
2. Verify the SHA-256 hash against `checksums.txt`:

   **Windows (PowerShell):**
   ```powershell
   Get-FileHash .\relic_v0.1.0_windows_amd64.exe -Algorithm SHA256
   Get-Content .\checksums.txt | Select-String "windows_amd64"
   ```

   **Linux / macOS:**
   ```bash
   # Linux
   sha256sum -c --ignore-missing checksums.txt
   # macOS
   shasum -a 256 relic_v0.1.0_darwin_arm64
   grep darwin_arm64 checksums.txt
   ```

3. Rename and place the binary on your `PATH`:

   **Windows (PowerShell):**
   ```powershell
   New-Item -ItemType Directory -Force "$HOME\.local\bin" | Out-Null
   Move-Item .\relic_v0.1.0_windows_amd64.exe "$HOME\.local\bin\relic.exe"
   # Add $HOME\.local\bin to your user PATH if not already present, then reopen terminal
   ```

   **Linux / macOS:**
   ```bash
   chmod +x ./relic_v0.1.0_darwin_arm64
   sudo mv ./relic_v0.1.0_darwin_arm64 /usr/local/bin/relic
   ```

### Option B — Direct `go install` (Go 1.25+ & Git)

```bash
go install github.com/NCG77/relic/engine/cmd/relic@latest
```

Make sure your Go bin directory (`go env GOBIN` if set, otherwise `go env GOPATH`/bin) is on your `PATH`. Because `engine` is a subdirectory module and release tags use `v*` (not `engine/v*`), `@latest` installs the latest commit on the default branch.

### Option C — Build from Source (Go 1.25+ & Git)

**macOS / Linux:**
```bash
git clone https://github.com/NCG77/relic.git
cd relic/engine
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o relic ./cmd/relic
```

**Windows (PowerShell):**
```powershell
git clone https://github.com/NCG77/relic.git
cd relic\engine
$env:CGO_ENABLED = "0"
go build -trimpath -ldflags="-s -w" -o relic.exe ./cmd/relic
Remove-Item Env:CGO_ENABLED
```

Verify installation:
```bash
relic --help
```

---

## Step 2: Create Your Own Personal Brain Repo

Keep `NCG77/relic` untouched as the parent engine + blueprint. Create your own clean repository containing only your Markdown brain (no `engine/` code, zero merge conflicts):

```bash
# Scaffolds the full starter-brain blueprint (embedded inside relic — works offline)
relic init my-brain
cd my-brain
git init
git add .
git commit -m "init personal brain"
```

*(Optional)* Create a private or public GitHub repository and push it:
```bash
git remote add origin https://github.com/<your-username>/my-brain.git
git branch -M main
git push -u origin main
```

You can also initialize from any existing GitHub brain or branch:
```bash
relic init my-brain --from https://github.com/NCG77/relic
relic init work-brain --from https://github.com/<your-username>/my-brain --branch work
```

### What Lives Inside a Brain Repo
```text
my-brain/
├── AGENTS.md                        # Always-on engineering standards
├── STYLE.md                         # Your personal coding style & taste
└── skills/
    ├── no-comments/SKILL.md
    ├── docs-over-comments/
    │   ├── SKILL.md
    │   └── references/doc-style.md
    └── change-summary/
        ├── SKILL.md
        └── assets/summary-template.md
```

---

## Step 3: Point Relic at Your Brain (or Any Public Repo / Branch)

```bash
# Use your local clone (recommended for saving STYLE.md updates and pushing to GitHub)
relic use ./my-brain

# Switch branches on your local brain repo
relic use ./my-brain --branch work

# Use any public GitHub repo directly (stored under ~/.relic/brains/, stays pinned)
relic use https://github.com/NCG77/relic            # auto-detects starter-brain/
relic use owner/my-brain@work                       # specific branch
relic use https://github.com/owner/repo/tree/work/my-brain  # branch + subpath

# Preview or apply remote updates explicitly (never auto-pulls silently)
relic pull --dry-run
relic pull
relic use owner/my-brain@work --refresh
```

Inspect what is currently active:
```bash
relic status
```

*(Set `RELIC_HOME` if you want to store `config.json`, `sync-state.json`, and cached repos outside `~/.relic`.)*

---

## Step 4: Connect Your Coding Agents

You can use **file sync** (zero MCP config), **local stdio MCP** (enables live AI memory updates), or **both**.

### Option A — File Sync (`relic sync`)

Sync merged `AGENTS.md` + `STYLE.md` + active `skills/` into a project or globally:

```bash
# Preview changes without modifying disk
relic sync --project --exclude --dry-run

# Sync into the current project (all 4 agents)
relic sync --project

# Stealth mode for team/work repos: hides synced files in .git/info/exclude (never edits .gitignore)
relic sync --project --exclude

# Sync globally into user home directories
relic sync --global

# Opt into overwriting existing unmanaged skill folders (skipped by default)
relic sync --project --force

# Opt into copying scripts/ and executable files from skills (skipped by default)
relic sync --project --allow-scripts

# Filter specific agents or skill profile
relic sync --project --agents claude,cursor --profile coding
```

| Agent | `--project` Files | `--global` Files |
| :--- | :--- | :--- |
| **Claude Code** | `CLAUDE.md`, `.claude/skills/<name>/` | `~/.claude/CLAUDE.md`, `~/.claude/skills/<name>/` |
| **Cursor** | `.cursor/rules/relic.mdc` (`alwaysApply: true`), `.cursor/skills/<name>/` | `~/.cursor/skills/<name>/` |
| **Codex / Universal** | `AGENTS.md`, `.agents/skills/<name>/` | `~/.codex/AGENTS.md`, `~/.agents/skills/<name>/` |
| **Antigravity** | `AGENTS.md`, `.agents/skills/<name>/` | `~/.gemini/GEMINI.md`, `~/.gemini/config/skills/<name>/` |

Relic wraps injected instructions in `<!-- relic:start -->` / `<!-- relic:end -->` markers in `AGENTS.md`, `CLAUDE.md`, and `GEMINI.md` so existing rules stay untouched (Cursor's `.cursor/rules/relic.mdc` is a dedicated Relic-managed file).

To cleanly preview or remove Relic-managed files, blocks, unmodified `relic.mdc`, synced `.relic-managed` skill folders, and `.git/info/exclude` entries:
```bash
relic unsync --project --dry-run
relic unsync --project
relic unsync --global
```

### Option B — Local Stdio MCP (`relic mcp`)

Add this snippet once to Antigravity, Claude Code, Cursor, or Codex. Your agent spawns `relic mcp` directly over `stdin`/`stdout` in **read-only mode by default** — no ports or background processes:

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

*(On Windows, if `relic.exe` is not on your `PATH`, pass the full path as `"command"`, e.g. `"C:\\Users\\you\\.local\\bin\\relic.exe"`.)*

Pin to a specific repo/branch, or pass `"--allow-writes"` if you explicitly want the AI to edit `STYLE.md`:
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

| MCP Tool | Mode | Arguments | What It Does |
| :--- | :--- | :--- | :--- |
| `get_style` | Read (default) | `source?`, `branch?`, `refresh?` | Loads merged `AGENTS.md` + `STYLE.md` (with budget warnings if over limit). |
| `list_skills` | Read (default) | `source?`, `branch?`, `refresh?` | Lists available skills, descriptions, and profiles. |
| `load_skill` | Read (default) | `skill_name`, `source?`, `branch?`, `refresh?` | Loads full `SKILL.md` instructions for `<skill_name>`. |
| `load_profile` | Read (default) | `profile`, `source?`, `branch?`, `refresh?` | Loads merged instructions + all active skills tagged with `<profile>`. |
| `save_style_rule` | `--allow-writes` | `rule`, `section?` | Appends a rule to `STYLE.md` and creates a local `git commit`. |
| `replace_style_rule` | `--allow-writes` | `old_match`, `new_rule`, `section?` | Replaces a uniquely matching rule in `STYLE.md` and commits locally. |
| `forget_style_rule` | `--allow-writes` | `match` | Removes a uniquely matching rule from `STYLE.md` and commits locally. |

---

## Step 5: Save & Evolve Your Coding Style (`STYLE.md`)

From the terminal (or by telling your AI *"remember I prefer early returns"* when MCP is connected with `--allow-writes`):

```bash
# Add a new rule
relic learn "Prefer early returns over deeply nested conditionals."
relic learn --section "Error Handling" "Always wrap errors with %w and actionable context."

# Update an existing rule (unique substring match)
relic replace "Prefer early returns" "Use guard clauses with early returns."

# Remove an outdated rule (unique substring match)
relic forget "guard clauses"

# Push saved local commits back to GitHub
relic push
```

Pull updates on another machine:
```bash
relic pull
relic sync --project
```

*(Relic warns when `STYLE.md` exceeds the recommended soft budget of 40 rules / 100 lines so your agent's context window stays concise.)*

---

## Step 6: Using Branches for Different Contexts

Maintain separate setups inside your own personal brain repo without creating multiple repositories:

```bash
# Personal coding defaults
relic use ./my-brain --branch main

# Company / team rules in a separate branch
cd ./my-brain
git checkout -b work
# Edit AGENTS.md, STYLE.md, skills/ for work conventions, then commit & push
git push -u origin work

# Switch to your work brain anytime
relic use owner/my-brain@work
relic sync --project --exclude
```

Or keep one `main` branch and tag skills with `profiles: [coding]`, `profiles: [review]`, `profiles: [docs]`, then sync or load by profile:
```bash
relic sync --project --profile coding
```

---

## Validate & Compile Static Bundles

```bash
# Validate AGENTS.md, optional STYLE.md, and all skills/*/SKILL.md
relic validate ./my-brain

# Compile portable Markdown bundles (brain-full.md, llms.txt, profiles/*.md)
relic compile ./my-brain --out dist
```

---

## Publishing a GitHub Release (Maintainers)

`.github/workflows/release.yml` automatically builds all 6 cross-platform binaries (`linux`, `darwin`, `windows` × `amd64`, `arm64`), generates `checksums.txt`, and publishes a GitHub Release whenever a `v*` tag is pushed:

```bash
git tag v0.1.1
git push origin v0.1.1
```

*(Ensure **Settings → Actions → General → Workflow permissions** allows read and write permissions for workflows on GitHub.)*

---

## Security Built-In

- Accepts only `https://github.com/...`, `git@github.com:...`, `owner/repo[@branch]` slugs, and local paths (`http://`, `ext::`, `fd::`, `git::`, and non-GitHub hosts are rejected).
- Git commands run with `GIT_TERMINAL_PROMPT=0`, disabled hooks (`core.hooksPath=`), `submodule.recurse=false`, `--no-recurse-submodules` on `clone`/`fetch`, strict branch/subpath checks, and disabled `ext`/`fd` protocols in `runGit`.
- Symlinks are rejected across brain validation, skill syncing, blueprint copying, and `load_skill`, with a `5 MiB` file-size cap on brain Markdown files.
- `relic sync` refuses to overwrite existing skill folders lacking `.relic-managed` (unless `--force` is passed) and skips `scripts/` plus executable/script files (unless `--allow-scripts` is passed).
- `relic unsync` removes only Relic-tracked, `.relic-managed` skill folders recorded in `$RELIC_HOME/sync-state.json` (`0600` permissions).
- Remote brains stay pinned until you run `relic pull` (with `--dry-run` diff preview) or pass `--refresh`; `relic mcp` is read-only unless `--allow-writes` is passed.

---

## Further Reading

- [README](../README.md)
- [Complete Command Reference](./commands.md)
- [Architecture Specification](./architecture.md)
