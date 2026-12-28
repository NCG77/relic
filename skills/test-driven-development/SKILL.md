---
name: test-driven-development
description: Design and implement features or bug fixes using a failing-test-first red-green-refactor loop. Use when building new logic, APIs, or fixing regressions that benefit from executable specs.
profiles:
  - core
  - coding
  - testing
---

# Test-Driven Development

Encode expected behavior in a failing test before writing production code.

## Loop

1. **Red**: Write the smallest focused test that fails for the right reason (missing behavior or reproduced bug).
2. **Green**: Write the minimal clean implementation needed to make that test pass. No speculative extras.
3. **Refactor**: Remove duplication and improve naming/structure while keeping all tests green.

## Quality Checklist

- Cover happy path, boundary conditions, empty/invalid inputs, and error paths.
- Assert observable behavior and contracts rather than private implementation details.
- Never delete, weaken, or skip failing tests to make a suite pass.
- Match the repository's existing test framework and file-naming conventions.
