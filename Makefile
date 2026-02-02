# MESHX Build System
# Builds all binaries for all platforms with cross-compilation support

# Version info from git
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
BUILD_TIME := $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

# Go build settings
GO := go
CGO_ENABLED := 0
GOFLAGS := -trimpath
LDFLAGS := -s -w \
	-X main.Version=$(VERSION) \
	-X main.Commit=$(COMMIT) \
	-X main.BuildTime=$(BUILD_TIME)

# Output directory
DIST_DIR := dist

# Binaries to build
BINARIES := meshx-exit meshx-relay meshx-client

# Source directories
SRC_EXIT := ./cmd/meshx-exit
SRC_RELAY := ./cmd/meshx-relay
SRC_CLIENT := ./cmd/meshx-cli-client

# Platforms for cross-compilation
PLATFORMS := \
	linux/amd64 \
	linux/arm64 \
	darwin/amd64 \
	darwin/arm64 \
	windows/amd64

# Colors for output
GREEN := \033[0;32m
YELLOW := \033[0;33m
BLUE := \033[0;34m
NC := \033[0m # No Color

.PHONY: all build build-all build-exit build-relay build-client clean help manifest
.PHONY: upload-dev upload-release release test lint

# Default target
all: build

# Help
help:
	@echo "$(BLUE)MESHX Build System$(NC)"
	@echo ""
	@echo "$(GREEN)Build Targets:$(NC)"
	@echo "  make build          - Build all binaries for current platform"
	@echo "  make build-all      - Cross-compile for all platforms"
	@echo "  make build-exit     - Build only meshx-exit (all platforms)"
	@echo "  make build-relay    - Build only meshx-relay (all platforms)"
	@echo "  make build-client   - Build only meshx-client (all platforms)"
	@echo ""
	@echo "$(GREEN)Upload Targets:$(NC)"
	@echo "  make upload-dev     - Build all + upload to S3 dev/"
	@echo "  make upload-release - Build all + upload to S3 v{VERSION}/"
	@echo "  make release        - Full release workflow"
	@echo ""
	@echo "$(GREEN)Other Targets:$(NC)"
	@echo "  make clean          - Remove all build artifacts"
	@echo "  make manifest       - Generate manifest.json"
	@echo "  make test           - Run tests"
	@echo "  make lint           - Run linters"
	@echo ""
	@echo "$(YELLOW)Current Version: $(VERSION)$(NC)"
	@echo "$(YELLOW)Commit: $(COMMIT)$(NC)"

# Create dist directory
$(DIST_DIR):
	@mkdir -p $(DIST_DIR)

# Build all binaries for current platform only
build: $(DIST_DIR)
	@echo "$(BLUE)Building binaries for current platform...$(NC)"
	@echo "  Version: $(VERSION)"
	@echo "  Commit:  $(COMMIT)"
	@$(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/meshx-exit $(SRC_EXIT)
	@echo "$(GREEN)✓$(NC) meshx-exit"
	@$(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/meshx-relay $(SRC_RELAY)
	@echo "$(GREEN)✓$(NC) meshx-relay"
	@$(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(DIST_DIR)/meshx-client $(SRC_CLIENT)
	@echo "$(GREEN)✓$(NC) meshx-client"
	@echo "$(GREEN)Build complete!$(NC)"

# Cross-compile all binaries for all platforms
build-all: $(DIST_DIR)
	@echo "$(BLUE)Cross-compiling all binaries for all platforms...$(NC)"
	@echo "  Version: $(VERSION)"
	@echo "  Commit:  $(COMMIT)"
	@echo ""
	@$(MAKE) build-exit-all
	@$(MAKE) build-relay-all
	@$(MAKE) build-client-all
	@$(MAKE) manifest
	@echo ""
	@echo "$(GREEN)All builds complete! Artifacts in $(DIST_DIR)/$(NC)"
	@ls -la $(DIST_DIR)/

# Build meshx-exit for all platforms
build-exit: build-exit-all

build-exit-all: $(DIST_DIR)
	@echo "$(BLUE)Building meshx-exit for all platforms...$(NC)"
	@for platform in $(PLATFORMS); do \
		os=$$(echo $$platform | cut -d'/' -f1); \
		arch=$$(echo $$platform | cut -d'/' -f2); \
		ext=""; \
		if [ "$$os" = "windows" ]; then ext=".exe"; fi; \
		output="$(DIST_DIR)/meshx-exit-$$os-$$arch$$ext"; \
		echo "  Building $$output..."; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $$output $(SRC_EXIT) || exit 1; \
	done
	@echo "$(GREEN)✓ meshx-exit builds complete$(NC)"

# Build meshx-relay for all platforms
build-relay: build-relay-all

build-relay-all: $(DIST_DIR)
	@echo "$(BLUE)Building meshx-relay for all platforms...$(NC)"
	@for platform in $(PLATFORMS); do \
		os=$$(echo $$platform | cut -d'/' -f1); \
		arch=$$(echo $$platform | cut -d'/' -f2); \
		ext=""; \
		if [ "$$os" = "windows" ]; then ext=".exe"; fi; \
		output="$(DIST_DIR)/meshx-relay-$$os-$$arch$$ext"; \
		echo "  Building $$output..."; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $$output $(SRC_RELAY) || exit 1; \
	done
	@echo "$(GREEN)✓ meshx-relay builds complete$(NC)"

# Build meshx-client for all platforms
build-client: build-client-all

build-client-all: $(DIST_DIR)
	@echo "$(BLUE)Building meshx-client for all platforms...$(NC)"
	@for platform in $(PLATFORMS); do \
		os=$$(echo $$platform | cut -d'/' -f1); \
		arch=$$(echo $$platform | cut -d'/' -f2); \
		ext=""; \
		if [ "$$os" = "windows" ]; then ext=".exe"; fi; \
		output="$(DIST_DIR)/meshx-client-$$os-$$arch$$ext"; \
		echo "  Building $$output..."; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $$output $(SRC_CLIENT) || exit 1; \
	done
	@echo "$(GREEN)✓ meshx-client builds complete$(NC)"

# Generate manifest.json with checksums
manifest: $(DIST_DIR)
	@echo "$(BLUE)Generating manifest.json...$(NC)"
	@./scripts/generate-manifest.sh $(DIST_DIR) $(VERSION) $(COMMIT) "$(BUILD_TIME)"
	@echo "$(GREEN)✓ manifest.json generated$(NC)"

# Upload to S3 dev/
upload-dev: build-all
	@echo "$(BLUE)Uploading to S3 dev/...$(NC)"
	@./scripts/upload-s3.sh --target dev
	@echo "$(GREEN)✓ Upload to dev/ complete$(NC)"

# Upload to S3 v{VERSION}/
upload-release: build-all
	@echo "$(BLUE)Uploading to S3 $(VERSION)/...$(NC)"
	@./scripts/upload-s3.sh --target $(VERSION)
	@echo "$(GREEN)✓ Upload to $(VERSION)/ complete$(NC)"

# Full release workflow
release: test lint build-all
	@echo "$(BLUE)Running release workflow...$(NC)"
	@if [ "$(VERSION)" = "dev" ]; then \
		echo "$(YELLOW)Warning: No git tag found. Creating dev release.$(NC)"; \
		./scripts/upload-s3.sh --target dev; \
	else \
		./scripts/upload-s3.sh --target $(VERSION); \
		./scripts/upload-s3.sh --target latest; \
	fi
	@echo "$(GREEN)✓ Release complete!$(NC)"

# Run tests
test:
	@echo "$(BLUE)Running tests...$(NC)"
	@$(GO) test -race -cover ./...
	@echo "$(GREEN)✓ Tests passed$(NC)"

# Run linters
lint:
	@echo "$(BLUE)Running linters...$(NC)"
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run ./...; \
	else \
		echo "$(YELLOW)golangci-lint not installed, skipping...$(NC)"; \
	fi
	@$(GO) vet ./...
	@echo "$(GREEN)✓ Lint complete$(NC)"

# Clean build artifacts
clean:
	@echo "$(BLUE)Cleaning build artifacts...$(NC)"
	@rm -rf $(DIST_DIR)
	@echo "$(GREEN)✓ Clean complete$(NC)"

# Print version info
version:
	@echo "Version:    $(VERSION)"
	@echo "Commit:     $(COMMIT)"
	@echo "Build Time: $(BUILD_TIME)"
