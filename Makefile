BINARY  := amber
GOFLAGS := -trimpath

.DEFAULT_GOAL := help

.PHONY: help build test lint fmt vet tidy clean run zexall

help: ## Show this help
	@awk 'BEGIN {FS = ":.*##"; printf "Usage: make \033[36m<target>\033[0m\n\nTargets:\n"} \
	  /^[a-zA-Z_-]+:.*##/ { printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

build: ## Build the emulator binary
	go build $(GOFLAGS) -o $(BINARY) .

test: ## Run all unit tests
	go test ./...

test-v: ## Run all unit tests with verbose output
	go test -v ./...

vet: ## Run go vet
	go vet ./...

fmt: ## Format all Go source files
	gofmt -l -w .

lint: vet ## Run vet + staticcheck (install: go install honnef.co/go/tools/cmd/staticcheck@latest)
	staticcheck ./...

tidy: ## Tidy go.mod and go.sum
	go mod tidy

clean: ## Remove build artifacts
	rm -f $(BINARY)

run: build ## Build and run with default config
	./$(BINARY)

zexall: build ## Run Zexall Z80 validation suite (requires zexall.com in ./testdata/)
	./$(BINARY) -config testdata/zexall.toml
