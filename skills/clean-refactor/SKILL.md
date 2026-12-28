---
name: clean-refactor
description: Restructure existing code for clarity, modularity, and lower complexity without changing observable behavior. Use when simplifying messy functions, removing duplication, or untangling tight coupling.
profiles:
  - coding
  - review
---

# Clean Refactor

Improve internal structure while preserving external behavior.

## Principles

- **Small Verified Steps**: Confirm tests pass before refactoring, change one structural concern at a time, and re-run tests after each step.
- **Flatten Control Flow**: Use guard clauses and early returns instead of deeply nested `if`/`else` pyramids.
- **Remove Real Duplication**: Extract shared helpers when two or more blocks encode the exact same invariant or transformation. Do not force premature abstractions across unrelated flows.
- **Decompose Long Functions**: Split multi-responsibility functions along natural phase boundaries with clear names.
- **Zero Drive-By Churn**: Avoid renaming unrelated files, reformatting untouched code, or mixing refactors with new features in the same commit.
