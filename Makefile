# Local dev. Requires: docker, portless, go, pnpm, and a repo-root `.env` (cp .env.example .env).
# Checks also require golangci-lint, govulncheck, zizmor and gitleaks (CI installs pinned versions).
# `make check` fails unless TEST_DATABASE_URL points to a disposable *_test or *_tests database.
# Isolated test database (tmpfs, loopback-only, nothing persists; stop it to clean up):
#   docker run --rm -d --name goldfin-tests -p 127.0.0.1::5432 --tmpfs /var/lib/postgresql/data \
#     -e POSTGRES_USER=goldfin_test -e POSTGRES_DB=goldfin_test -e POSTGRES_HOST_AUTH_METHOD=trust \
#     postgres:16-alpine@sha256:721873c34ceb9f8d8fc265984940dc982404c105f19ad51be9fdc5970a6080ea
#   port=$(docker inspect goldfin-tests --format '{{(index (index .NetworkSettings.Ports "5432/tcp") 0).HostPort}}')
#   export TEST_DATABASE_URL="postgres://goldfin_test@127.0.0.1:$port/goldfin_test?sslmode=disable"
#   make check; docker stop goldfin-tests

.DEFAULT_GOAL := help

.PHONY: help check lint lint-go lint-types lint-ts up run watch dev down migrate logs

COMPOSE := portless compose

# `lint` runs its three groups in parallel; each group's lines still run in order.
MAKEFLAGS += --jobs=3 --output-sync=target

help:
	@echo "Goldfin local dev"
	@echo ""
	@echo "  make check    vet, lint, vulnerabilities, workflows, Go/unit tests, svelte-check, knip"
	@echo "  make lint     build, vet, golangci-lint, svelte-check, eslint, dependency-cruiser, knip (pre-push hook)"
	@echo "  make up       Start postgres, migrate, api; wait until api is healthy"
	@echo "  make run      Vite on the host via portless (after make up)"
	@echo "  make watch    Rebuild api on Go changes (foreground; run make up after)"
	@echo "  make dev      make up, then Vite and api auto-rebuild in one terminal"
	@echo "  make down     Stop all services"
	@echo "  make migrate  Apply migrations"
	@echo "  make mutation  changed Go and TypeScript lines vs origin/main (MUTATION_BASE= for full)"
	@echo "  make logs     Follow api logs"

lint: lint-go lint-types lint-ts

lint-go:
	go build ./...
	go vet ./...
	golangci-lint run

lint-types:
	pnpm check
	pnpm --dir Goldfin_Components check

lint-ts:
	pnpm lint:ts
	pnpm lint:boundaries
	pnpm knip

check: lint
	govulncheck ./...
	zizmor .github/workflows
	gitleaks detect --no-banner --redact
	go test ./...
	pnpm test:unit
	pnpm --dir Goldfin_Components test

# Run migrate explicitly so the stack does not rely on an implicit migrate container for `up`.
up:
	$(COMPOSE) up -d --build postgres
	$(COMPOSE) run --rm --build migrate
	$(COMPOSE) up -d --build --no-deps --wait api

# `run` does not call `up`; run `make up` first. Vite at https://<worktree-prefix>goldfin.localhost (portless).
# Set API_URL in `.env` to https://api.goldfin.localhost for the `/api` proxy. Postgres stays on 127.0.0.1:5432.
# If Vite logs never appear, `MAKEFLAGS` may be buffering (`--output-sync=target`); run `portless run` instead.
run:
	portless run

# `portless compose watch` is a plain docker passthrough and drops portless port overrides on rebuild.
# Foreground `up --watch` keeps the override model; exiting removes the route until `make up`.
watch: MAKEFLAGS += -Onone
watch:
	$(COMPOSE) up --build --no-deps --watch api

# Background api watch plus foreground `portless run`; Ctrl+C trap stops both (no `make down`).
dev: MAKEFLAGS += -Onone
dev:
	$(MAKE) up
	@watch_pid=; \
	status=0; \
	cleanup() { \
		if [ -n "$$watch_pid" ] && kill -0 "$$watch_pid" 2>/dev/null; then \
			kill -TERM "$$watch_pid" 2>/dev/null || true; \
			wait "$$watch_pid" 2>/dev/null || true; \
		fi; \
		$(COMPOSE) stop api 2>/dev/null || true; \
	}; \
	trap 'cleanup' EXIT INT TERM; \
	$(COMPOSE) up --build --no-deps --watch api & watch_pid=$$!; \
	portless run || status=$$?; \
	exit $$status

down:
	$(COMPOSE) down

migrate:
	$(COMPOSE) run --rm migrate

logs: MAKEFLAGS += -Onone
logs:
	$(COMPOSE) logs -f api

# An explicitly empty base selects the scheduled full run.
MUTATION_BASE ?= origin/main

.PHONY: mutation mutation-go mutation-web
mutation: mutation-go mutation-web

mutation-go:
	mkdir -p reports/mutation-go
	gomutants --workers=2 --cache=off --output reports/mutation-go/results.json \
		$(if $(MUTATION_BASE),--changed-since "$(MUTATION_BASE)" --threshold-efficacy 80 --annotations=github) \
		./internal/... ./cmd/...

mutation-web:
	$(if $(MUTATION_BASE),pnpm exec node scripts/mutation-ts.mjs --base "$$(git merge-base HEAD "$(MUTATION_BASE)")",pnpm mutation)
