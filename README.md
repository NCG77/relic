# Relic

Relic is a portable AI engineering brain system combining a canonical Markdown skill repository, a Go validator and compiler CLI, and a Next.js + Prisma web studio.

## Core Capabilities

- **Starter Brain (`starter-brain/`)**: Canonical `AGENTS.md` engineering standards and three Agent Skills Spec v1 skills (`no-comments`, `docs-over-comments`, `change-summary`).
- **Go Engine (`engine/`)**: Go 1.23 module (`github.com/NCG77/relic/engine`) providing `relic-cli` to validate brain repositories and compile `brain-full.md`, `llms.txt`, and `profiles/*.md`.
- **Web Foundation (`web/`)**: Next.js 16.5.2 (App Router), TypeScript, Tailwind CSS v4, and Prisma 6.19.3 backed by SQLite locally with a PostgreSQL-ready relational schema (`User`, `Brain`, `Skill`).
- **Landing Page (`/`)**: Introduces clean brain URLs (`/u/ncg77`, `/u/ncg77/full`, `/u/ncg77/llms.txt`), links to `/dashboard`, and includes an interactive `/` command preview for all six slash commands.
- **Interactive Dashboard (`/dashboard`)**: Full-screen workspace for editing `AGENTS.md` and managing `SKILL.md` modules stored in Prisma via `/api/skills`, `/api/skills/[id]`, and `/api/import`.
- **`/` Command Bar (`CommandBar`)**: Keyboard-first `cmdk` palette opened with `/` or `Cmd/Ctrl+K` (`Esc` closes) supporting:
  - `/skills [query]` — Filter and jump to any skill in the brain
  - `/new <name>` — Validate slug (`^[a-z0-9]+(-[a-z0-9]+)*$`, max 64 chars) and scaffold a new `SKILL.md`
  - `/edit <name>` — Open a matching skill in the editor
  - `/toggle <name>` — Enable or disable a skill from the keyboard
  - `/import` — Open the GitHub `ImportModal`
  - `/export` — Copy the public `/u/<username>/full` brain URL to the clipboard
- **Split-Pane `SkillEditor`**: Side-by-side raw Markdown editor and live preview with real-time Zod spec validation (`safeParseSkillMd()`), `Cmd/Ctrl+S` save shortcut, `AGENTS.md` 40-line budget indicator, enable/disable switch, and two-step delete confirmation.
- **1-Click GitHub `ImportModal`**: Discovers `SKILL.md` files from `owner/repo`, `github.com` repo/tree/blob URLs, or `raw.githubusercontent.com` URLs, validates each against the Agent Skills Spec (including parent folder name parity), flags skills already in the brain, and upserts selected valid skills via `POST /api/import?commit=true`.

## Repository Layout

```text
Relic/
├── starter-brain/              # Canonical AGENTS.md + skills/*/SKILL.md
├── engine/                     # Go validator, compiler, and relic-cli
├── web/                        # Next.js + Prisma app and shared skill-parser
│   └── src/
│       ├── app/
│       │   ├── api/            # /api/skills, /api/skills/[id], /api/import, _lib/brain.ts
│       │   ├── dashboard/      # Interactive /dashboard workspace
│       │   └── page.tsx        # Landing page (/) with interactive command preview
│       ├── components/         # CommandBar, ImportModal, SkillEditor
│       └── lib/                # Prisma client singleton and Zod skill-parser
└── docs/                       # Architecture and system contracts
```

## Agent Skills Spec Contract

Each skill lives at `skills/<skill-name>/SKILL.md` and starts with YAML frontmatter delimited by `---`, followed by a non-empty Markdown body:

| Field | Required | Constraints |
| :--- | :--- | :--- |
| `name` | Yes | 1–64 chars; matches `^[a-z0-9]+(-[a-z0-9]+)*$`; must equal parent directory name `<skill-name>` |
| `description` | Yes | Non-empty after trimming; at most 1024 characters |
| `license` | No | Non-empty string when provided |
| `profiles` | No | List of non-empty profile slugs (Go engine enforces `^[a-z0-9]+([_-][a-z0-9]+)*$`, max 64 chars, no path traversal) |
| `disable-model-invocation` | No | Boolean (defaults to `false`); when `true`, excludes the skill from compiled `brain-full.md` and `profiles/*.md` bundles while keeping it listed in `llms.txt` as `manual-only` |

Every brain directory must also contain a non-empty `AGENTS.md` file at its root.

## Quickstart

### Go Engine (`engine/`)

Run from `engine/`:

```bash
go run ./cmd/relic-cli validate ../starter-brain
go run ./cmd/relic-cli compile ../starter-brain --out dist
```

`compile` writes `<out>/brain-full.md`, `<out>/llms.txt`, and `<out>/profiles/<profile>.md` (defaults `--out` to `dist`).

### Web App (`web/`)

Run from `web/`:

```bash
npm install
cp .env.example .env
npx prisma db push
npx prisma db seed
npm run dev
npm run build
```

`npx prisma db seed` parses `../starter-brain` using `web/src/lib/skill-parser.ts` and upserts the default `ncg77` user, brain, and skills into the configured database. Open [http://localhost:3000](http://localhost:3000) for the landing page or [http://localhost:3000/dashboard](http://localhost:3000/dashboard) for the brain studio.

## Documentation

- [Architecture](./docs/architecture.md) — Go engine pipeline, web data model, Day 2 API specification, dashboard component architecture, and Agent Skills Spec rules.
- [Web README](./web/README.md) — Next.js workspace scripts, routes, keyboard shortcuts, Prisma setup, and environment variables.
