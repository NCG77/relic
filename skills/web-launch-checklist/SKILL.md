---
name: web-launch-checklist
description: Standard production checklist for public websites (Open Graph & X/Twitter social preview cards, favicons, webmanifest, SEO/sitemap/robots, JSON-LD, and hosting security headers) paired with GitHub open-source repository readiness. Use whenever building, reviewing, or deploying a website to Vercel or publishing a project repo on GitHub.
profiles:
  - ui
  - docs
  - git
  - core
---

# Web Launch & GitHub Readiness Checklist

Whenever you build, update, or deploy a public website (e.g., on Vercel, Netlify, or Cloudflare Pages) or share a project link publicly, verify every item below before considering the launch complete.

## 1. Social Link Previews (Open Graph & X / Twitter)

Social crawlers (X, Discord, Slack, LinkedIn, iMessage) do **not** run JavaScript and require static, absolute URLs in `index.html`.

- **`og-image.png` (`1200×630` px)** placed in `public/` (PNG/JPG, crisp typography, safe margins, visually verified so text never overlaps artwork).
- **Absolute HTTPS URLs** for `og:url`, `og:image`, `og:image:secure_url`, `twitter:url`, and `twitter:image` (e.g. `https://<domain>/og-image.png`). Never use relative paths like `/og-image.png` for social tags.
- Complete **Open Graph** tags: `og:site_name`, `og:type`, `og:url`, `og:title`, `og:description`, `og:image`, `og:image:type`, `og:image:width` (`1200`), `og:image:height` (`630`), `og:image:alt`.
- Complete **X / Twitter Card** tags: `twitter:card` (`summary_large_image`), `twitter:url`, `twitter:title`, `twitter:description`, `twitter:image`, `twitter:image:alt`.
- Never leave placeholder domains or unverified URLs; confirm the actual deployed domain.

## 2. Tab Title, Icons & Web Manifest

- Unique, concise `<title>` and `<meta name="description">`.
- `public/favicon.svg` linked via `<link rel="icon" type="image/svg+xml" href="/favicon.svg" />`.
- `public/apple-touch-icon.png` (`180×180` px) linked via `<link rel="apple-touch-icon" sizes="180x180" href="/apple-touch-icon.png" />`.
- `public/icon-512.png` (`512×512` px) referenced in `public/site.webmanifest` alongside `name`, `short_name`, `start_url`, `display`, `background_color`, and `theme_color`.
- Matching `<meta name="theme-color" content="..." />`.

## 3. SEO & Structured Data

- `<link rel="canonical" href="https://<domain>/" />` and `<meta name="robots" content="index, follow" />`.
- `public/robots.txt` allowing indexing and pointing to `Sitemap: https://<domain>/sitemap.xml`.
- `public/sitemap.xml` listing the canonical site URL(s).
- Inline `<script type="application/ld+json">` structured data (`SoftwareApplication` or `WebSite`) with valid JSON syntax.

## 4. Hosting & Security Headers (Vercel / Static Host)

Add response headers in `vercel.json` (or host equivalent):
- `X-Content-Type-Options: nosniff`
- `X-Frame-Options: DENY`
- `Referrer-Policy: strict-origin-when-cross-origin`
- `Permissions-Policy: camera=(), microphone=(), geolocation=()`
- Immutable long-term `Cache-Control: public, max-age=31536000, immutable` for static versioned/hashed art assets when safe.
- Always validate JSON syntax (`vercel.json`, `site.webmanifest`) and confirm all referenced files are actually copied into `dist/` after the production build.

## 5. GitHub Repository Hygiene (Cross-Check Before Sharing)

Before posting a repo or its hosted site publicly, run the `oss-community-health` checklist and confirm:
- Clean GitHub **About** description and homepage URL pointing to the deployed site.
- Accurate `README.md`, `LICENSE`, `CODE_OF_CONDUCT.md`, `CONTRIBUTING.md`, `SECURITY.md`, `.github/ISSUE_TEMPLATE/`, and `.github/pull_request_template.md`.
- `.gitignore` excludes `node_modules/`, `dist/`, `*.tsbuildinfo`, `.env*`, and build artifacts; zero secrets committed.
- **CI & security scanning (e.g. CodeQL / `govulncheck`) green** on the default branch, with zero stray/stale PRs or unreviewed bot commits polluting history.
- Keep `main` and `personal` (or separate site/code repos) strictly isolated.

## Verification Before Finishing

- Visually inspect the generated `og-image.png` and icons for clipping/overlap.
- Run the project's typecheck + production build and verify every referenced asset exists in `dist/`.
- After deployment, verify `https://<domain>/og-image.png`, `/favicon.svg`, `/robots.txt`, and `/sitemap.xml` all return HTTP `200`, and inspect the rendered meta tags via curl or a social card validator.
