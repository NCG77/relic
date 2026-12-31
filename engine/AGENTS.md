# Relic Engine — Agent & Contributor Instructions

> Note: This file lives in `engine/AGENTS.md` (rather than the repository root) intentionally so `relic use https://github.com/NCG77/relic` continues to auto-detect `starter-brain/` instead of treating the repository root as a brain.

## Local Verification (CI Parity)

Run all commands below from `engine/`:

```bash
# 1. Formatting (must output nothing; run `gofmt -w .` to fix)
gofmt -l .

# 2. Static analysis & linting
go vet ./...
golangci-lint run ./...

# 3. Tests (use -race on Linux/macOS; omit -race on Windows)
go test -v -race -count=1 ./...

# 4. Vulnerability check
go run golang.org/x/vuln/cmd/govulncheck@latest ./...

# 5. Build & validate starter-brain
go build -o relic ./cmd/relic
./relic validate ../starter-brain
```

## Key Conventions

- Keep `starter-brain/` and `engine/internal/starter/brain/` in sync (`TestEmbeddedMatchesRootStarterBrain` enforces parity).
- Linter configuration is in `engine/.golangci.yml` (golangci-lint v2, targeting Go `1.25.0` from `engine/go.mod`).
- Use [Conventional Commits](https://www.conventionalcommits.org/) for commit messages.
