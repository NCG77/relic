# Relic Web

Next.js 16.5.2 (App Router), TypeScript, Tailwind CSS v4, and Prisma 6.19.3 workspace for the Relic web foundation.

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

Open [http://localhost:3000](http://localhost:3000) once the dev server starts.

## Available Scripts

| Script | Command | Purpose |
| :--- | :--- | :--- |
| `dev` | `next dev` | Start the local Next.js development server |
| `build` | `next build` | Create a production build |
| `start` | `next start` | Serve the production build |
| `lint` | `eslint` | Run ESLint across the workspace |
| `test` | `tsx --test src/lib/__tests__/skill-parser.test.ts` | Run the TypeScript `skill-parser` tests |

## Key Files

- `prisma/schema.prisma` — Defines `User`, `Brain`, and `Skill` models (`SQLite` locally, PostgreSQL-compatible types).
- `prisma/seed.ts` — Reads `../starter-brain`, validates every `SKILL.md` via `parseSkillMd`, and upserts the `ncg77` user, brain, and skills.
- `src/lib/db.ts` — Exports the `globalThis`-cached `prisma` client singleton.
- `src/lib/skill-parser.ts` — Exports `safeParseSkillMd`, `parseSkillMd`, `SkillParseError`, and Zod schemas (`skillFrontmatterSchema`, `SKILL_NAME_REGEX`) enforcing the Agent Skills Spec.
- `src/app/` — App Router entrypoint (`layout.tsx`, `page.tsx`, `globals.css`).

## Related Documentation

- [Root README](../README.md)
- [Architecture](../docs/architecture.md)
