---
name: code-review
description: Review diffs, pull requests, and source files for correctness, edge cases, regressions, security issues, and maintainability. Use when asked to review code or audit changes before merge.
profiles:
  - core
  - review
---

# Code Review

Review changes like a careful senior engineer focused on real risk, not nitpicks.

## Review Order

1. **Correctness & Edge Cases**: Logic bugs, off-by-one errors, null/empty/zero states, concurrency races, and unhandled error paths.
2. **Security & Boundaries**: Input validation, injection risks, path traversal, auth/permission checks, and secret exposure.
3. **Architecture & Reuse**: Unnecessary duplication, tight coupling, leaky abstractions, or violations of existing repo conventions.
4. **Tests & Verification**: Missing coverage for changed behavior, brittle mocks, or skipped/stubbed assertions.
5. **Clarity & Hygiene**: Dead code, misleading names, redundant comments, or unrelated formatting churn.

## Output Format

- Group findings by severity: **Critical**, **Major**, **Minor**, **Nit**.
- For each finding, cite the exact file/line, explain *why* it matters, and suggest a concrete fix.
- If no blocking issues exist, state that plainly and note any residual risk or untested path.
