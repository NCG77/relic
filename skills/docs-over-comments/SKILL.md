---
name: docs-over-comments
description: Guide writing and updating structured Markdown files under /docs instead of placing long explanations or architectural rationale in inline code comments. Trigger when introducing architectural decisions, system boundaries, non-obvious invariants, or workflow changes.
license: MIT
profiles: [core, docs, coding]
---

# Docs Over Comments

Keep source files lean and self-explanatory by moving system-level context, design rationale, and cross-cutting contracts into `/docs`.

## Reference

Follow the structure, tone, and linking conventions in `references/doc-style.md` for every document you create or update.

## When to Write or Update `/docs`

Update `/docs` instead of adding multi-line inline comments when a change introduces or modifies:
- **Architecture & boundaries**: Service responsibilities, data flow, or module ownership.
- **Architectural Decision Records (ADRs)**: Choosing one technology, protocol, or schema over alternatives.
- **Cross-cutting invariants**: Ordering guarantees, idempotency keys, retry/backoff rules, or security boundaries spanning multiple files.
- **Operational workflows**: Local setup, environment variables, migrations, or deployment steps.

Do **not** create `/docs` pages for trivial implementation details already clear from function signatures and tests.

## Workflow

1. **Identify durable context**: Separate code-level mechanics (which belong in names, types, and tests) from architectural *why* and system contracts (which belong in `/docs`).
2. **Check existing `/docs`**: Search `/docs` first and update an existing document when the topic already has a home. Create a new file only for a distinct subsystem or ADR.
3. **Draft using `references/doc-style.md`**:
   - Lead with a one-sentence purpose.
   - Use scannable headings, concrete tables, and exact file/symbol references.
   - Record trade-offs and rejected alternatives in ADRs so future contributors do not repeat dead ends.
4. **Cross-link cleanly**: Link related `/docs` pages to each other and reference exact workspace paths without duplicating content across pages.
5. **Remove stale source comments**: If the explanation previously lived in an inline comment block, strip the inline block once `/docs` captures the contract.

## Quick Decision Matrix

| Context Type | Where It Belongs |
| :--- | :--- |
| Parameter units or preconditions | Variable names, types, assertions |
| Why two services communicate asynchronously | `/docs/architecture.md` or `/docs/adr/NNNN-*.md` |
| Retry limits and dead-letter policy | `/docs/queues.md` + typed constants + tests |
| Local dev database seeding steps | `/docs/setup.md` or `README.md` |
