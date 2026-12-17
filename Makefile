# Makefile for the meme (energymodel) service — build & run only.
#
# Testing lives in test/Makefile, the container environment in
# environment/Makefile; the test aliases at the bottom keep the familiar
# `make test`, `make e2e` working from the root. The container environment
# is driven directly: `make -C environment <build|test|run|shell> ENV=dev`.
#
#   make            # build the server binary
#   make run        # build and run the API (dry-run mode)
#   make docs       # build the documentation site (strict)
#   make help       # list all targets (including the delegated ones)

# --- Config -----------------------------------------------------------------
BINARY      := meme
CMD_PKG     := ./cmd/meme
BIN_DIR     := bin
BIN         := $(BIN_DIR)/$(BINARY)

# ADDR, WORK, EXEC use ?= so the container (or your shell) can override them via
# the environment — that's how the compose env files feed ports/paths in.
ADDR        ?= :8080
WORK        ?= .work
EXEC        ?=
# Translate a truthy EXEC into the -exec flag for the `run` target.
EXEC_FLAG   := $(if $(filter 1 true yes on,$(EXEC)),-exec,)
# API_KEY / CORS_ORIGINS / SOLVER_TIMEOUT thread through the same way: when
# set (shell or compose) they are forwarded as flags, which override the
# binary's own .env; when unset no flag is passed, so the .env applies or the
# built-in default does (auth/CORS off, 10m solver budget).
API_KEY        ?=
CORS_ORIGINS   ?=
SOLVER_TIMEOUT ?=
CALLBACK_SECRET ?=
API_FLAG     := $(if $(API_KEY),-api-key '$(API_KEY)',)
CORS_FLAG    := $(if $(CORS_ORIGINS),-cors-origins '$(CORS_ORIGINS)',)
TIMEOUT_FLAG := $(if $(SOLVER_TIMEOUT),-solver-timeout '$(SOLVER_TIMEOUT)',)
CALLBACK_FLAG := $(if $(CALLBACK_SECRET),-callback-secret '$(CALLBACK_SECRET)',)

GO          := go
GOFLAGS     :=
# VERSION is stamped into the binary (`meme -version`, the version field of
# GET /healthz). It defaults to the nearest tag, with the distance, commit and
# a -dirty marker once the tree has moved on (0.1.0-alpha,
# 0.1.0-alpha-3-g1a2b3c4-dirty); the tag's "v" prefix is dropped so the value
# reads like the changelog. A checkout without tags yields the commit, a tree
# without git "dev". Override it for a reproducible build: make VERSION=0.1.0-alpha
GIT_VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
VERSION     ?= $(patsubst v%,%,$(GIT_VERSION))
LDFLAGS     := -s -w -X main.version=$(VERSION)

# --- Meta -------------------------------------------------------------------
.DEFAULT_GOAL := build
.PHONY: build run run-exec fmt vet tidy clean help

# --- Build ------------------------------------------------------------------
build: ## Compile the server binary into bin/
	@mkdir -p $(BIN_DIR)
	$(GO) build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(BIN) $(CMD_PKG)
	@echo "built $(BIN)"

# --- Run --------------------------------------------------------------------
run: build ## Build and run the API (EXEC=1 enables real solvers; default dry-run)
	$(BIN) -addr $(ADDR) -work $(WORK) $(EXEC_FLAG) $(API_FLAG) $(CORS_FLAG) $(TIMEOUT_FLAG) $(CALLBACK_FLAG)

run-exec: build ## Build and run the API with real solver execution
	$(BIN) -addr $(ADDR) -work $(WORK) -exec $(API_FLAG) $(CORS_FLAG) $(TIMEOUT_FLAG) $(CALLBACK_FLAG)

# --- Source hygiene ----------------------------------------------------------
fmt: ## Format all Go sources
	$(GO) fmt ./...

vet: ## Run go vet
	$(GO) vet ./...

tidy: ## Tidy go.mod / go.sum
	$(GO) mod tidy

# --- Delegated: testing (test/Makefile) --------------------------------------
TEST_TARGETS := test test-race golden-update schema-check e2e-smoke e2e
.PHONY: $(TEST_TARGETS)
$(TEST_TARGETS): ## Test targets — defined in test/Makefile
	$(MAKE) -C test $@

# --- Delegated: documentation (docs/Makefile) --------------------------------
.PHONY: docs docs-serve
docs: ## Build the documentation site strictly (docs/Makefile)
	$(MAKE) -C docs build

docs-serve: ## Serve the documentation site locally (docs/Makefile)
	$(MAKE) -C docs serve

# --- Housekeeping -----------------------------------------------------------
clean: ## Remove build artifacts and emitted work files
	$(GO) clean
	rm -rf $(BIN_DIR) $(WORK)

help: ## Show this help (root + delegated targets)
	@grep -hE '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) \
		| awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'
	@echo "  --- testing (make -C test help) ---"
	@$(MAKE) --no-print-directory -C test help
	@echo "  --- environment (make -C environment help) ---"
	@$(MAKE) --no-print-directory -C environment help
