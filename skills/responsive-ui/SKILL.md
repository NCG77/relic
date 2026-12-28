---
name: responsive-ui
description: Build clean, minimal, dark-mode-first responsive interfaces with crisp typography, generous spacing, and zero clutter using modern CSS/Tailwind conventions. Use when designing or implementing web UI components and pages.
profiles:
  - ui
  - frontend
  - coding
---

# Minimal Dark-Mode UI & Responsive Design

Craft calm, high-contrast, modern interfaces that look intentional on both desktop and mobile.

## Visual Preferences

- **Dark-Mode First**: Use layered neutral dark surfaces (slate/zinc/charcoal like `#0d1117`, `#161b22`, `#1c222b`) with subtle 1px hairline borders instead of heavy drop shadows.
- **Restrained Palette**: One primary accent (emerald `#10b981`) and one secondary accent (cyan `#06b6d4`) for active states, links, and status signals. Reserve red/amber strictly for destructive actions and warnings.
- **Crisp Typography**: Clear size/weight hierarchy, monospace for code/paths/commands/badges, comfortable line height, and tight visual alignment.
- **Zero Clutter**: Prefer whitespace, clean grouping, and concise copy over stacked borders, unnecessary cards, or decorative chrome.

## Responsive & State Checklist

- Test mobile (`375px`), tablet (`768px`), and desktop (`1280px+`) layouts with no horizontal overflow or clipped text.
- Handle every interactive state cleanly: default, hover, focus-visible, active, disabled, loading, empty, and error.
- Match the project's existing styling system (e.g. Tailwind utilities, CSS tokens) and avoid introducing competing UI libraries.
