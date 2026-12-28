---
name: systematic-debugging
description: Diagnose bugs methodically from reproduction and evidence before editing code. Use when investigating failing tests, crashes, regressions, or unexpected runtime behavior.
profiles:
  - core
  - coding
  - debug
---

# Systematic Debugging

Never guess at fixes. Isolate the root cause before changing application code.

## Workflow

1. **Reproduce Reliably**: Run the exact failing command, test, or request and capture the full error/stack trace.
2. **Locate the Boundary**: Narrow down the first place actual state diverges from expected state (logs, minimal test case, git diff/bisect).
3. **Form One Hypothesis**: State clearly why the bug happens based on observed evidence.
4. **Verify With a Minimal Change**: Write a focused regression test (when feasible), apply the smallest root-cause fix, and re-run the failing case plus related tests.
5. **Avoid Patching Symptoms**: Do not silence errors, add speculative retries, or mask bad state with fallback values.

## Escalation Rule

If two consecutive fix attempts fail, stop patching and re-check your assumptions against fresh runtime evidence.
