# Documentation Style Guide

Conventions for creating and maintaining Markdown documentation under `/docs`.

## 1. File Organization

Keep `/docs` flat where practical and group ADRs under `/docs/adr/`:

```text
docs/
  architecture.md        # System boundaries, data flow, key components
  setup.md               # Local environment, dependencies, running tests
  adr/
    0001-record-format.md
    0002-auth-session-strategy.md
```

Rules for file placement:
- **Update before creating**: Search existing `/docs/*.md` files and extend the matching topic rather than fragmenting knowledge across small files.
- **Use lowercase kebab-case** for filenames (`billing-webhooks.md`, `0003-event-bus.md`).
- **One concern per page**: Split a document only when it exceeds ~300 lines or covers unrelated subsystems.

## 2. Document Structure

Every `/docs/*.md` file should follow a predictable skeleton:

1. **Title (`# Topic`)** followed by a 1–2 sentence summary explaining what the reader will learn.
2. **Overview / Diagram** (optional) showing component relationships or data flow.
3. **Details / Contracts** using short sections, tables, or bulleted invariants.
4. **References** linking to relevant source directories, schemas, or sibling docs.

### ADR Structure (`/docs/adr/NNNN-title.md`)

Use four concise sections for Architecture Decision Records:
- **Status**: `Proposed | Accepted | Superseded by ADR-NNNN`
- **Context**: Problem statement, constraints, and forces at play.
- **Decision**: What was chosen and how it applies.
- **Consequences**: Trade-offs, operational impact, and rejected alternatives.

## 3. Tone and Clarity

- **Direct and factual**: Write in active voice, present tense ("The worker acknowledges messages after committing", not "Messages will be acknowledged").
- **Concrete over vague**: Name exact modules, environment variables, endpoints, and error codes.
- **Zero filler**: Skip introductory pleasantries, speculative roadmaps, or restating basic language features.
- **Explain the *why***: Source code shows *how* something runs; docs explain *why* constraints exist and what breaks if they change.

## 4. Linking and Maintenance

- Use relative Markdown links between docs (`[Architecture](./architecture.md)`) so links work both locally and on Git hosting.
- Reference code paths cleanly (e.g., `src/auth/session.ts`) rather than copying large code snippets that drift out of date.
- Whenever a PR changes public contracts, schemas, or workflows, update the corresponding `/docs` file in the same change.
