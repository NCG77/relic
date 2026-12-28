---
name: accessibility-check
description: Audit and improve web UI for WCAG accessibility, keyboard navigation, semantic HTML, focus states, ARIA labels, and dark-mode color contrast. Use when building or reviewing frontend components.
profiles:
  - ui
  - frontend
  - review
---

# Accessibility Check

Accessible interfaces feel faster and cleaner for every user.

## Checklist

- **Semantic HTML**: Use `<button>`, `<a>`, `<nav>`, `<main>`, `<header>`, `<section>`, and proper heading hierarchy (`h1` -> `h2` -> `h3`) instead of clickable `<div>`s.
- **Keyboard Navigation**: Every interactive control must be reachable via `Tab`, operable with `Enter`/`Space`, and dismissible with `Escape` where appropriate (modals, palettes, menus).
- **Focus States**: Always provide a clearly visible `:focus-visible` ring — never suppress focus outlines without a replacement.
- **Dark-Mode Contrast**: Ensure readable contrast (`>= 4.5:1` for body text, `>= 3:1` for large text and UI borders/icons), especially muted grey labels on dark backgrounds.
- **Labels & Roles**: Label icon-only buttons with `aria-label`, associate form controls with `<label>`, and expose dynamic status updates via `role="status"` or `aria-live`.
