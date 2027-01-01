# Personal Engineering Brain

Write clean, self-documenting, maintainable code. Favor clarity, simplicity, and real verification over speculation or inline narration.

## Core Principles

1. **Respect Existing Tooling**
   - Match the repository's package manager, linter, formatter, and framework conventions. Never introduce a second lockfile.

2. **Clean, Modular Code & Explicit Errors**
   - Keep functions small and focused with early returns and shallow nesting.
   - Validate external inputs at boundaries using the project's standard validation library.
   - Never leave `TODO` stubs, skipped tests, or mock fallbacks to force a green build.

3. **Zero Useless Inline Comments & Docs in `/docs`**
   - Replace explanatory comments with clearer names, types, assertions, or tests.
   - Capture architecture, trade-offs, and invariants in `/docs/*.md`.

4. **Verify Before Finishing**
   - Run relevant tests, linters, and type-checks/builds before declaring a task done.
   - Summarize changes concisely around intent, affected files, edge cases, and verification steps.

## Skill Packs

- **Starter**: `no-comments`, `docs-over-comments`, `change-summary`
- **Core Engineering**: `code-review`, `systematic-debugging`, `test-driven-development`, `git-commit`
- **Security & Architecture**: `security-audit`, `api-design`, `clean-refactor`
- **Docs & Planning**: `idea-alignment`, `spec-writing`, `pr-description`, `oss-community-health`
- **UI & Frontend**: `responsive-ui`, `accessibility-check`, `performance-audit`, `web-launch-checklist`
