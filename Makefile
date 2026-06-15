BUILD_DIR := build
BINARY    := $(BUILD_DIR)/amber
GOFLAGS   := -trimpath

.DEFAULT_GOAL := help

.PHONY: help build build-tools test test-v lint fmt vet tidy clean run zexall validate validate-update

help: ## Show this help
	@awk 'BEGIN {FS = ":.*##"; printf "Usage: make \033[36m<target>\033[0m\n\nTargets:\n"} \
	  /^[a-zA-Z_-]+:.*##/ { printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

build: build-amber build-tools ## Build the emulator and all tools

build-amber: ## Build the main emulator binary
	go build $(GOFLAGS) -o $(BINARY) .

build-tools: build-amber-config ## Build all tools in the cmd directory
	@for tool in diskinfo extract mkscratch runtrace validate; do \
		echo "Building $$tool..."; \
		go build $(GOFLAGS) -o $(BUILD_DIR)/$$tool ./cmd/$$tool; \
	done

build-amber-config: ## Build the amber-config TUI tool
	@echo "Building amber-config..."
	@cd cmd/amber-config && go build $(GOFLAGS) -o ../../$(BUILD_DIR)/amber-config .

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
	rm -f $(BUILD_DIR)/*
	@touch $(BUILD_DIR)/.gitkeep

run: build-amber ## Build and run with default config
	./$(BINARY)

zexall: build-amber ## Run Zexall Z80 validation suite (~10 min)
	./$(BINARY) -run testdata/zexall.com

validate: build-amber ## Run period-software validation matrix (cmd/validate)
	go run ./cmd/validate -binary $(BINARY)

validate-update: build-amber ## Rewrite golden snapshots from current output
	go run ./cmd/validate -binary $(BINARY) -update
