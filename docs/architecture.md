# Relic Architecture

This document defines the Day 1 component boundaries, Go compilation pipeline, Prisma data model, and Agent Skills Spec validation rules across Relic.

## Overview

Relic treats a filesystem brain (`AGENTS.md` + `skills/*/SKILL.md`) as the canonical source of truth, compiling portable artifacts via the Go engine and syncing validated records into the web database via Prisma.

```text
starter-brain/ (AGENTS.md + skills/*/SKILL.md)
  ├──► engine (relic-cli) ──► ValidateBrainDir ──► Compile ──► dist/{brain-full.md, llms.txt, profiles/*.md}
  └──► web/prisma/seed.ts ──► parseSkillMd (Zod + gray-matter) ──► SQLite / PostgreSQL (User, Brain, Skill)
```

## Go Engine Pipeline

Module `github.com/NCG77/relic/engine` (Go 1.23, `gopkg.in/yaml.v3`) splits parsing, validation, and compilation into two internal packages driven by `engine/cmd/relic-cli/main.go`.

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

## Web Data Model

The Next.js 16.5.2 application (`web/`) uses Prisma 6.19.3 (`web/prisma/schema.prisma`) with `provider = "sqlite"` and `DATABASE_URL` (`file:./dev.db` locally) while keeping column types compatible with PostgreSQL migrations.

| Model | Key Fields & Constraints | Relationships |
| :--- | :--- | :--- |
| `User` | `id` (`cuid`), `username` (unique), `name`, `createdAt` | `1:1` optional `brain` (`Brain?`) |
| `Brain` | `id` (`cuid`), `userId` (unique), `agentsMd`, `updatedAt` | Belongs to `User` (`onDelete: Cascade`); `1:N` `skills` (`Skill[]`) |
| `Skill` | `id` (`cuid`), `brainId`, `name`, `description`, `content`, `profilesJson` (default `"[]"`), `enabled` (default `true`), `sourceUrl` (`String?`), `updatedAt`; `@@unique([brainId, name])` | Belongs to `Brain` (`onDelete: Cascade`) |

- `profilesJson` stores a JSON-serialized string array (`string[]`) rather than a native array column so the schema works identically on SQLite and PostgreSQL.
- `web/src/lib/db.ts` caches the `PrismaClient` instance on `globalThis` outside production to prevent connection exhaustion across Next.js hot reloads.
- `web/prisma/seed.ts` locates `../starter-brain` (or `./starter-brain`), parses `skills/*/SKILL.md` with `parseSkillMd(..., { expectedFolderName })`, and idempotently upserts user `ncg77`, its `Brain`, and its `Skill` records.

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
- [Engine CLI](../engine/cmd/relic-cli/main.go)
- [Skill Parser (Go)](../engine/internal/skill/parser.go)
- [Skill Validator (Go)](../engine/internal/skill/validator.go)
- [Brain Compiler (Go)](../engine/internal/compiler/compiler.go)
- [Prisma Schema](../web/prisma/schema.prisma)
- [Database Seed](../web/prisma/seed.ts)
- [Skill Parser (TypeScript)](../web/src/lib/skill-parser.ts)
- [Documentation Style Guide](../starter-brain/skills/docs-over-comments/references/doc-style.md)
