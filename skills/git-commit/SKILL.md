---
name: git-commit
description: Inspect working tree state, split changes into atomic Conventional Commits, and ensure clean Git hygiene without committing secrets or unrelated files. Use when staging, committing, or preparing a branch to push.
profiles:
  - core
  - git
  - review
---

# Git Commit Hygiene

Keep Git history readable, reversible, and safe.

## Checklist

1. **Inspect First**: Review `git status` and `git diff` (staged and unstaged). Never stage blind.
2. **Safety Check**: Verify no `.env`, API keys, tokens, private keys, local databases, build artifacts, or conflict markers are staged. Respect `.gitignore`.
3. **Atomic Grouping**: Split unrelated edits into separate commits rather than one giant dump.
4. **Conventional Commit Format**:
   - `feat(scope): ...` for new behavior
   - `fix(scope): ...` for bug fixes
   - `refactor(scope): ...` for non-behavioral restructuring
   - `docs: ...` for documentation only
   - `chore: ...` for tooling/config/cleanup
   - `ci: ...` for workflow changes
5. **Explain Intent**: Write concise imperative subjects describing *why* or *what capability* changed.
