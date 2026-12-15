BINARY       := procare-cli
PKG          := ./...
MAIN         := ./cmd/procare-cli
LOCAL_PREFIX := github.com/stozo04/procare-cli
CLAWHUB_VERSION := 0.26.0

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

.PHONY: build
build: ## Build binary into ./bin
	go build -o bin/$(BINARY) $(MAIN)

.PHONY: install
install: ## Install binary into GOBIN
	go install $(MAIN)

.PHONY: test
test: ## Run tests
	go test $(PKG)

.PHONY: test-race
test-race: ## Run tests with race detector
	go test -race $(PKG)

.PHONY: vet
vet: ## Run go vet
	go vet $(PKG)

.PHONY: lint
lint: ## Run golangci-lint
	golangci-lint run $(PKG)

.PHONY: tidy
tidy: ## Tidy go.mod/go.sum
	go mod tidy

.PHONY: snapshot
snapshot: ## Local GoReleaser cross-compile snapshot
	goreleaser build --snapshot --clean

.PHONY: check-agents
check-agents: ## Verify Claude/Cursor/Codex skill mirrors and PR template validator
	python3 scripts/sync-harness-skills.py --check
	python3 scripts/test-check-pr-template.py

.PHONY: check-clawhub
check-clawhub: ## Fail if clawhub skill publish would ship anything outside allowlist
	@tmp=$$(mktemp -d) && \
	( cd $$tmp && npm pack clawhub@$(CLAWHUB_VERSION) --silent >/dev/null && tar xzf clawhub-$(CLAWHUB_VERSION).tgz && \
	  cd package && npm install --no-save --ignore-scripts --silent ignore@$$(node -p "require('./package.json').dependencies.ignore") ) && \
	node scripts/check-clawhub-package.mjs $$tmp/package .

.PHONY: check
check: check-agents vet test-race ## Run local pre-commit checks

.PHONY: clean
clean: ## Remove build artifacts
	rm -rf bin dist coverage.out $(BINARY) $(BINARY).exe
