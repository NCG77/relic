---
name: oss-community-health
description: Ensure open-source repositories include complete GitHub community health files (description, README, LICENSE, Code of Conduct, Contributing guide, Security policy, issue templates, and PR template). Use when creating, bootstrapping, auditing, or preparing an open-source repo for public release.
profiles:
  - docs
  - git
  - core
---

# Open-Source Community Health

Before publishing or reviewing an open-source repository, make sure every item in GitHub's Community Profile checklist exists, is accurate for the repo, and contains no placeholder text.

## Required Checklist

1. **Repository Description**
   - Concise one-line GitHub "About" description stating what the project does and who it is for.
   - Set it via GitHub UI or `gh repo edit <owner>/<repo> --description "..."` (with user confirmation if modifying remote settings).

2. **`README.md`**
   - Clear purpose, quickstart/installation, usage examples, and links to key docs and community health files.

3. **`LICENSE`**
   - Match the project's chosen license (e.g. MIT) with the correct copyright year and holder.

4. **`CODE_OF_CONDUCT.md`**
   - Use Contributor Covenant v2.1 (or the repo's adopted standard).
   - Provide a real enforcement contact (email or maintainer profile/link) — never leave `[INSERT CONTACT METHOD]`.

5. **`CONTRIBUTING.md`**
   - Prerequisites, local setup, test/lint/build commands that actually exist in the repo, branch/PR workflow, commit conventions, and links to `CODE_OF_CONDUCT.md` and `SECURITY.md`.

6. **`SECURITY.md`**
   - Supported versions/branches.
   - Private vulnerability reporting path (prefer GitHub Private Vulnerability Reporting: `https://github.com/<owner>/<repo>/security/advisories/new`). Never ask reporters to post exploits in public issues.
   - Response time expectations and brief security scope notes.

7. **Issue Templates (`.github/ISSUE_TEMPLATE/`)**
   - `config.yml` with `blank_issues_enabled: false` and a contact link pointing to private security advisories.
   - `bug_report.yml` (YAML issue form): summary, steps to reproduce, expected vs. actual behavior, version/environment, logs/output.
   - `feature_request.yml` (YAML issue form): problem statement, proposed solution, alternatives considered.

8. **Pull Request Template (`.github/pull_request_template.md`)**
   - Summary, key changes, risk & edge cases, and verification checklist matching the repo's real checks.

## Rules

- Reuse existing files and conventions instead of overwriting customized policies without asking.
- Tailor every command, path, URL, and owner/repo slug to the actual repository; validate YAML syntax for `.github/ISSUE_TEMPLATE/*.yml`.
- Verify all relative Markdown links resolve to existing files in the repository.
- Never claim checks passed or remote settings were updated unless you actually ran them.
