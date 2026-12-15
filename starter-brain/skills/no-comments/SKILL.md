---
name: no-comments
description: Audit source code and diffs to remove redundant or explanatory inline comments and replace real invariants with types, assertions, unit tests, or lint rules. Trigger when writing new code, refactoring, or reviewing diffs for comment clutter.
license: MIT
profiles: [core, coding, review]
---

# No Comments

Eliminate noisy inline comments so code communicates intent directly through structure, naming, types, assertions, and tests.

## Core Rule

Code should explain *what* and *how* on its own. If you feel compelled to write a comment, first fix the code so the comment is unnecessary.

## Audit Workflow

1. **Collect the target surface**: Inspect modified files or the active diff (`git diff` or staged changes).
2. **Classify every comment** using the taxonomy below:
   - **Delete immediately**: Narratives, section banners (`// --- helpers ---`), restated names (`// get user by id`), commented-out dead code, or changelog remarks.
   - **Refactor into code**: Long blocks with step comments (`// 1. validate input`) → extract well-named functions (`validateOrderInput(order)`).
   - **Encode as invariants**: Business constraints, preconditions, or non-obvious edge rules → convert into strict types, runtime assertions, unit tests, or lint rules.
   - **Retain only if strictly required**: Tooling directives with justification (e.g., `// eslint-disable-next-line ... -- reason`), public API docstrings required by the project, or a rare `SAFETY:` / `WORKAROUND(<ticket>):` tag linking to an issue or `/docs` note.
3. **Apply cleanups**: Remove redundant comments and apply the structural replacement (rename, extract helper, add type/assertion/test).
4. **Verify**: Run the project's typechecker, linter, and tests to confirm behavior is unchanged and newly encoded invariants hold.

## Replacement Patterns

| Comment Smell | Replace With |
| :--- | :--- |
| `// Check if user is active and verified` | Extract predicate: `isEligibleUser(user)` |
| `// Must be > 0 or division fails` | Runtime assertion or branded/positive type + unit test |
| `// Step 2: normalize email` | Extract helper: `normalizeEmail(rawEmail)` |
| `// Timeout in milliseconds` | Rename variable/constant: `REQUEST_TIMEOUT_MS` |
| `// Old implementation kept just in case` | Delete (Git history preserves old code) |
| `// Do not reorder these fields` | Add a unit test asserting field order or schema snapshot |

## Examples

### Refactor narrative comments into named helpers and assertions

Before:
```ts
// Calculate total with tax
function calc(items: Item[], rate: number) {
  // rate must be between 0 and 1
  let s = 0;
  for (const i of items) {
    s += i.p * i.q; // price times quantity
  }
  return s * (1 + rate);
}
```

After:
```ts
function calculateTotalWithTax(items: readonly LineItem[], taxRate: number): number {
  if (taxRate < 0 || taxRate > 1) {
    throw new RangeError(`taxRate must be within [0, 1], received ${taxRate}`);
  }
  const subtotal = items.reduce((sum, item) => sum + item.price * item.quantity, 0);
  return subtotal * (1 + taxRate);
}
```

### Move cross-module constraints to tests and `/docs`

Before:
```python
# Webhook handler expects UTC ISO-8601 strings; changing this breaks billing sync.
timestamp = dt.isoformat()
```

After:
- Enforce the format via a typed serializer (`to_utc_iso8601(dt)`) and a regression test verifying UTC ISO-8601 output.
- Document the webhook contract in `/docs/billing-webhooks.md` if external integration details are needed.

## Checklist Before Finishing

- Zero commented-out code blocks remain.
- Zero comments restate variable names, types, or control flow.
- Every removed "gotcha" comment has a corresponding rename, type constraint, assertion, test, or `/docs` entry.
