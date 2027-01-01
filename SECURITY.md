# Security Policy

## Supported Versions

Relic is currently in early active development. Security fixes are released on the latest `main` commit and newest `v0.1.x` release tag.

| Version | Supported |
| :--- | :---: |
| Latest `v0.1.x` / `main` | Yes |
| Older tags | No |

## Reporting a Vulnerability

Please **do not** report security vulnerabilities through public GitHub issues or pull requests.

Instead, report privately via **GitHub Security Advisories**:
https://github.com/NCG77/relic/security/advisories/new

Include as much detail as possible:
- Description of the vulnerability and potential impact
- Exact steps, inputs, or proof-of-concept to reproduce
- Affected OS, Go version, and Relic version (`relic version`)

## What to Expect

- **Acknowledgement:** Within 72 hours (best effort for an independent open-source project).
- **Triage & Fix:** We will confirm impact, develop a fix + regression test privately, and publish a patched release with credit (if desired).

## Threat Model Highlights

Relic is designed to be safe by default when consuming external GitHub skill repositories:
- Remote sources allow only `https://github.com/...`, `git@github.com:...`, `owner/repo[@branch]` slugs, and local paths (`http://`, `ext::`, `fd::`, `git::`, and non-GitHub hosts are rejected).
- Git commands run through a single hardened command builder with `GIT_TERMINAL_PROMPT=0`, disabled hooks (`core.hooksPath=`), `core.fsmonitor=false`, disabled external diffs (`diff.external=` and `--no-ext-diff`), `core.askPass=`, `core.editor=`, `core.pager=cat`, disabled `ext`/`fd` protocols, `submodule.recurse=false`, and rejection of executable repo-local Git config entries (`core.sshCommand`, `core.gitproxy`, `credential.helper`, `gpg.program`, `gpg.ssh.defaultKeyCommand`, clean/smudge filters, etc.).
- `.git/info/exclude` reads and atomic writes reject symlinked `.git`, `info`, and `exclude` paths as well as unverified external `.git` worktree pointers.
- `relic init` confines destination writes with `os.Root` (`O_CREATE|O_WRONLY|O_EXCL`) and rejects symlinked parent/target components.
- `relic sync` refuses to overwrite existing skill folders lacking `.relic-managed` (unless `--force`), copies only allowlisted skill files (`.md`, `.txt`, `.json`, `.yaml`, `.yml`, `.toml`, `.csv`, `.png`, `.jpg`, `.jpeg`, `.gif`, `.webp`, `.svg`, and `LICENSE`) by default while skipping `scripts/`, executable-mode/executable-header files, and non-allowlisted files (unless `--allow-scripts`), stages copies atomically, and rejects symlinks.
- Remote brains stay pinned until you explicitly run `relic pull` (with `--dry-run` diff preview) or pass `--refresh`.
- `relic mcp` is read-only by default; write tools (`STYLE.md`, `.relic/memory.md`, and `projects/<project>/`) require `--allow-writes`.
