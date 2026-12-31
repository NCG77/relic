# Contributing to Relic

Thanks for your interest in contributing to Relic! Bug reports, security fixes, documentation improvements, and focused pull requests are welcome.

## Prerequisites

- **Go 1.25+**
- **Git**

## Local Setup

```bash
git clone https://github.com/NCG77/relic.git
cd relic/engine
go build -o relic ./cmd/relic
```

## Making Changes

1. Create a branch from `main`:
   ```bash
   git checkout -b fix/short-description
   ```
2. Keep changes focused and small. Match existing Go conventions, validate inputs at boundaries, and avoid introducing unrelated churn.
3. Add or update unit/regression tests (`*_test.go`) for any behavior change or bug fix.
4. Keep `starter-brain/` and `engine/internal/starter/brain/` in sync if you modify the starter blueprint (`TestEmbeddedMatchesRootStarterBrain` enforces parity).
5. Update relevant Markdown docs (`README.md`, `docs/`) when CLI flags, defaults, or workflows change.

## Verification

Run these from `engine/` before opening a pull request:

```bash
go vet ./...
go test -v -count=1 ./...
go run ./cmd/relic validate ../starter-brain
```

On Linux, macOS, and Windows (with MinGW GCC on `PATH` and `CGO_ENABLED=1`), also run with the race detector and check that statement coverage meets the CI floor (65.0%):

```bash
go test -race -covermode=atomic -coverprofile=coverage.out -count=1 ./...
go tool cover -func=coverage.out
```

## Commit Style

Use [Conventional Commits](https://www.conventionalcommits.org/):

- `feat(scope): ...` — new functionality
- `fix(scope): ...` — bug fixes
- `refactor(scope): ...` — internal cleanup without behavior change
- `test: ...` — test additions or fixes
- `docs: ...` — documentation updates
- `ci: ...` — GitHub Actions or Dependabot changes
- `chore: ...` — maintenance

## Opening a Pull Request

- Fill out the PR template clearly (summary, changes, risk/edge cases, exact verification output).
- Wait for all CI checks (Linux, macOS, Windows, `govulncheck`, and CodeQL) to pass.

## Code of Conduct

Please follow the [Code of Conduct](./CODE_OF_CONDUCT.md) in all interactions.

## Security Issues

Do **not** open public issues for security vulnerabilities. See [SECURITY.md](./SECURITY.md) for private reporting steps.
