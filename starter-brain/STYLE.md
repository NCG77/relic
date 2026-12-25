# Personal Coding Style

Customize this file with your own coding preferences, conventions, and anti-patterns.
Agents synced with Relic read this alongside `AGENTS.md` and can append new rules via `relic learn` or the `save_style_rule` MCP tool.

## General

- Favor small, single-purpose functions with early returns and shallow nesting.
- Keep existing project conventions, package managers, and formatting intact.

## Naming & Structure

- Use explicit, descriptive names over abbreviations.
- Group cohesive logic together rather than scattering one-off helpers.

## Error Handling

- Handle errors explicitly at the boundary and return actionable context.
- Never swallow errors silently or mask failures with fallback mock values.

## Testing & Tooling

- Verify behavior with real tests rather than mocking core logic away.
- Run the project's linter, type-checker, and test suite before considering work done.

## Avoid

- Avoid speculative abstractions, unused parameters, and dead code.
