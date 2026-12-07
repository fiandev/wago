BINARY    := waxum
BIN_DIR   := bin
PKG       := ./cmd/waxum
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS   := -s -w -X main.version=$(VERSION)

.DEFAULT_GOAL := help

.PHONY: help build run test test-race cover vet fmt fmt-check lint tidy clean

help: ## Show available targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

build: ## Build the binary into bin/
	@mkdir -p $(BIN_DIR)
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(BINARY) $(PKG)

run: ## Run the server
	go run -ldflags "$(LDFLAGS)" $(PKG)

test: ## Run unit and integration tests
	go test ./...

test-race: ## Run tests with the race detector (required before merge)
	go test -race ./...

cover: ## Run tests and report coverage
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -n 1

vet: ## Run go vet
	go vet ./...

fmt: ## Format the code
	gofmt -w .

fmt-check: ## Fail if any file is not gofmt'd
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "not gofmt'd:"; echo "$$out"; exit 1; fi

lint: vet ## Run vet and golangci-lint when installed
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./...; \
	else \
		echo "golangci-lint not installed, skipping"; \
	fi

tidy: ## Tidy go.mod and go.sum
	go mod tidy

clean: ## Remove build and coverage artifacts
	rm -rf $(BIN_DIR) coverage.out
