# Relic Repository Agent & Contributor Guide

This root `AGENTS.md` provides instructions for contributors and coding agents working on the `NCG77/relic` repository itself.

> **Note:** Do not confuse this file with `starter-brain/AGENTS.md`, which is an end-user blueprint template embedded into the `relic` binary. Do not modify `starter-brain/AGENTS.md` unless you are intentionally updating the starter blueprint.

## Prerequisites

- **Go 1.25+** (`engine/go.mod` requires `go 1.25.0`, module `github.com/NCG77/relic/engine`)
- **Git**

No other runtime dependencies are required. GNU Make is optional (all `Makefile` targets have direct `go` equivalents).

## Repository Layout

- `engine/` — Go module (`github.com/NCG77/relic/engine`) containing the `relic` CLI and MCP server:
  - `engine/cmd/relic/` — CLI entrypoint
  - `engine/internal/` — Core packages (`compiler`, `config`, `gitops`, `memory`, `project`, `skill`, `starter`, `style`, `syncer`)
  - `engine/internal/starter/brain/` — Embedded copy of `starter-brain/` compiled into the `relic` binary
- `starter-brain/` — Reference brain blueprint (`AGENTS.md`, `STYLE.md`, `skills/*/SKILL.md`)
- `docs/` — User and architecture documentation (`usage.md`, `commands.md`, `architecture.md`)
- `.githooks/` — Tracked POSIX Git hooks (`pre-commit`)
- `.github/workflows/` — CI (`ci.yml`), CodeQL (`codeql.yml`), and release (`release.yml`) workflows
- `Makefile` — Root task runner for formatting, vetting, testing, validation, and hook installation

## Local Git Hooks

Enable the tracked pre-commit hook once per clone:

```bash
make install-hooks
```

Or without GNU Make (including Windows Git Bash):

```bash
git config core.hooksPath .githooks
```

The `.githooks/pre-commit` hook runs:
- `gofmt -l` on staged `.go` files under `engine/`
- `go vet ./...` from `engine/` when staged `.go` files change
- `go run ./cmd/relic validate ../starter-brain` when staged files touch `engine/` or `starter-brain/`

## Local Verification (CI Parity)

Before opening a pull request, run the full local check from the repository root:

```bash
make check
```

`make check` runs `fmt-check`, `vet`, `test`, and `validate`. On Linux/macOS, also run the race detector:

```bash
make test-race
```

These mirror the steps in `.github/workflows/ci.yml` and can also be run directly from `engine/`:

```bash
cd engine
gofmt -l .                                         # must produce no output (use 'gofmt -w .' to fix)
go vet ./...
go test -v -count=1 ./...
go test -v -race -count=1 ./...                    # Linux/macOS (CI Unix job)
go run golang.org/x/vuln/cmd/govulncheck@latest ./...  # CI Linux vulnerability check
go run ./cmd/relic validate ../starter-brain
```

## Starter-Brain Parity Rule

If you modify any file in `starter-brain/`, you **must** keep `engine/internal/starter/brain/` in sync. `TestEmbeddedMatchesRootStarterBrain` enforces exact parity between the two directories and will fail tests if they diverge.

## Conventions

- Keep changes focused and minimal; validate inputs at boundaries and avoid unrelated churn.
- Add or update unit/regression tests (`*_test.go`) for behavior changes and bug fixes.
- Update relevant Markdown docs (`README.md`, `docs/`) when CLI flags, defaults, or workflows change.
- Follow [Conventional Commits](https://www.conventionalcommits.org/) (e.g., `feat(scope): ...`, `fix(scope): ...`, `docs: ...`, `chore: ...`).
