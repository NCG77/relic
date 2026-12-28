---
name: security-audit
description: Audit code, APIs, CLI commands, and configs for injection, path traversal, auth flaws, secret leaks, unsafe deserialization, and dependency risks. Use when reviewing security-sensitive changes or hardening an app.
profiles:
  - security
  - review
---

# Security Audit

Treat all external input, URLs, filenames, headers, environment values, and remote repos as untrusted.

## High-Priority Checks

- **Injection**: SQL parameterization, shell/command argument separation (`--` terminators, no string-interpolated shell commands), HTML/XSS escaping, header/newline injection.
- **Filesystem & Paths**: Reject `..` traversal, absolute overrides, null bytes, and symlinks escaping allowed directories. Enforce file-size caps on untrusted reads.
- **Transport & URLs**: Require explicit allowlisted schemes/hosts (`https://`), block `http://`, `ext::`, `fd::`, or SSRF targets to internal/metadata networks.
- **Auth & Permissions**: Enforce authorization server-side on every mutation, default to least privilege, avoid hardcoded credentials or tokens in logs.
- **Secrets & State**: Write sensitive local files atomically with restrictive permissions (`0600`/`0700`). Never commit `.env` or secret material.

## Reporting

List each finding with **Severity**, **Location**, **Exploit Scenario**, and **Exact Remediation**. Do not claim code is "secure" without stating what was actually checked.
