---
name: pr-description
description: Draft concise, reviewer-friendly pull request descriptions covering intent, key changes, risk areas, and exact verification steps. Use when opening a PR or handing off work for review.
profiles:
  - git
  - docs
  - review
---

# PR Description

Give reviewers context fast without narrating the entire diff line by line.

## Template

```markdown
## Summary
- Why this change is needed and what user/system behavior changed.

## Key Changes
- Area/file grouping highlighting non-obvious decisions and contract changes.

## Risk & Edge Cases
- Breaking changes, migrations, security implications, or rollout notes (or "None").

## Verification
- Exact commands run and observed results (tests, lint, type-check, manual checks).
```

Never claim checks passed unless you actually ran them.
