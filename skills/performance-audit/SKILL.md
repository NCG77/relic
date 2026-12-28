---
name: performance-audit
description: Identify and fix frontend and runtime performance bottlenecks including slow loads, unnecessary re-renders, oversized bundles, N+1 queries, and layout shifts. Use when optimizing speed or auditing Core Web Vitals.
profiles:
  - ui
  - frontend
  - review
---

# Performance Audit

Measure first, optimize the real bottleneck, and verify the win.

## Focus Areas

- **Frontend / Web**: Check LCP (hero/content loading, image sizing, font loading), CLS (reserve dimensions for media/skeletons), INP (avoid blocking main thread), bundle weight, and unnecessary client-side JavaScript.
- **Rendering & State**: Avoid redundant re-renders, expensive work inside render paths, or shipping heavy libraries for trivial helpers.
- **Data & I/O**: Watch for N+1 queries, unbounded reads, missing pagination, missing caching/TTL, and sequential awaits that can safely run in parallel.
- **Verification**: Compare before/after measurements (build output, Lighthouse/DevTools trace, or benchmark timings) instead of assuming an optimization helped.
