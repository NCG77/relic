ENGINE_DIR := engine

.PHONY: fmt fmt-check vet test test-race validate check install-hooks

fmt:
	cd $(ENGINE_DIR) && gofmt -w .

fmt-check:
	@cd $(ENGINE_DIR) && unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "Unformatted Go files:"; \
		echo "$$unformatted"; \
		echo "Run 'make fmt' (or 'cd engine && gofmt -w .') to fix."; \
		exit 1; \
	fi

vet:
	cd $(ENGINE_DIR) && go vet ./...

test:
	cd $(ENGINE_DIR) && go test -v -count=1 ./...

test-race:
	cd $(ENGINE_DIR) && go test -v -race -count=1 ./...

validate:
	cd $(ENGINE_DIR) && go run ./cmd/relic validate ../starter-brain

check: fmt-check vet test validate

install-hooks:
	git config core.hooksPath .githooks
	@echo "Git hooks installed (core.hooksPath=.githooks)."
