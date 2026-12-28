---
name: spec-writing
description: Write crisp technical specs, architecture notes, and implementation plans before coding complex features. Use when scoping non-trivial changes, ADRs, or multi-step refactors.
profiles:
  - docs
  - planning
---

# Technical Spec & Planning

Clarify decisions before writing code so implementation stays fast and focused.

## Recommended Structure

1. **Goal & Non-Goals**: One-paragraph outcome plus explicit boundaries of what is out of scope.
2. **Design & Data Flow**: Key components, interfaces/schemas, and an ASCII or Mermaid diagram when helpful.
3. **Edge Cases & Risks**: Failure modes, security boundaries, migration/rollback needs, and performance constraints.
4. **Implementation Steps**: Ordered, minimal, independently verifiable tasks.
5. **Verification Plan**: Exact tests, builds, and manual checks proving the change works.

Keep specs scannable — tables and bullet lists over long prose.
