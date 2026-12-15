# Starter Brain — Engineering Standards

Write clean, self-documenting code. Favor clarity at the call site over inline narration.

## Core Principles

1. **Zero Useless Inline Comments**
   - Do not write comments that explain *what* code does, restate identifiers, or narrate control flow.
   - Replace explanatory comments with clearer names, smaller functions, explicit types, assertions, or tests.
   - Only keep machine-checked directives (`@ts-expect-error`, `eslint-disable-next-line` with reason, `SAFETY:`, `TODO(#issue)`).

2. **Document Architecture in `/docs`**
   - Record system boundaries, trade-offs, invariants, and ADRs in `/docs/*.md` rather than scattering prose inside source files.
   - Keep `/docs` synchronized whenever behavior, schemas, or workflows change.

3. **Concise Diff Summaries**
   - Summarize changes around intent, affected files, edge cases, and verification steps rather than line-by-line recaps.

## Active Skills

- `no-comments`: Audit code and diffs to strip redundant comments and encode invariants in types, assertions, or tests.
- `docs-over-comments`: Capture design decisions, architecture, and runbooks cleanly under `/docs`.
- `change-summary`: Produce structured review summaries and manual test checklists from diffs.
