# Personal Coding Style

Personal taste, visual preferences, and engineering defaults read alongside `AGENTS.md`.
Update anytime with `relic learn`, `relic replace`, or `relic forget`.

## UI & Visual Design

- Build clean, minimal, dark-mode-first interfaces with crisp typography and generous whitespace.
- Prefer neutral dark surfaces (slate/zinc/charcoal), subtle 1px borders, and restrained accent colors (emerald/cyan) with zero visual clutter.
- Favor Tailwind CSS and modern component conventions already present in the project.
- Keep interactive states obvious (hover, focus-visible, disabled, loading, empty, and error states).

## General

- Favor small, single-purpose functions with early returns and shallow nesting.
- Prefer straightforward, readable code over clever abstractions or premature generalization.
- Give plain-English explanations centered on what matters and what comes next.

## Naming & Structure

- Use explicit, descriptive names over cryptic abbreviations.
- Keep cohesive logic together and reuse shared helpers instead of duplicating blocks.

## Error Handling & Security

- Validate all external inputs, URLs, file paths, and API payloads explicitly at boundaries.
- Return clear, actionable errors with context; never swallow failures silently.
- Avoid `TODO` stubs, skipped tests, and hardcoded mock data in production code.

## Testing & Git

- Test real behavior and edge cases rather than mocking away core logic.
- Group related changes into atomic Conventional Commits (`feat:`, `fix:`, `docs:`, `chore:`).
