# Relic

Relic is a portable AI engineering brain system combining a canonical Markdown repository (`starter-brain/`), a Go validator, compiler, and Streamable HTTP MCP server (`engine/`), and a Next.js + Prisma web studio and public endpoint layer (`web/`).

## Architecture

```text
starter-brain/ (AGENTS.md + skills/*/SKILL.md)
  ├──► engine/ (Go 1.25)
  │      ├── relic-cli  ──► validate & compile ──► dist/{brain-full.md, llms.txt, profiles/*.md}
  │      └── relic-mcp  ──► Streamable HTTP (/mcp, /healthz) ──► fetches /u/<username>/{llms.txt,full,<profile>}
  │
  └──► web/ (Next.js 16 + Prisma)
         ├── /dashboard          ──► Split-pane SkillEditor, / CommandBar, GitHub ImportModal
         ├── /api/{skills,import}──► SQLite (local) / PostgreSQL (prod) via Prisma
         └── /u/<username>/*     ──► Public profile page + compiled /full, /llms.txt, /<profile>
```

| Layer | Directory | Responsibility |
| :--- | :--- | :--- |
| **Canonical Brain** | `starter-brain/` | Source-of-truth `AGENTS.md` engineering standards and Agent Skills Spec `skills/*/SKILL.md` modules (`no-comments`, `docs-over-comments`, `change-summary`). |
| **Go Engine & MCP** | `engine/` | `relic-cli` validates brain directories and compiles static bundles; `relic-mcp` exposes `list_skills`, `load_skill`, and `load_profile` over Streamable HTTP (`/mcp`). |
| **Web Studio & API** | `web/` | Interactive `/dashboard`, Zod + `gray-matter` validation (`safeParseSkillMd`), GitHub importer, shareable `/u/<username>` profile pages, and compiled text/markdown routes. |

---

## Clean Brain URLs & MCP

Every seeded or created brain is published at clean, deterministic URLs (compiled endpoints return `Cache-Control: public, s-maxage=60, stale-while-revalidate=300`):

| Endpoint | Content-Type | Purpose |
| :--- | :--- | :--- |
| `/u/<username>` | `text/html` | Shareable profile page with 1-click copy links, MCP config snippet, `AGENTS.md`, enabled skills, and **Clone / Import to My Relic**. |
| `/u/<username>/full` | `text/markdown; charset=utf-8` | Full compiled brain (`AGENTS.md` followed by all enabled skills). Paste or link directly in web chats. |
| `/u/<username>/llms.txt` | `text/plain; charset=utf-8` | Dynamic `llms.txt` index listing the `/full` URL, enabled skills, and available profile URLs. |
| `/u/<username>/<profile>` | `text/markdown; charset=utf-8` | Profile-filtered bundle (`AGENTS.md` + enabled skills matching `<profile>`, e.g. `coding`, `review`, `docs`, `core`). |

### Connecting `relic-mcp` to Antigravity, Cursor, or Claude Desktop

`relic-mcp` serves a Streamable HTTP MCP server at `/mcp` exposing three tools:

- `list_skills(username)` — Fetches `/u/<username>/llms.txt` to inspect available skills and profiles.
- `load_skill(username, skill_name)` — Fetches `/u/<username>/full` and extracts the Markdown instructions for `<skill_name>`.
- `load_profile(username, profile)` — Fetches `/u/<username>/<profile>` for task-specific bundles (e.g., `coding`, `review`).

Add the MCP server configuration (also copyable in 1 click from `/u/<username>`) to your client's MCP settings:

```json
{
  "mcpServers": {
    "relic": {
      "url": "https://your-relic-mcp-host.onrender.com/mcp"
    }
  }
}
```

For local development, point `"url"` to `"http://localhost:8080/mcp"`.

---

## Local Setup

### 1. Web App (`web/`)

Prerequisites: Node.js 20+ and npm.

```bash
cd web
npm install
cp .env.example .env
npx prisma db push
npx prisma db seed
npm run dev
```

- `web/.env.example` configures `DATABASE_URL="file:./dev.db"` (SQLite) for zero-config local runs.
- `npx prisma db seed` parses `../starter-brain` and seeds the default `ncg77` user, `Brain`, and `Skill` records.
- Open [http://localhost:3000](http://localhost:3000), [http://localhost:3000/dashboard](http://localhost:3000/dashboard), or [http://localhost:3000/u/ncg77](http://localhost:3000/u/ncg77).

Optional environment variables in `web/.env`:

| Variable | Purpose |
| :--- | :--- |
| `DATABASE_URL` | Prisma database connection string (`file:./dev.db` locally). |
| `GITHUB_TOKEN` | Optional GitHub PAT for higher API rate limits and private repos in `/api/import`. |
| `NEXT_PUBLIC_RELIC_MCP_URL` | Hosted `relic-mcp` endpoint displayed in `/u/<username>` copyable MCP config (defaults to `http://localhost:8080/mcp`). |

### 2. Go Engine & MCP Server (`engine/`)

Prerequisites: Go 1.25+.

```bash
cd engine
go build ./...
```

Validate and compile a filesystem brain with `relic-cli`:

```bash
go run ./cmd/relic-cli validate ../starter-brain
go run ./cmd/relic-cli compile ../starter-brain --out dist
```

Run `relic-mcp` locally against the Next.js server (`web/` running on port `3000`):

```bash
RELIC_API_URL=http://localhost:3000 PORT=8080 go run ./cmd/relic-mcp
```

Verify health:

```bash
curl http://localhost:8080/healthz
# ok
```

---

## `/` Commands & Studio (`/dashboard`)

The `/dashboard` workspace pairs a persistent `/` command bar (`CommandBar`) with a split-pane `SkillEditor` and a 1-click GitHub `ImportModal`.

### Slash Commands

| Command | Action |
| :--- | :--- |
| `/skills [query]` | Filter and jump to any skill in your brain. |
| `/new <name>` | Validate slug (`^[a-z0-9]+(-[a-z0-9]+)*$`, max 64 chars) and scaffold a new `SKILL.md`. |
| `/edit <name>` | Open a matching skill directly in the split-pane editor. |
| `/toggle <name>` | Enable or disable a skill in compiled `/u/<username>` exports without deleting it. |
| `/import` | Open the GitHub `ImportModal` (`owner/repo`, `github.com` tree/blob, or `raw.githubusercontent.com`). |
| `/export` | Copy your public `/u/<username>/full` URL to the clipboard. |

### Keyboard Shortcuts

| Shortcut | Action |
| :--- | :--- |
| `/` or `Cmd/Ctrl+K` | Open or toggle the `CommandBar`. |
| `Esc` | Close the active `CommandBar` or `ImportModal`. |
| `Cmd/Ctrl+S` | Save the active `SKILL.md` or `AGENTS.md` draft when valid and modified. |

---

## Production Deploy

### 1. Deploy `web/` on Vercel

1. Import the repository in Vercel and set **Root Directory** to `web`.
2. Provision a PostgreSQL database (for example, Neon or Supabase) and update `datasource db` in `web/prisma/schema.prisma` to `provider = "postgresql"` if switching from the local SQLite default.
3. Configure environment variables in Vercel:
   - `DATABASE_URL` — Your PostgreSQL connection string.
   - `NEXT_PUBLIC_RELIC_MCP_URL` — Your deployed `relic-mcp` URL (e.g. `https://your-relic-mcp.onrender.com/mcp`).
   - `GITHUB_TOKEN` *(optional)* — For authenticated GitHub skill discovery in `/api/import`.
4. Set the build/migration command so the schema and starter brain are provisioned:
   ```bash
   npx prisma db push && npx prisma db seed && npm run build
   ```

### 2. Deploy `engine/` (`relic-mcp`) on Render or Fly.io

`engine/Dockerfile` builds a static scratch image exposing port `8080` and running `/relic-mcp`:

- **Docker Context / Root Directory**: `engine` (Dockerfile: `engine/Dockerfile`)
- **Environment Variables**:
  - `RELIC_API_URL=https://your-relic-app.vercel.app` (your deployed Vercel `web/` origin)
  - `PORT=8080`
- **Health Check Path**: `/healthz` (`GET /healthz` returns `200 ok`)
- **MCP Endpoint**: `/mcp` (Streamable HTTP)

Once deployed, set `NEXT_PUBLIC_RELIC_MCP_URL=https://<your-mcp-host>/mcp` on Vercel and redeploy `web/` so `/u/<username>` surfaces the live MCP snippet automatically.

---

## Related Documentation

- [Architecture](./docs/architecture.md)
- [Web README](./web/README.md)
