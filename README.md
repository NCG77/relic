# Relic

Relic is a portable AI engineering brain system combining a canonical Markdown skill repository, a Go validator and compiler CLI, and a Next.js + Prisma web foundation.

## Day 1 Foundation

- **Starter Brain (`starter-brain/`)**: Canonical `AGENTS.md` engineering standards and three Agent Skills Spec v1 skills (`no-comments`, `docs-over-comments`, `change-summary`).
- **Go Engine (`engine/`)**: Go 1.23 module (`github.com/NCG77/relic/engine`) providing `relic-cli` to validate brain repositories and compile `brain-full.md`, `llms.txt`, and `profiles/*.md`.
- **Web Foundation (`web/`)**: Next.js 16.5.2 (App Router), TypeScript, Tailwind CSS v4, and Prisma 6.19.3 backed by SQLite locally with a PostgreSQL-ready relational schema (`User`, `Brain`, `Skill`).

## Repository Layout

```text
Relic/
├── starter-brain/       # Canonical AGENTS.md + skills/*/SKILL.md
├── engine/              # Go validator, compiler, and relic-cli
├── web/                 # Next.js + Prisma app and shared skill-parser
└── docs/                # Architecture and system contracts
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

`npx prisma db seed` parses `../starter-brain` using `web/src/lib/skill-parser.ts` and upserts the default `ncg77` user, brain, and skills into the configured database.

## Documentation

- [Architecture](./docs/architecture.md) — Go engine pipeline, web data model, and Agent Skills Spec validation rules.
- [Web README](./web/README.md) — Next.js workspace scripts, Prisma setup, and module inventory.
