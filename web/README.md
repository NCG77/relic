# Relic Web

Next.js 16.5.2 (App Router), TypeScript, Tailwind CSS v4, and Prisma 6.19.3 workspace for the Relic web studio and brain API.

## Prerequisites

- Node.js 20+ and npm
- Local SQLite (configured by default via `.env.example`) or a PostgreSQL `DATABASE_URL`

## Local Setup

Run from `web/`:

```bash
npm install
cp .env.example .env
npx prisma db push
npx prisma db seed
npm run dev
```

Open [http://localhost:3000](http://localhost:3000) for the landing page, [http://localhost:3000/dashboard](http://localhost:3000/dashboard) for the interactive workspace, or [http://localhost:3000/u/ncg77](http://localhost:3000/u/ncg77) for the seeded public brain profile.

### Environment Variables

| Variable | Required | Purpose |
| :--- | :--- | :--- |
| `DATABASE_URL` | Yes | Prisma connection string (`file:./dev.db` in `.env.example`) |
| `GITHUB_TOKEN` | No | Personal access token sent as `Authorization: Bearer <token>` by `POST /api/import` for higher GitHub API rate limits and private repo access |
| `NEXT_PUBLIC_RELIC_MCP_URL` | No | Public Streamable HTTP URL for `relic-mcp` displayed in the copyable `mcpServers.relic` snippet on `/u/[username]` (defaults to `http://localhost:8080/mcp`) |

## Available Scripts

| Script | Command | Purpose |
| :--- | :--- | :--- |
| `dev` | `next dev` | Start the local Next.js development server |
| `build` | `next build` | Create a production build |
| `start` | `next start` | Serve the production build |
| `lint` | `eslint` | Run ESLint across the workspace |
| `test` | `tsx --test src/lib/__tests__/skill-parser.test.ts` | Run the TypeScript `skill-parser` tests |

## Routes

### Pages

- `/` (`src/app/page.tsx`) — Landing page with clean brain URL links, `/dashboard` navigation, and an interactive slash command preview.
- `/dashboard` (`src/app/dashboard/page.tsx`) — Interactive brain workspace with `AGENTS.md` & skill sidebar, `/` `CommandBar`, split-pane `SkillEditor`, and GitHub `ImportModal`.
- `/u/[username]` (`src/app/u/[username]/page.tsx`) — Public shareable brain profile rendering `AGENTS.md`, enabled `SKILL.md` cards, `CopyLinksBar`, and `CloneBrainButton` (`404` when user or brain is missing).

### Public Brain Endpoints

Compiled endpoints below return `Cache-Control: public, s-maxage=60, stale-while-revalidate=300` on `200` and `404` (`text/plain; charset=utf-8`) when the user, brain, or profile is missing:

- `GET /u/[username]/full` (`src/app/u/[username]/full/route.ts`) — Returns `text/markdown; charset=utf-8` compiled via `compileFullBrain` (`AGENTS.md` + all enabled skills).
- `GET /u/[username]/llms.txt` (`src/app/u/[username]/llms.txt/route.ts`) — Returns `text/plain; charset=utf-8` index generated via `compileLlmsTxt` using forwarded or request host headers.
- `GET /u/[username]/[profile]` (`src/app/u/[username]/[profile]/route.ts`) — Returns `text/markdown; charset=utf-8` compiled via `compileProfile` for enabled skills matching `[profile]`.

### API Endpoints

- `GET /api/skills` (`src/app/api/skills/route.ts`) — Returns `{ brain, skills }` for the active brain (`ncg77`).
- `POST /api/skills` (`src/app/api/skills/route.ts`) — Validates and creates a skill from `rawMarkdown` or structured fields.
- `PATCH /api/skills` (`src/app/api/skills/route.ts`) — Updates `agentsMd` on the active brain.
- `PATCH /api/skills/[id]` (`src/app/api/skills/[id]/route.ts`) — Updates a skill's markdown/frontmatter, `enabled` flag, or `sourceUrl`.
- `DELETE /api/skills/[id]` (`src/app/api/skills/[id]/route.ts`) — Deletes a skill by `id` from the active brain.
- `POST /api/import` (`src/app/api/import/route.ts`) — Discovers and validates `SKILL.md` files from GitHub (`owner/repo`, `github.com` repo/tree/blob, or `raw.githubusercontent.com` URLs); commits selected valid skills when `?commit=true` (or `commit: true`) is passed.

## Keyboard Shortcuts (`/dashboard`)

| Shortcut | Scope | Action |
| :--- | :--- | :--- |
| `/` | Global (outside inputs, textareas, selects, and contenteditable elements) | Open `CommandBar` |
| `Cmd/Ctrl+K` | Global | Toggle `CommandBar` |
| `Esc` | `CommandBar` / `ImportModal` | Close active overlay |
| `Cmd/Ctrl+S` | `SkillEditor` | Save current `SKILL.md` or `AGENTS.md` changes when valid and dirty |

## Key Files

- `prisma/schema.prisma` — Defines `User`, `Brain`, and `Skill` models (`SQLite` locally, PostgreSQL-compatible types).
- `prisma/seed.ts` — Reads `../starter-brain`, validates every `SKILL.md` via `parseSkillMd`, and upserts the `ncg77` user, brain, and skills.
- `src/lib/db.ts` — Exports the `globalThis`-cached `prisma` client singleton.
- `src/lib/skill-parser.ts` — Exports `safeParseSkillMd`, `parseSkillMd`, `SkillParseError`, and Zod schemas (`skillFrontmatterSchema`, `SKILL_NAME_REGEX`) enforcing the Agent Skills Spec.
- `src/lib/compiler.ts` — Exports `compileFullBrain`, `compileProfile`, and `compileLlmsTxt` (plus `CompilerBrain` / `CompilerSkill` types) for the `/u/[username]/*` endpoints.
- `src/app/api/_lib/brain.ts` — Shared active-brain resolver (`DEFAULT_USERNAME = "ncg77"`), JSON body reader, DTO mappers, and frontmatter serializer.
- `src/components/CommandBar.tsx` — Slash-command palette (`/skills`, `/new`, `/edit`, `/toggle`, `/import`, `/export`).
- `src/components/SkillEditor.tsx` — Split-pane raw Markdown editor + preview with live Zod validation and `Skill.content` round-trip serialization.
- `src/components/ImportModal.tsx` — Two-step GitHub discovery and selective import modal.
- `src/components/CopyLinksBar.tsx` — Exports `CopyLinksBar` (1-click copy links for `/full`, `/llms.txt`, profile URLs, and `NEXT_PUBLIC_RELIC_MCP_URL`-backed MCP JSON config) and `CloneBrainButton` (clones public skills into the active brain via `POST /api/skills`).

## Related Documentation

- [Root README](../README.md)
- [Architecture](../docs/architecture.md)
