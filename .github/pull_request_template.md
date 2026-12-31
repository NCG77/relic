## Summary

- Why is this change needed and what user/system behavior changed?

## Key Changes

- List the main files or packages touched and any non-obvious decisions.

## Risk & Edge Cases

- Security implications, breaking changes, or migration notes (or "None").

## Verification

- [ ] Installed local hooks (`make install-hooks` or `git config core.hooksPath .githooks`)
- [ ] `make check` (or manually from `engine/`: `gofmt -l .`, `go vet ./...`, `go test -v -count=1 ./...`, `go run ./cmd/relic validate ../starter-brain`)
- [ ] `make test-race` / `go test -v -race -count=1 ./...` (on Linux/macOS)
- [ ] Updated docs (`README.md`, `docs/`) if flags, defaults, or workflows changed
- [ ] Added/updated tests covering the changed behavior

Paste exact command outputs or notes below:
