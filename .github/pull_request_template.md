## Summary

- Why is this change needed and what user/system behavior changed?

## Key Changes

- List the main files or packages touched and any non-obvious decisions.

## Risk & Edge Cases

- Security implications, breaking changes, or migration notes (or "None").

## Verification

- [ ] `go vet ./...`
- [ ] `go test -v -count=1 ./...` (and `-race` on Linux/macOS)
- [ ] `go run ./cmd/relic validate ../starter-brain`
- [ ] Updated docs (`README.md`, `docs/`) if flags, defaults, or workflows changed
- [ ] Added/updated tests covering the changed behavior

Paste exact command outputs or notes below:
