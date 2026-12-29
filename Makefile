SHELL := /bin/bash
.DEFAULT_GOAL := help
-include .env
export
# Relative ASSET_ROOT values are relative to the repository.
override ASSET_ROOT := $(abspath $(or $(ASSET_ROOT),artifacts))
TEST_DATABASE_URL ?= $(DATABASE_URL)
PY := services/reconstruction/.venv/bin/python
WADDLE := bin/waddle

help: ## Show this help
	@grep -E '^[a-z-]+:.*##' Makefile | sed -E 's/:.*## /\t/' | expand -t 18

setup: ## Create .env, start the database, install everything, fetch model weights (1.8 GB)
	@test -f .env || sed "s/^GENERATION_TOKEN=$$/GENERATION_TOKEN=$$(openssl rand -hex 24)/" .env.example > .env
	docker compose up -d --wait
	cd services/reconstruction && uv sync
	cd apps/web && npm ci
	$(MAKE) weights migrate

weights: ## Download the pinned model weights and check their hashes
	cd services/reconstruction && .venv/bin/python -m waddle.weights

.PHONY: build
build:
	cd services/api && go build -o ../../bin/waddle ./cmd/waddle

migrate: build ## Apply database migrations
	$(WADDLE) migrate

ingest: build ## Import the catalogue (about 15 minutes the first time; resumable)
	$(WADDLE) ingest

screen: ## Judge which photos suit reconstruction (resumable)
	cd services/reconstruction && PYTHONPATH=. .venv/bin/python -m waddle.screen

cutouts: ## Build the ocean page images listed in data/ocean.json
	cd services/reconstruction && PYTHONPATH=. .venv/bin/python -m waddle.cutouts

audit: build ## Check licences, provenance and stored files
	$(WADDLE) audit

api: build ## Run the API
	$(WADDLE) serve

worker: ## Run the reconstruction worker
	cd services/reconstruction && PYTHONPATH=.:vendor .venv/bin/python -m waddle.worker

web: ## Run the web app in development
	cd apps/web && npm run dev

web-prod: ## Build and run the web app
	cd apps/web && npm run build && npm start

test: ## Run Go, Python and type checks in parallel
	@$(MAKE) -j3 --output-sync=target test-api test-worker test-web

test-api:
	cd services/api && test -z "$$(gofmt -l .)" && go vet ./... && go test ./...

test-worker:
	cd services/reconstruction && .venv/bin/python -m pytest -q

test-web:
	cd apps/web && npm run typecheck

e2e: ## Browser tests; needs the API and web app running with an imported catalogue
	cd apps/web && npm run test:e2e

demo: ## Recapture README pictures from the running site; DEMO_SPECIES=<id> also records a build
	cd apps/web && node scripts/demo.mjs stills dive $(if $(DEMO_SPECIES),build)

pages: ## Export a read-only copy to apps/web/out; stop the web app first. BASE_PATH=/repo REPO_URL=...
	cd apps/web && node scripts/export.mjs

pages-check: ## Browser tests of an export served at STATIC_URL
	cd apps/web && npx playwright test static

backup: ## Dump the database to backups/
	@mkdir -p backups
	docker compose exec -T db pg_dump -U waddle -Fc waddle > backups/waddle-$$(date +%Y%m%d-%H%M%S).dump
	@ls -t backups | head -1

restore: ## Replace the database with FILE=backups/x.dump
	@test -f "$(FILE)" || { echo "usage: make restore FILE=backups/x.dump"; exit 1; }
	docker compose exec -T db pg_restore -U waddle -d waddle --clean --if-exists --single-transaction < "$(FILE)"

.PHONY: pages pages-check demo screen cutouts help setup weights migrate ingest audit api worker web web-prod test test-api test-worker test-web e2e backup restore
