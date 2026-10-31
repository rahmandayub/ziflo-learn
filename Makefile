SHELL := /bin/bash
.DEFAULT_GOAL := help

# ── Tools & paths ──────────────────────────────────────────────
GO          ?= go
NPM         ?= npm
BACKEND_DIR := backend
BIN_DIR     := $(BACKEND_DIR)/bin
BIN         := $(BIN_DIR)/server

# ── Ports (override: `make dev PORT=8080 FRONTEND_PORT=3000`) ──
PORT          ?= 8080
FRONTEND_PORT ?= 3000
export PORT

# ───────────────────────────────────────────────────────────────
# Help (default)
# ───────────────────────────────────────────────────────────────
help: ## Show available commands
	@echo "Ziflo — available make commands:"
	@echo ""
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2}'
	@echo ""
	@echo "Example:"
	@echo "  make install          # install dependencies for the first time"
	@echo "  make dev              # run backend + frontend for development"
	@echo "  make build            # build backend + frontend for production"

# ───────────────────────────────────────────────────────────────
# Install
# ───────────────────────────────────────────────────────────────
install: ## Install frontend (npm) & backend (go) dependencies
	$(NPM) install
	cd $(BACKEND_DIR) && $(GO) mod download

# ───────────────────────────────────────────────────────────────
# Build (production)
# ───────────────────────────────────────────────────────────────
build: build-backend build-frontend ## Build backend (Go binary) + frontend (Nuxt)

build-backend: ## Build backend only -> backend/bin/server
	@mkdir -p $(BIN_DIR)
	cd $(BACKEND_DIR) && $(GO) build -o bin/server ./cmd/server
	@echo "OK: $(BIN)"

build-frontend: ## Build frontend only (nuxt build)
	$(NPM) run build

# ───────────────────────────────────────────────────────────────
# Dev (development server)
# ───────────────────────────────────────────────────────────────
dev: ## Run backend + frontend together (Ctrl+C to stop)
	@$(MAKE) -j2 dev-backend dev-frontend

dev-backend: ## Run backend only (go run, port $$PORT default 8080)
	@if [ ! -f $(BACKEND_DIR)/.env ]; then \
		echo "WARNING: $(BACKEND_DIR)/.env not found. Copy from the example:"; \
		echo "  cp $(BACKEND_DIR)/.env.example $(BACKEND_DIR)/.env"; \
	fi
	cd $(BACKEND_DIR) && $(GO) run ./cmd/server

dev-frontend: ## Run frontend only (nuxt dev, port 3000)
	$(NPM) run dev -- --port $(FRONTEND_PORT) --host

# ───────────────────────────────────────────────────────────────
# Production run / preview
# ───────────────────────────────────────────────────────────────
preview: ## Preview frontend build output (nuxt preview)
	$(NPM) run preview

start: ## Run production build output (backend binary + frontend preview)
	@$(MAKE) -j2 start-backend start-frontend

start-backend: build-backend ## Run built backend
	./$(BIN)

start-frontend: ## Run built frontend (requires `make build-frontend` first)
	$(NPM) run preview

# ───────────────────────────────────────────────────────────────
# Utilities
# ───────────────────────────────────────────────────────────────
diagnose: ## Run Gemini connection diagnostics utility (backend/cmd/diagnose)
	cd $(BACKEND_DIR) && $(GO) run ./cmd/diagnose

vet: ## go vet + gofmt check for backend
	cd $(BACKEND_DIR) && $(GO) vet ./...
	cd $(BACKEND_DIR) && gofmt -l .

clean: ## Remove build output (.output, .nuxt, backend/bin)
	rm -rf .output .nuxt .nitro dist
	rm -rf $(BIN_DIR)
	@echo "Clean."

.PHONY: help install build build-backend build-frontend dev dev-backend dev-frontend preview start start-backend start-frontend diagnose vet clean
