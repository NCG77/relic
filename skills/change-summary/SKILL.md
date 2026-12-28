---
name: change-summary
description: Generate a structured code review summary, risk assessment, and manual test checklist from a git diff. Trigger when preparing a pull request, reviewing local changes, or summarizing a completed implementation diff.
license: MIT
profiles: [review]
---

# Change Summary

Turn raw `git diff` output into a crisp, reviewer-ready summary covering intent, changed files, edge-case risks, and actionable verification steps.

## Asset Template

Always format output using `assets/summary-template.md`. Preserve every top-level section so reviewers can scan consistently.

## Workflow

1. **Inspect the diff**:
   - Review uncommitted changes (`git diff`, `git status`) or branch changes against the base ref (`git diff main...HEAD`).
   - Read surrounding context for modified functions when the diff alone hides callers or invariants.
2. **Distill the intent**:
   - Write 1–3 sentences explaining *what* changed and *why*—not a file-by-file narration of individual lines.
3. **Inventory changed files**:
   - Group or list modified/added/deleted files with a one-line role description per file.
4. **Analyze risks & edge cases**:
   - Check backward compatibility, migrations, auth/permissions, concurrency, error paths, config defaults, and external API boundaries.
   - State concrete failure modes or assumptions rather than generic caveats. Write `None identified` only after explicitly checking these areas.
5. **Build the manual test checklist**:
   - Include specific, reproducible steps covering the happy path, key edge cases, and regression checks.
   - Mark checks as `[x]` only if actually executed and observed after the final edit; leave unrun manual checks as `[ ]`.
6. **Audit for noise**:
   - Verify no speculative claims, unverified test results, or redundant line-by-line recaps appear in the output.
