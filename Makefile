.PHONY: check-leaks build test test-integration test-integration-tui test-integration-docker test-herdr test-release-tools test-all lint fmt clean install help test-fixture test-update-golden demo golden-diff golden-view tui-capture tui-capture-keys

# Variables
BINARY_NAME=grove
MAIN_PATH=./cmd/grove
BUILD_DIR=./bin
VERSION_PKG=github.com/lost-in-the/grove/internal/version
GIT_COMMIT=$(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
BUILD_DATE=$(shell date -u +%Y-%m-%dT%H:%M:%SZ)
GIT_VERSION=$(shell git describe --tags --always --dirty 2>/dev/null | sed 's/^v//')
LDFLAGS=-X $(VERSION_PKG).Commit=$(GIT_COMMIT) -X $(VERSION_PKG).BuildDate=$(BUILD_DATE) $(if $(GIT_VERSION),-X $(VERSION_PKG).Version=$(GIT_VERSION))

# Default target
.DEFAULT_GOAL := help

help: ## Show this help message
	@echo 'Usage: make [target]'
	@echo ''
	@echo 'Available targets:'
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z_-]+:.*?## / {printf "  %-15s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Build the binary
	@echo "Building $(BINARY_NAME)..."
	@mkdir -p $(BUILD_DIR)
	@go build -ldflags "$(LDFLAGS)" -o $(BUILD_DIR)/$(BINARY_NAME) $(MAIN_PATH)
	@echo "Binary built at $(BUILD_DIR)/$(BINARY_NAME)"

test: ## Run all tests
	@echo "Running tests..."
	@go test -race -cover ./...

test-verbose: ## Run tests with verbose output
	@echo "Running tests (verbose)..."
	@go test -v -race -cover ./...

test-coverage: ## Generate coverage report
	@echo "Generating coverage report..."
	@go test -coverprofile=coverage.out ./...
	@go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report generated at coverage.html"

lint: ## Run linters
	@echo "Running linters..."
	@if command -v golangci-lint > /dev/null; then \
		golangci-lint run ./...; \
	else \
		echo "golangci-lint not installed, running go vet instead..."; \
		go vet ./...; \
	fi

check-leaks: ## Fail on personal paths and email addresses in tracked files
	@./scripts/check-leaks.sh

fmt: ## Format code
	@echo "Formatting code..."
	@go fmt ./...
	@echo "Code formatted"

clean: ## Clean build artifacts
	@echo "Cleaning..."
	@rm -rf $(BUILD_DIR)
	@rm -f coverage.out coverage.html
	@echo "Clean complete"

install: build ## Install the binary to $GOPATH/bin
	@echo "Installing $(BINARY_NAME) to $$(go env GOPATH)/bin..."
	@mkdir -p "$$(go env GOPATH)/bin"
	@cp $(BUILD_DIR)/$(BINARY_NAME) "$$(go env GOPATH)/bin/$(BINARY_NAME)"
	@codesign -s - "$$(go env GOPATH)/bin/$(BINARY_NAME)" 2>/dev/null || true
	@echo "$(BINARY_NAME) installed to $$(go env GOPATH)/bin/$(BINARY_NAME)"

test-integration: test-integration-tui test-integration-docker ## Run all integration tests (tui + docker)

test-integration-tui: ## Run TUI integration tests (requires git, slower)
	@echo "Running TUI integration tests..."
	@go test -v -race -tags=integration -timeout 180s ./internal/tui/

test-integration-docker: ## Run Docker-aware integration tests (requires git; Docker optional)
	@echo "Running Docker integration tests..."
	@go test -v -race -tags=integration -timeout 300s ./tests/integration/

test-herdr: ## Validate the herdr backend against a running herdr server (safe against a live one)
	@scripts/validate-herdr.sh

test-release-tools: ## Test the release job's Homebrew tap update against a fake GitHub API
	@scripts/test-update-homebrew-tap.sh

test-all: test test-integration-tui test-integration-docker ## Run unit + all integration tests

test-fixture: ## Create persistent test fixture for TUI testing
	@./scripts/create-fixture.sh

tidy: ## Tidy go.mod
	@echo "Tidying go.mod..."
	@go mod tidy
	@echo "go.mod tidied"

test-update-golden: ## Update golden test files after intentional visual changes
	@echo "Updating golden files..."
	@go test ./internal/tui/ -run TestGolden -update
	@echo "Golden files updated. Review with: git diff internal/tui/testdata/"

demo: build ## Record VHS demo GIFs (requires vhs: brew install vhs)
	@command -v vhs > /dev/null || (echo "Install vhs: brew install vhs" && exit 1)
	@./scripts/create-demo.sh
	@for tape in tapes/*.tape; do echo "Recording $$tape..."; vhs $$tape; done

golden-diff: ## Update golden files and show what changed
	@echo "Updating golden files..."
	@go test ./internal/tui/ -run TestGolden -update
	@echo ""
	@git diff internal/tui/testdata/

golden-view: ## Run one golden test and print output (TEST=TestGolden_Dashboard)
	@if [ -z "$(TEST)" ]; then echo "Usage: make golden-view TEST=TestGolden_Dashboard"; exit 1; fi
	@go test ./internal/tui/ -run $(TEST) -update -v 2>&1 | tail -1
	@echo ""
	@for f in internal/tui/testdata/$(TEST)*.golden; do \
		if [ -f "$$f" ]; then \
			echo "=== $$(basename $$f) ==="; \
			cat "$$f"; \
			echo ""; \
		fi; \
	done

tui-capture: build ## Capture default TUI state via tmux (requires test fixture)
	@mkdir -p tmp
	@./scripts/tui-capture.sh -o tmp/tui-capture.txt
	@cat tmp/tui-capture.txt

tui-capture-keys: build ## Capture TUI after key sequence (KEYS="j j Enter")
	@if [ -z "$(KEYS)" ]; then echo "Usage: make tui-capture-keys KEYS=\"j j Enter\""; exit 1; fi
	@mkdir -p tmp
	@./scripts/tui-capture.sh -k "$(KEYS)" -o tmp/tui-capture.txt
	@cat tmp/tui-capture.txt
