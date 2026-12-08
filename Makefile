# goonwatch-reborn — Docker Compose wrapper.
# Run `make help` to see the commands.

COMPOSE   := docker compose
SERVICE   := bot
GO_IMAGE  := golang:1.27-alpine
export HOST_UID := $(shell id -u)
export HOST_GID := $(shell id -g)

.DEFAULT_GOAL := help
.PHONY: help up down restart update logs status build test backup check-env

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "}; {printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}'

check-env:
	@test -f .env || { echo "Missing .env — run: cp .env.example .env  and add your DISCORD_TOKEN"; exit 1; }
	@mkdir -p data

up: check-env ## Build (if needed) and start the bot in the background
	$(COMPOSE) up -d --build

down: ## Stop and remove the bot container (data is kept)
	$(COMPOSE) down

restart: check-env ## Restart the bot (picks up config.yaml changes)
	$(COMPOSE) restart $(SERVICE)

update: check-env ## Pull latest code (if a git repo), rebuild and redeploy
	@if [ -d .git ]; then git pull --ff-only; else echo "Not a git repo, skipping git pull"; fi
	$(COMPOSE) build --pull
	$(COMPOSE) up -d --force-recreate

logs: ## Follow the bot's logs
	$(COMPOSE) logs -f --tail=100 $(SERVICE)

status: ## Show container status
	$(COMPOSE) ps

build: ## Build the image without starting it
	$(COMPOSE) build

test: ## Run the Go tests inside a container (no local Go needed)
	docker run --rm -v "$(CURDIR)":/src -w /src -e GOTOOLCHAIN=auto -e CGO_ENABLED=0 \
		-v goonwatch-gomod:/go/pkg/mod $(GO_IMAGE) go test ./...

backup: ## Copy the database to ./backups with a timestamp (briefly stops the bot)
	@mkdir -p backups
	@test -f data/goonwatch.db || { echo "No database at data/goonwatch.db yet"; exit 1; }
	@RUNNING=$$($(COMPOSE) ps -q $(SERVICE) 2>/dev/null); \
	if [ -n "$$RUNNING" ]; then $(COMPOSE) stop $(SERVICE) >/dev/null; fi; \
	OUT=backups/goonwatch-$$(date -u +%Y%m%d-%H%M%S).db; \
	cp data/goonwatch.db "$$OUT"; \
	if [ -n "$$RUNNING" ]; then $(COMPOSE) start $(SERVICE) >/dev/null; fi; \
	echo "Backup written to $$OUT"
