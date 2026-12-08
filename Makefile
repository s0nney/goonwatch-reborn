# goonwatch-reborn — Docker Compose wrapper.
# Run `make help` to see the commands.

COMPOSE   := docker compose
SERVICE   := bot
GO_IMAGE  := golang:1.27-alpine
export HOST_UID := $(shell id -u)
export HOST_GID := $(shell id -g)

.DEFAULT_GOAL := help
.PHONY: help up down restart update logs status build test backup backups restore check-env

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

# Shell snippets shared by backup/restore: stop the bot if it is running, and start it again.
STOP_IF_RUNNING = RUNNING=$$($(COMPOSE) ps -q --status running $(SERVICE) 2>/dev/null); \
	if [ -n "$$RUNNING" ]; then echo "Stopping bot..."; $(COMPOSE) stop $(SERVICE) >/dev/null; fi
START_IF_WAS_RUNNING = if [ -n "$$RUNNING" ]; then echo "Starting bot..."; $(COMPOSE) start $(SERVICE) >/dev/null; fi

backup: ## Back up all data (data/ + config.yaml) to backups/*.tar.gz
	@test -f data/goonwatch.db || { echo "No database at data/goonwatch.db yet, nothing to back up."; exit 1; }
	@mkdir -p backups
	@$(STOP_IF_RUNNING); \
	OUT=backups/goonwatch-$$(date -u +%Y%m%d-%H%M%S).tar.gz; \
	tar -czf "$$OUT" data config.yaml; STATUS=$$?; \
	$(START_IF_WAS_RUNNING); \
	if [ $$STATUS -ne 0 ]; then echo "Backup FAILED"; exit 1; fi; \
	echo "Backup written to $$OUT ($$(du -h "$$OUT" | cut -f1))"

backups: ## List available backups, newest first
	@ls -1t backups/goonwatch-*.tar.gz 2>/dev/null || echo "No backups yet. Run: make backup"

restore: ## Restore a backup: make restore [BACKUP=backups/<file>.tar.gz] (default: newest)
	@FILE="$(BACKUP)"; \
	if [ -z "$$FILE" ]; then FILE=$$(ls -1t backups/goonwatch-*.tar.gz 2>/dev/null | head -1); fi; \
	if [ -z "$$FILE" ] || [ ! -f "$$FILE" ]; then echo "Backup not found: $${FILE:-no backups in backups/}"; exit 1; fi; \
	if ! tar -tzf "$$FILE" 2>/dev/null | grep -qx 'data/goonwatch.db'; then echo "$$FILE is not a goonwatch backup."; exit 1; fi; \
	echo "Restoring from: $$FILE"; \
	echo "Current data/ and config.yaml will be moved to backups/pre-restore-<time>/ (nothing is deleted)."; \
	if [ "$(FORCE)" != "1" ]; then \
		printf "Type 'yes' to continue: "; read ANSWER; \
		if [ "$$ANSWER" != "yes" ]; then echo "Aborted."; exit 1; fi; \
	fi; \
	mkdir -p backups; \
	TMP=$$(mktemp -d backups/.restore-XXXXXX); \
	if ! tar -xzf "$$FILE" -C "$$TMP"; then echo "Could not extract $$FILE, nothing changed."; exit 1; fi; \
	$(STOP_IF_RUNNING); \
	SAFE=backups/pre-restore-$$(date -u +%Y%m%d-%H%M%S); mkdir -p "$$SAFE"; \
	if [ -d data ]; then mv data "$$SAFE/data"; fi; \
	if [ -f config.yaml ]; then cp -p config.yaml "$$SAFE/config.yaml"; fi; \
	mv "$$TMP/data" data; \
	if [ -f "$$TMP/config.yaml" ]; then cp "$$TMP/config.yaml" config.yaml && rm -f "$$TMP/config.yaml"; fi; \
	rmdir "$$TMP"; \
	$(START_IF_WAS_RUNNING); \
	echo "Restore complete. Previous data saved in $$SAFE"
