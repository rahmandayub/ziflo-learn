SHELL := /bin/bash
.DEFAULT_GOAL := help

# ── Tools & paths ──────────────────────────────────────────────
GO          ?= go
NPM         ?= npm
BACKEND_DIR := backend
BIN_DIR     := $(BACKEND_DIR)/bin
BIN         := $(BIN_DIR)/server

# ── Ports (override: `make dev PORT=8080 FRONTEND_PORT=3000`) ──
# Backend port resolution order: command line/env PORT > backend/.env PORT > 8080.
BACKEND_ENV   := $(BACKEND_DIR)/.env
PORT_FROM_ENV := $(shell sed -n 's/^[[:space:]]*\(export[[:space:]][[:space:]]*\)\{0,1\}PORT[[:space:]]*=[[:space:]]*//p' $(BACKEND_ENV) 2>/dev/null | tail -n 1 | sed -e 's/[[:space:]]*#.*//' -e 's/["'\'']//g' | tr -d '[:space:]')
PORT          ?= $(if $(PORT_FROM_ENV),$(PORT_FROM_ENV),8080)
FRONTEND_PORT ?= 3000
export PORT

# Browser talks to the Go backend directly in dev (see resolveWsUrl), so the
# frontend must be told where it listens; Nuxt bakes this at process start.
WS_URL ?= ws://localhost:$(PORT)/ws/live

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
# ZIFLO_ENV has no default: unset means production, which fails closed. Set it
# explicitly for every dev entry point, and export the WS origin allowlist so
# the backend never falls back to the localhost default in a copied deploy.
DEV_ZIFLO_ENV      := dev
DEV_ALLOWED_ORIGINS := http://localhost:3000

dev: ## Run backend + frontend together (Ctrl+C to stop)
	@echo "backend: :$(PORT)  frontend: http://localhost:$(FRONTEND_PORT)  ws: $(WS_URL)"
	@$(MAKE) -j2 dev-backend dev-frontend

dev-backend: ## Run backend only (go run, port from PORT / backend/.env, default 8080)
	@if [ ! -f $(BACKEND_ENV) ]; then \
		echo "WARNING: $(BACKEND_ENV) not found. Copy from the example:"; \
		echo "  cp $(BACKEND_DIR)/.env.example $(BACKEND_ENV)"; \
	fi
	cd $(BACKEND_DIR) && ZIFLO_ENV=$(DEV_ZIFLO_ENV) ZIFLO_ALLOWED_ORIGINS=$(DEV_ALLOWED_ORIGINS) $(GO) run ./cmd/server

dev-frontend: ## Run frontend only (nuxt dev, port 3000)
	NUXT_PUBLIC_WS_URL=$(WS_URL) $(NPM) run dev -- --port $(FRONTEND_PORT) --host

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
# ───────────────────────────────────────────────────────────────
# Postgres (auth session foundation)
# ───────────────────────────────────────────────────────────────
db-up: ## Start dev Postgres (docker compose) and wait for readiness
	docker compose -f docker-compose.dev.yml up -d
	@for i in $$(seq 1 30); do \
		if docker compose -f docker-compose.dev.yml exec -T db pg_isready -U ziflo -d ziflo >/dev/null 2>&1; then \
			echo "OK: postgres ready"; exit 0; \
		fi; \
		sleep 1; \
	done; \
	echo "postgres did not become ready; check 'docker compose -f docker-compose.dev.yml ps'"; exit 1

db-down: ## Stop dev Postgres (data kept in ziflo_pgdata volume)
	docker compose -f docker-compose.dev.yml down

db-migrate: ## Apply backend/migrations/*.sql to the dev Postgres (dev convenience; the Go runner records versions at startup)
	for f in backend/migrations/*.sql; do \
		echo "applying $$f"; \
		docker compose -f docker-compose.dev.yml exec -T db psql -U ziflo -d ziflo -v ON_ERROR_STOP=1 -f - < "$$f"; \
	done

seed: ## Seed the dev DB with test users (requires ZIFLO_SEED_PASSWORD; ZIFLO_ENV=dev, refuses CI)
	cd $(BACKEND_DIR) && ZIFLO_ENV=dev $(GO) run ./cmd/seed

diagnose: ## Run Gemini connection diagnostics utility (backend/cmd/diagnose)
	cd $(BACKEND_DIR) && $(GO) run ./cmd/diagnose

vet: ## go vet + gofmt check for backend (fails on unformatted files)
	cd $(BACKEND_DIR) && $(GO) vet ./...
	@unformatted="$$(cd $(BACKEND_DIR) && gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "gofmt required for:"; echo "$$unformatted"; exit 1; \
	fi

test: ## Run backend (race) and frontend test suites
	cd $(BACKEND_DIR) && $(GO) test -race ./...
	$(NPM) test

clean: ## Remove build output (.output, .nuxt, backend/bin)
	rm -rf .output .nuxt .nitro dist
	rm -rf $(BIN_DIR)
	@echo "Clean."

# ───────────────────────────────────────────────────────────────
# Feedback evaluation (tools/feedback-eval)
# ───────────────────────────────────────────────────────────────
EVAL_DIR    := tools/feedback-eval
EVAL_CORPUS := $(EVAL_DIR)/corpus.jsonl
PY          ?= python3
EVAL_RESULTS ?=
EVAL_RELIABILITY_RESULTS ?=

eval-metrics: ## Print canonical metrics for the saved v1 and v2 runs
	cd $(EVAL_DIR) && $(PY) metrics.py --corpus corpus.jsonl --results runs/baseline-v1/results.jsonl
	@echo ""
	cd $(EVAL_DIR) && $(PY) metrics.py --corpus corpus.jsonl --results runs/v2-final/results.jsonl

eval-compare: ## Compare the saved v2 run against the committed v1 baseline
	cd $(EVAL_DIR) && $(PY) compare.py --baseline --after runs/v2-final/results.jsonl --corpus corpus.jsonl

eval-report: ## Emit reproducible master-table numbers from raw run files only (no hand-typed figures)
	cd $(EVAL_DIR) && $(PY) eval_report.py --all
	@echo ""
	@echo "Legacy HTML report (gitignored):"
	cd $(EVAL_DIR) && $(PY) make_report.py
	@echo "Open $(EVAL_DIR)/report.html"

eval-baseline: ## Rebuild baseline-v1.json from the saved v1 run (commit it if it changes)
	cd $(EVAL_DIR) && $(PY) metrics.py --corpus corpus.jsonl --results runs/baseline-v1/results.jsonl --json --out baseline-v1.json
	@echo "Review the diff before committing: $(EVAL_DIR)/baseline-v1.json"

eval-test: ## Unit-test the eval metric scripts (no model calls, no quota)
	$(PY) -m unittest discover -s $(EVAL_DIR) -p 'test_*.py' -v

eval-gate: ## Check the committed v2 snapshot against fixed thresholds (no model calls)
	cd $(EVAL_DIR) && $(PY) gate.py

eval-snapshot: ## Regenerate baseline-v2.json from saved runs (canonical + reliability; review before committing)
	@test -n "$(EVAL_RESULTS)" || { echo "set EVAL_RESULTS=<results.jsonl> (the canonical policy run)"; exit 1; }
	@test -n "$(EVAL_RELIABILITY_RESULTS)" || { echo "set EVAL_RELIABILITY_RESULTS=<results.jsonl> (the production-path run)"; exit 1; }
	cd $(EVAL_DIR) && $(PY) make_snapshot.py --results "$(EVAL_RESULTS)" --reliability-results "$(EVAL_RELIABILITY_RESULTS)" --pending ""

keygen: ## Print a fresh AES-256 key-encryption key (ZIFLO_KEY_ENCRYPTION_KEY)
	cd $(BACKEND_DIR) && $(GO) run ./cmd/keygen

check-keys: ## Fail if key-shaped material appears in tracked files
	./tools/check-no-keys.sh

check-models: ## Fail if non-allowed models or REST generative endpoints appear in tracked files
	./tools/check-no-models.sh

# The project name is pinned in docker-compose.staging.yml (name: ziflo-staging)
# so these never touch the dev stack's ziflo-db-1.
staging-check: ## Refuse to start staging with a missing or placeholder secret
	@test -f .env.staging || { echo "missing .env.staging (copy .env.staging.example and fill it)"; exit 1; }
	@for v in ZIFLO_STAGING_DB_PASSWORD ZIFLO_KEY_ENCRYPTION_KEY ZIFLO_STAGING_ORIGIN; do \
		value=$$(grep -E "^$$v=" .env.staging | cut -d= -f2-); \
		if [ -z "$$value" ] || [ "$$value" = "CHANGE_ME" ]; then \
			echo ".env.staging: $$v is missing or still CHANGE_ME"; exit 1; \
		fi; \
	done
	@addr=$$(grep -E "^ZIFLO_SMTP_ADDR=" .env.staging | cut -d= -f2-); \
	if [ -n "$$addr" ]; then \
		for v in ZIFLO_SMTP_FROM ZIFLO_SMTP_USERNAME ZIFLO_SMTP_PASSWORD; do \
			value=$$(grep -E "^$$v=" .env.staging | cut -d= -f2-); \
			if [ -z "$$value" ] || [ "$$value" = "CHANGE_ME" ]; then \
				echo ".env.staging: $$v is required once ZIFLO_SMTP_ADDR is set (and must not be CHANGE_ME)"; exit 1; \
			fi; \
		done; \
	fi
	@echo "OK: .env.staging has the required secrets"

staging-up: staging-check ## Build and start the staging stack (needs .env.staging)
	docker compose --env-file .env.staging -f docker-compose.staging.yml up -d --build

staging-down: ## Stop the staging stack (data kept)
	docker compose --env-file .env.staging -f docker-compose.staging.yml down

staging-logs: ## Follow staging app logs
	docker compose --env-file .env.staging -f docker-compose.staging.yml logs -f app

.PHONY: keygen staging-check staging-up staging-down staging-logs help install build build-backend build-frontend dev dev-backend dev-frontend preview start start-backend start-frontend db-up db-down db-migrate seed diagnose vet test clean eval-metrics eval-compare eval-report eval-baseline eval-test eval-gate eval-snapshot check-keys check-models
