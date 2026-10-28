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
help: ## Tampilkan daftar perintah yang tersedia
	@echo "Ziflo — perintah make yang tersedia:"
	@echo ""
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2}'
	@echo ""
	@echo "Contoh:"
	@echo "  make install          # install dependency pertama kali"
	@echo "  make dev              # jalan backend + frontend untuk development"
	@echo "  make build            # build backend + frontend untuk production"

# ───────────────────────────────────────────────────────────────
# Install
# ───────────────────────────────────────────────────────────────
install: ## Install dependency frontend (npm) & backend (go)
	$(NPM) install
	cd $(BACKEND_DIR) && $(GO) mod download

# ───────────────────────────────────────────────────────────────
# Build (production)
# ───────────────────────────────────────────────────────────────
build: build-backend build-frontend ## Build backend (Go binary) + frontend (Nuxt)

build-backend: ## Build backend saja -> backend/bin/server
	@mkdir -p $(BIN_DIR)
	cd $(BACKEND_DIR) && $(GO) build -o bin/server ./cmd/server
	@echo "OK: $(BIN)"

build-frontend: ## Build frontend saja (nuxt build)
	$(NPM) run build

# ───────────────────────────────────────────────────────────────
# Dev (development server)
# ───────────────────────────────────────────────────────────────
dev: ## Jalankan backend + frontend secara bersamaan (Ctrl+C untuk berhenti)
	@$(MAKE) -j2 dev-backend dev-frontend

dev-backend: ## Jalankan backend saja (go run, port $$PORT default 8080)
	@if [ ! -f $(BACKEND_DIR)/.env ]; then \
		echo "PERINGATAN: $(BACKEND_DIR)/.env tidak ditemukan. Salin dari contoh:"; \
		echo "  cp $(BACKEND_DIR)/.env.example $(BACKEND_DIR)/.env"; \
	fi
	cd $(BACKEND_DIR) && $(GO) run ./cmd/server

dev-frontend: ## Jalankan frontend saja (nuxt dev, port 3000)
	$(NPM) run dev -- --port $(FRONTEND_PORT)

# ───────────────────────────────────────────────────────────────
# Production run / preview
# ───────────────────────────────────────────────────────────────
preview: ## Preview hasil build frontend (nuxt preview)
	$(NPM) run preview

start: ## Jalankan hasil build production (backend binary + frontend preview)
	@$(MAKE) -j2 start-backend start-frontend

start-backend: build-backend ## Jalankan backend hasil build
	./$(BIN)

start-frontend: ## Jalankan frontend hasil build (butuh `make build-frontend` dulu)
	$(NPM) run preview

# ───────────────────────────────────────────────────────────────
# Utilitas
# ───────────────────────────────────────────────────────────────
diagnose: ## Jalankan utilitas diagnostik koneksi Gemini (backend/cmd/diagnose)
	cd $(BACKEND_DIR) && $(GO) run ./cmd/diagnose

vet: ## go vet + gofmt check untuk backend
	cd $(BACKEND_DIR) && $(GO) vet ./...
	cd $(BACKEND_DIR) && gofmt -l .

clean: ## Hapus hasil build (.output, .nuxt, backend/bin)
	rm -rf .output .nuxt .nitro dist
	rm -rf $(BIN_DIR)
	@echo "Bersih."

.PHONY: help install build build-backend build-frontend dev dev-backend dev-frontend preview start start-backend start-frontend diagnose vet clean
