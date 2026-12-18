# Relic Architecture

This document defines the component boundaries, Go compilation and MCP server pipeline, Prisma data model, Agent Skills Spec validation rules, HTTP API contracts, public `/u/<username>/*` endpoints, and dashboard UI architecture across Relic.

## Overview

Relic treats a filesystem brain (`AGENTS.md` + `skills/*/SKILL.md`) as the canonical source of truth, compiling static artifacts and serving MCP tools via `engine/` while persisting and publishing interactive brains via Prisma and Next.js in `web/`.

```text
starter-brain/ (AGENTS.md + skills/*/SKILL.md)
  ├──► engine/relic-cli ──► ValidateBrainDir ──► Compile ──► dist/{brain-full.md, llms.txt, profiles/*.md}
  └──► web/prisma/seed.ts ──► safeParseSkillMd (Zod + gray-matter) ──► SQLite / PostgreSQL (User, Brain, Skill)
                                                                              ▲
                                                                              │
                                 /dashboard (CommandBar, SkillEditor, ImportModal) ──► /api/{skills, import}
                                                                              │
                                                                              ▼
                             /u/<username>/{page, full, llms.txt, <profile>} (lib/compiler.ts + CopyLinksBar)
                                                                              ▲
                                                                              │
                                 engine/relic-mcp (Streamable HTTP /mcp, /healthz) ──► list_skills, load_skill, load_profile
```

## Go Engine & MCP Server

Module `github.com/NCG77/relic/engine` (Go 1.25.0, `gopkg.in/yaml.v3`, `github.com/modelcontextprotocol/go-sdk v1.9.1`) powers both the `relic-cli` static compiler and the `relic-mcp` Streamable HTTP MCP server.

### 1. Parsing (`engine/internal/skill/parser.go`)

- `ParseFile(path)` reads a `SKILL.md` file, resolves its parent directory name via `filepath.Base(filepath.Dir(absPath))`, and delegates to `Parse`.
- `Parse(content, parentDirName, filePath)` strips any UTF-8 BOM (`\uFEFF`), normalizes `\r\n` and `\r` line endings to `\n`, requires opening and closing `---` frontmatter lines, unmarshals YAML into `Frontmatter`, and trims leading/trailing newlines from `Body`.

### 2. Directory & Skill Validation (`engine/internal/skill/validator.go`)

- `ValidateBrainDir(dir)` verifies `dir` exists as a directory, reads a non-empty `AGENTS.md` (normalizing line endings and stripping BOM), and inspects `skills/`.
- Every subdirectory inside `skills/` (sorted alphabetically; non-directory entries skipped) must contain a `SKILL.md` file.
- Each parsed skill passes through `ValidateSkill(s)` and a duplicate-name check (`seenNames`). Resulting `Brain.Skills` are sorted lexicographically by `Name`.

### 3. Compilation (`engine/internal/compiler/compiler.go`)

`Compile(brainDir, outDir)` defaults blank `outDir` values to `"dist"`, runs `ValidateBrainDir`, aborts on any `ValidationError`, and emits:

| Artifact | Path | Contents |
| :--- | :--- | :--- |
| Full bundle | `<outDir>/brain-full.md` | `AGENTS.md` followed by all active skills (`disable-model-invocation: false`) |
| Index | `<outDir>/llms.txt` | Title and summary from `AGENTS.md`, link to `brain-full.md`, all skills (marking `disable-model-invocation: true` as `manual-only`), and links to generated profile bundles |
| Profile bundles | `<outDir>/profiles/<profile>.md` | `AGENTS.md` followed by active skills tagged with `<profile>`, deduplicated per skill |

### 4. CLI Contract (`engine/cmd/relic-cli/main.go`)

| Command | Flags | Exit Codes |
| :--- | :--- | :--- |
| `relic-cli validate <dir>` | `-h`, `--help` | `0` valid/help, `1` I/O or validation error, `2` usage error |
| `relic-cli compile <dir> [--out <out-dir>]` | `--out`, `-o`, `--out=`, `-o=`, `-h`, `--help` | `0` compiled/help, `1` I/O, validation, or write error, `2` usage/flag error |

### 5. Streamable HTTP MCP Server (`engine/cmd/relic-mcp/main.go`)

`relic-mcp` serves an MCP server (`mcp.NewStreamableHTTPHandler`) over HTTP and delegates reads to the Next.js public brain endpoints.

- **Configuration**:
  - `RELIC_API_URL`: Upstream `web/` base URL (defaults to `http://localhost:3000`; trailing slashes trimmed).
  - `PORT`: HTTP listen port (defaults to `8080`).
- **HTTP Endpoints**:
  - `/mcp`: Streamable HTTP MCP endpoint.
  - `GET /healthz`: Returns `200` `text/plain; charset=utf-8` with body `ok`.
- **Transport & Resilience**:
  - Upstream HTTP client uses a `15s` request timeout and caps response bodies at `10 MiB` (`maxBodyBytes`).
  - HTTP server sets `ReadHeaderTimeout: 10s` and performs graceful shutdown (`10s` timeout) on `SIGINT` / `SIGTERM`.
- **MCP Tools**:

| Tool | Input Schema | Upstream Endpoint | Behavior |
| :--- | :--- | :--- | :--- |
| `list_skills` | `{ username: string }` | `GET /u/<username>/llms.txt` | Returns the user's `llms.txt` skills and profiles index as `TextContent`. |
| `load_skill` | `{ username: string, skill_name: string }` | `GET /u/<username>/full` | Normalizes CRLF, locates `## Skill: \`<skill_name>\``, and extracts the section up to the `\n---\n` separator before the next `## Skill:` heading (or EOF). |
| `load_profile` | `{ username: string, profile: string }` | `GET /u/<username>/<profile>` | Returns the profile-filtered Markdown bundle for `<profile>`. |

### 6. Container Image (`engine/Dockerfile`)

`engine/Dockerfile` builds a minimal static image for `relic-mcp`:

- **Builder stage (`golang:1.25-alpine`)**: Installs `ca-certificates`, downloads Go modules, and builds `./cmd/relic-mcp` with `CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w"`.
- **Runtime stage (`scratch`)**: Copies `/etc/ssl/certs/ca-certificates.crt` and `/relic-mcp`, exposes `8080`, sets `ENV PORT=8080`, and runs `ENTRYPOINT ["/relic-mcp"]`.

## Web Data Model

The Next.js 16.5.2 application (`web/`) uses Prisma 6.19.3 (`web/prisma/schema.prisma`) with `provider = "sqlite"` and `DATABASE_URL` (`file:./dev.db` locally) while keeping column types compatible with PostgreSQL migrations.

| Model | Key Fields & Constraints | Relationships |
| :--- | :--- | :--- |
| `User` | `id` (`cuid`), `username` (unique), `name`, `createdAt` | `1:1` optional `brain` (`Brain?`) |
| `Brain` | `id` (`cuid`), `userId` (unique), `agentsMd`, `updatedAt` | Belongs to `User` (`onDelete: Cascade`); `1:N` `skills` (`Skill[]`) |
| `Skill` | `id` (`cuid`), `brainId`, `name`, `description`, `content`, `profilesJson` (default `"[]"`), `enabled` (default `true`), `sourceUrl` (`String?`), `updatedAt`; `@@unique([brainId, name])` | Belongs to `Brain` (`onDelete: Cascade`) |

- `profilesJson` stores a JSON-serialized string array (`string[]`) rather than a native array column so the schema works identically on SQLite and PostgreSQL.
- `Skill.content` stores only the trimmed Markdown body after YAML frontmatter; `name`, `description`, and `profilesJson` store the parsed frontmatter fields.
- `web/src/lib/db.ts` caches the `PrismaClient` instance on `globalThis` outside production to prevent connection exhaustion across Next.js hot reloads.
- `web/prisma/seed.ts` locates `../starter-brain` (or `./starter-brain`), parses `skills/*/SKILL.md` with `parseSkillMd(..., { expectedFolderName })`, and idempotently upserts user `ncg77`, its `Brain`, and its `Skill` records.

## Web API Specification

All Day 2 API handlers resolve the active brain for `DEFAULT_USERNAME` (`"ncg77"`) via `getActiveBrain()` in `web/src/app/api/_lib/brain.ts` (creating an empty `Brain` if the user exists without one) and return JSON payloads with `{ error: string }` on failures.

### DTO Shapes

```ts
interface BrainDTO {
  id: string;
  username: string;
  agentsMd: string;
  updatedAt: string; // ISO-8601
}

interface SkillDTO {
  id: string;
  brainId: string;
  name: string;
  description: string;
  content: string; // Markdown body without frontmatter
  profiles: string[];
  profilesJson: string;
  enabled: boolean;
  sourceUrl: string | null;
  updatedAt: string; // ISO-8601
}
```

### `GET /api/skills`, `POST /api/skills`, `PATCH /api/skills`

Defined in `web/src/app/api/skills/route.ts`.

| Method | Request Headers & Body | Success Response | Error Codes |
| :--- | :--- | :--- | :--- |
| `GET` | None | `200` `{ brain: BrainDTO, skills: SkillDTO[] }` (sorted by `name` ascending) | `404` default user `ncg77` not seeded |
| `POST` | `Content-Type: application/json`<br>`{ rawMarkdown: string, enabled?: boolean, sourceUrl?: string \| null }`<br>**or** `{ name, description, content?, profiles?, enabled?, sourceUrl? }` | `201` `{ skill: SkillDTO }` | `400` invalid JSON, non-object body, invalid field types, or `safeParseSkillMd` failure<br>`404` default user `ncg77` not seeded<br>`409` duplicate `name` in active brain |
| `PATCH` | `Content-Type: application/json`<br>`{ agentsMd: string }` | `200` `{ brain: BrainDTO }` | `400` invalid JSON or non-string `agentsMd`<br>`404` default user `ncg77` not seeded |

```bash
curl -s http://localhost:3000/api/skills

curl -s -X POST http://localhost:3000/api/skills \
  -H "Content-Type: application/json" \
  -d '{"name":"api-review","description":"Review HTTP contracts.","content":"# api-review\n\nCheck status codes.","profiles":["review"]}'

curl -s -X PATCH http://localhost:3000/api/skills \
  -H "Content-Type: application/json" \
  -d '{"agentsMd":"# Engineering Rules\n\nKeep PRs atomic."}'
```

### `PATCH /api/skills/[id]`, `DELETE /api/skills/[id]`

Defined in `web/src/app/api/skills/[id]/route.ts`. Both operations verify `id` belongs to the active `brainId`.

| Method | Request Headers & Body | Success Response | Error Codes |
| :--- | :--- | :--- | :--- |
| `PATCH` | `Content-Type: application/json`<br>Any subset of `{ rawMarkdown?: string, name?, description?, content?, profiles?, enabled?: boolean, sourceUrl?: string \| null }` | `200` `{ skill: SkillDTO }` | `400` invalid JSON, invalid types, `safeParseSkillMd` failure, or empty update payload<br>`404` default user or skill not found<br>`409` renamed skill conflicts with existing `name` |
| `DELETE` | None | `200` `{ deletedId: string }` | `404` default user or skill not found |

When structured fields (`name`, `description`, `content`, `profiles`) are sent without `rawMarkdown`, the handler merges them with existing column values, serializes via `buildRawSkillMarkdown()`, and validates the resulting document with `safeParseSkillMd()`.

```bash
curl -s -X PATCH http://localhost:3000/api/skills/<skill-id> \
  -H "Content-Type: application/json" \
  -d '{"enabled":false}'

curl -s -X DELETE http://localhost:3000/api/skills/<skill-id>
```

### `POST /api/import`

Defined in `web/src/app/api/import/route.ts`. Discovers `SKILL.md` files from GitHub, validates each against `safeParseSkillMd(..., { expectedFolderName })` (when inside a named parent directory), and optionally persists selected skills.

#### Supported GitHub URL Formats

| Input Format | Resolution Behavior |
| :--- | :--- |
| `owner/repo` | Queries repo default branch via GitHub API and scans tree recursively for `(^\|/)SKILL\.md$` |
| `https://github.com/owner/repo` (optional `.git`) | Queries repo default branch and scans tree recursively for `SKILL.md` |
| `https://github.com/owner/repo/tree/<branch>[/<subpath>]` | Scans `<branch>` tree recursively, restricted to `<subpath>` when provided |
| `https://github.com/owner/repo/blob/<branch>/<path>` | Fetches single raw file from `raw.githubusercontent.com` |
| `https://raw.githubusercontent.com/<owner>/<repo>/<branch>/<path>` (also supports `/refs/heads/<branch>/...`) | Fetches single raw file directly |

Outbound GitHub requests send `User-Agent: Relic-Importer`, `Accept: application/vnd.github+json` for GitHub API calls, and `Authorization: Bearer ${GITHUB_TOKEN}` when `process.env.GITHUB_TOKEN` is set. Repository tree blobs are fetched with bounded concurrency (`MAX_FETCH_CONCURRENCY = 8`).

#### Request & Response Modes

- **Preview mode** (default, when neither `?commit=true` nor `body.commit === true` is set):
  - Request (`Content-Type: application/json`): `{ url: string }`
  - Response `200`: `{ url: string, skills: ImportedSkillPreview[] }` where each preview includes `{ name, description, profiles, body, rawMarkdown, path, sourceUrl, valid, error?, alreadyExists }`.
- **Commit mode** (`POST /api/import?commit=true` or `{ commit: true }` in body):
  - Request (`Content-Type: application/json`): `{ url: string, selectedNames?: string[], commit?: boolean }`
  - Filters valid previews to `selectedNames` (when provided; non-empty array required in commit mode), deduplicates by `name`, and runs `prisma.$transaction` upserts setting `enabled: true` and `sourceUrl`.
  - Response `200`: `{ imported: SkillDTO[], count: number }`.
- **Error codes**:
  - `400`: Invalid JSON, non-empty `url` missing, invalid `selectedNames`, unsupported GitHub URL format, or no valid skills matched for commit.
  - `404`: Default user `ncg77` not seeded, or GitHub repository/file returned `404`.
  - `502`: Upstream GitHub rate limit (`403`/`429`) or network/API error.

```bash
# Preview skills from a repository or single SKILL.md blob URL
curl -s -X POST http://localhost:3000/api/import \
  -H "Content-Type: application/json" \
  -d '{"url":"https://github.com/cursor/plugins/blob/main/pstack/skills/no-comments/SKILL.md"}'

# Commit selected valid skills into the database
curl -s -X POST "http://localhost:3000/api/import?commit=true" \
  -H "Content-Type: application/json" \
  -d '{"url":"owner/repo","selectedNames":["no-comments"]}'
```

## Public Brain Endpoints & Web Compiler

`web/src/lib/compiler.ts` mirrors the Go compilation format directly from Prisma `Brain` and `Skill` records so public endpoints serve live database state without shelling out to `relic-cli`.

### Compiler Functions (`web/src/lib/compiler.ts`)

- `compileFullBrain(brain, skills)`: Filters to enabled skills (`enabled !== false`) and emits `agentsMd` followed by each skill formatted with `---`, `## Skill: \`<name>\``, `> **Description:** ...`, and `> **Profiles:** ...`.
- `compileProfile(brain, skills, profile)`: Trims `profile` and filters enabled skills whose `profiles` (or JSON-parsed `profilesJson`) include `profile`. Returns `null` when `profile` is blank or no enabled skill matches.
- `compileLlmsTxt(username, baseUrl, skills)`: Builds an `llms.txt` index with `# <username> — Relic Brain`, a `/u/<username>/full` link, enabled skill links (`#skill-<name>` anchors with single-line descriptions truncated at `240` chars), and sorted deduplicated `/u/<username>/<profile>` links.

### Public Routes (`/u/<username>/*`)

All compiled text/markdown route handlers query `user` with `brain` and enabled skills ordered by `name` ascending, returning `404` (`text/plain; charset=utf-8`) when the user or brain is missing and setting `Cache-Control: public, s-maxage=60, stale-while-revalidate=300` on `200` responses.

| Route | Source | Content-Type | Response & Error Behavior |
| :--- | :--- | :--- | :--- |
| `GET /u/<username>` | `web/src/app/u/[username]/page.tsx` | `text/html` | Server-rendered profile page inside `<Suspense>`. Calls `notFound()` (`404`) when user/brain is absent; renders `AGENTS.md`, enabled `SKILL.md` cards (`http:`/`https:`-validated `sourceUrl` links), `CopyLinksBar`, and `CloneBrainButton`. |
| `GET /u/<username>/full` | `web/src/app/u/[username]/full/route.ts` | `text/markdown; charset=utf-8` | `200` output of `compileFullBrain`; `404` if user or brain not found. |
| `GET /u/<username>/llms.txt` | `web/src/app/u/[username]/llms.txt/route.ts` | `text/plain; charset=utf-8` | Resolves `baseUrl` from `x-forwarded-host` / `host` and `x-forwarded-proto` (defaulting `http` for `localhost`/`127.0.0.1`, `https` otherwise, fallback `request.url` or `http://localhost:3000`) and returns `compileLlmsTxt`; `404` if user or brain not found. |
| `GET /u/<username>/<profile>` | `web/src/app/u/[username]/[profile]/route.ts` | `text/markdown; charset=utf-8` | `200` output of `compileProfile`; `404` if user/brain missing or `compileProfile` returns `null`. |

```bash
curl -s http://localhost:3000/u/ncg77/llms.txt
curl -s http://localhost:3000/u/ncg77/full
curl -s http://localhost:3000/u/ncg77/coding
```

### Share & Clone Components (`web/src/components/CopyLinksBar.tsx`)

- **`CopyLinksBar`**: Renders copy/open controls for `/u/<username>/full`, `/u/<username>/llms.txt`, and `/u/<username>/<profile>` (always listing `"coding"` and `"review"` alongside any skill-defined profiles), plus a copyable `mcpServers.relic` JSON config pointing to `process.env.NEXT_PUBLIC_RELIC_MCP_URL` (falling back to `http://localhost:8080/mcp`).
- **`CloneBrainButton`**: Iterates through the profile's enabled `CloneableSkill[]` items and submits `POST /api/skills` into the active user's brain, summarizing imported (`200`/`201`), existing (`409`), and failed counts with a link to `/dashboard`.

## Day 2 Dashboard & Command Bar Architecture

`web/src/app/dashboard/page.tsx` orchestrates the client workspace state (`brain`, `skills`, `mode: "skill" | "agents"`, `selectedSkillId`, `importOpen`, and toast notifications) over three core components:

- **`CommandBar` (`web/src/components/CommandBar.tsx`)**:
  - Built on `cmdk` with controlled `shouldFilter={false}` ranking.
  - Global keyboard listener opens the palette on `/` (when focus is not inside `INPUT`, `TEXTAREA`, `SELECT`, or `contentEditable`) and toggles on `Cmd/Ctrl+K`; `Escape` closes.
  - `parseSearch()` routes input into `/skills [query]`, `/new <name>` (validated live against `SKILL_NAME_REGEX` and max length `64`), `/edit <name>`, `/toggle <name>`, `/import` (opens `ImportModal`), and `/export` (copies `${origin}/u/${username}/full`, defaulting `username` to `"ncg77"`).
- **`ImportModal` (`web/src/components/ImportModal.tsx`)**:
  - Two-phase modal: submits `{ url }` to `POST /api/import` for discovery, renders `Valid`, `Invalid`, and `Already in brain` status badges with Select All / Deselect All controls for valid skills, then submits `{ url, selectedNames }` to `POST /api/import?commit=true` and invokes `onImported()` to refresh dashboard state.
- **`SkillEditor` (`web/src/components/SkillEditor.tsx`)**:
  - Supports `"skill"` (`SKILL.md`) and `"agents"` (`AGENTS.md`, with a 40-line budget badge) modes, remounting a keyed `SkillEditorSession` whenever the active skill (`skill:<id>:<updatedAt>`) or `AGENTS.md` snapshot changes.
  - **Round-trip serialization**: Because `Skill.content` in Prisma stores only the Markdown body, `serializeSkill()` reconstructs the full `SKILL.md` document (`---` YAML frontmatter + `skill.content`) via `gray-matter` (using a `Buffer` shim in the browser when `globalThis.Buffer` is undefined).
  - **Live validation & preview**: Every edit runs `safeParseSkillMd(draft)` in the browser to drive the `Valid Spec` / `Spec Error` status pill and gate saving. `extractMarkdownBody(draft)` strips leading frontmatter so the right-hand `MarkdownPreview` renders only the Markdown body alongside parsed `profiles`, `license`, `disable-model-invocation`, `sourceUrl`, and trigger `description` metadata.
  - **Persistence**: `Cmd/Ctrl+S` or the Save button sends `rawMarkdown` to `PATCH /api/skills/[id]` (or `agentsMd` to `PATCH /api/skills`), where the server re-validates via `safeParseSkillMd` and splits frontmatter fields back into Prisma columns.

## Agent Skills Spec Validation Rules

Both the Go engine (`engine/internal/skill/validator.go`) and the TypeScript parser (`web/src/lib/skill-parser.ts`) enforce the Agent Skills Spec contract:

| Rule | Go (`validator.go`) | TypeScript (`skill-parser.ts`) |
| :--- | :--- | :--- |
| Frontmatter delimiters | Opening and closing `---` lines required | `gray-matter` YAML block must be non-empty object |
| `name` format | `^[a-z0-9]+(-[a-z0-9]+)*$`, `<= 64` runes and bytes (`MaxNameLength`) | `SKILL_NAME_REGEX` (`^[a-z0-9]+(-[a-z0-9]+)*$`), length `1..64` |
| Directory parity | `name` must equal parent directory name when `DirName` is non-empty | `fm.name` must equal `options.expectedFolderName` when provided |
| `description` | Trimmed string non-empty, `<= 1024` runes (`MaxDescriptionLength`) | Trimmed string non-empty, `val.length <= 1024` |
| `license` | Optional string | Optional non-empty string (`min(1)`) |
| `profiles` | Each item non-empty, `<= 64` chars, no `..`, `/`, or `\`, matches `^[a-z0-9]+([_-][a-z0-9]+)*$` | Optional array of non-empty strings (`min(1)`) |
| `disable-model-invocation` | Optional boolean | Optional boolean |
| Markdown body | Non-empty after `strings.TrimSpace` | Non-empty after `trim()` |

## References

- [Root README](../README.md)
- [Web README](../web/README.md)
- [Engine CLI](../engine/cmd/relic-cli/main.go)
- [Engine MCP Server](../engine/cmd/relic-mcp/main.go)
- [Engine Dockerfile](../engine/Dockerfile)
- [Skill Parser (Go)](../engine/internal/skill/parser.go)
- [Skill Validator (Go)](../engine/internal/skill/validator.go)
- [Brain Compiler (Go)](../engine/internal/compiler/compiler.go)
- [Prisma Schema](../web/prisma/schema.prisma)
- [Database Seed](../web/prisma/seed.ts)
- [Skill Parser (TypeScript)](../web/src/lib/skill-parser.ts)
- [Web Brain Compiler (TypeScript)](../web/src/lib/compiler.ts)
- [API Routes](../web/src/app/api/)
- [Public Brain Routes](../web/src/app/u/)
- [Dashboard & Components](../web/src/components/)
- [Documentation Style Guide](../starter-brain/skills/docs-over-comments/references/doc-style.md)
