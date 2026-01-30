# MESHX Manager v2 Makefile
#
# Build targets:
#   make build        - Build binary with version injection
#   make dev          - Build and run in development mode
#   make test         - Run all tests
#   make test-cover   - Run tests with coverage
#   make lint         - Run linter
#   make clean        - Remove build artifacts
#   make release-patch - Bump patch version and build
#   make release-minor - Bump minor version and build
#   make release-major - Bump major version and build

.PHONY: all build dev test test-cover lint clean release-patch release-minor release-major

# Go parameters
GOCMD=go
GOBUILD=$(GOCMD) build
GOTEST=$(GOCMD) test
GOCLEAN=$(GOCMD) clean
GOVET=$(GOCMD) vet
GOFMT=$(GOCMD) fmt

# Project paths
# ROOT_DIR is the v2 directory
ROOT_DIR := $(shell dirname $(realpath $(lastword $(MAKEFILE_LIST))))
# CLIENT_DIR is the client directory (where go.mod is)
CLIENT_DIR := $(ROOT_DIR)/../..
CMD_DIR := $(ROOT_DIR)/cmd/meshx-manager
BIN_DIR := $(ROOT_DIR)/bin
BINARY := $(BIN_DIR)/meshx-manager

# Version info
VERSION := $(shell cat $(ROOT_DIR)/VERSION 2>/dev/null || echo "dev")
BUILD := $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
BUILD_TIME := $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

# Build flags
LDFLAGS := -ldflags "\
	-X 'github.com/iRavenIO/MESHX/client/manager/v2/internal/version.Version=$(VERSION)' \
	-X 'github.com/iRavenIO/MESHX/client/manager/v2/internal/version.Build=$(BUILD)' \
	-X 'github.com/iRavenIO/MESHX/client/manager/v2/internal/version.BuildTime=$(BUILD_TIME)'"

# Default target
all: build

# Create bin directory
$(BIN_DIR):
	mkdir -p $(BIN_DIR)

# Build binary
build: $(BIN_DIR)
	@echo "Building MESHX Manager v$(VERSION) ($(BUILD))..."
	cd $(CLIENT_DIR) && $(GOBUILD) $(LDFLAGS) -o $(BINARY) ./manager/v2/cmd/meshx-manager
	@echo "Binary: $(BINARY)"
	@echo "Done."

# Development build and run
dev: build
	@echo "Starting in development mode..."
	$(BINARY) --debug

# Run tests
test:
	@echo "Running tests..."
	cd $(CLIENT_DIR) && $(GOTEST) -v ./manager/v2/...

# Run tests with coverage
test-cover:
	@echo "Running tests with coverage..."
	cd $(CLIENT_DIR) && $(GOTEST) -v -race -coverprofile=coverage.out ./manager/v2/...
	cd $(CLIENT_DIR) && $(GOCMD) tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: $(CLIENT_DIR)/coverage.html"

# Lint
lint:
	@echo "Running linter..."
	cd $(CLIENT_DIR) && $(GOVET) ./manager/v2/...
	cd $(CLIENT_DIR) && $(GOFMT) ./manager/v2/...

# Clean build artifacts
clean:
	@echo "Cleaning..."
	rm -rf $(BIN_DIR)
	rm -f coverage.out coverage.html

# Release targets
release-patch:
	@echo "Bumping patch version..."
	$(ROOT_DIR)/scripts/bump-version.sh patch
	@$(MAKE) build

release-minor:
	@echo "Bumping minor version..."
	$(ROOT_DIR)/scripts/bump-version.sh minor
	@$(MAKE) build

release-major:
	@echo "Bumping major version..."
	$(ROOT_DIR)/scripts/bump-version.sh major
	@$(MAKE) build

# Show version
version:
	@echo "Version: $(VERSION)"
	@echo "Build: $(BUILD)"
	@echo "Build Time: $(BUILD_TIME)"
