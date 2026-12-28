---
name: api-design
description: Design clean, predictable HTTP, RPC, CLI, and MCP contracts with strict validation, consistent error shapes, and backward compatibility. Use when creating or updating API endpoints, schemas, or tool interfaces.
profiles:
  - backend
  - coding
---

# API & Contract Design

Optimize interfaces for callers: minimal surprise, strict boundaries, and explicit errors.

## Design Rules

- **Validate at the Boundary**: Enforce explicit schemas on request bodies, query params, headers, and tool arguments before running business logic.
- **Consistent Errors & Status Codes**: Return machine-usable error codes and human-readable messages using appropriate HTTP status codes (`400`, `401`, `403`, `404`, `409`, `422`, `429`, `500`). Never leak stack traces or internal secrets.
- **Predictable Shapes**: Keep field naming, pagination, timestamps (ISO-8601 UTC), and nullability consistent across endpoints.
- **Safe Mutations**: Make retries safe where feasible (idempotency keys, upsert semantics, conflict detection).
- **Backward Compatibility**: Prefer additive changes; document breaking contract updates explicitly in `/docs`.
