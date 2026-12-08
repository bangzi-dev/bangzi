# Bangzi development shortcuts. Run `make` for the list.
#
# The SPA has to land in internal/server/webui/dist before the Go build, or the
# binary embeds whatever the last build left there.

ADDR       ?= 127.0.0.1:8080
DATA       ?= ./data
BIN        ?= bangzi
EMBED      := internal/server/webui/dist
PID        ?= .bangzi.pid
LOG        ?= .bangzi.log
COOKIE     ?= .bangzi.cookie
ADMIN_USER ?= admin
ADMIN_PASS ?=
URL        ?=
IMAGE      ?= 1
GO_TEST_FLAGS ?= -count=1
URLS       ?= https://cdn.jsdelivr.net/gh/bangzi-dev/plugins@main/registry.json https://no-such-host.invalid/registry.json http://127.0.0.1:9/registry.json

API := http://$(ADDR)

export ADDR API DATA BIN PID LOG COOKIE ADMIN_USER ADMIN_PASS URL URLS

.PHONY: help web embed build check ci image run run-bg stop market-index market-failures

help: ## List the available targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-z0-9_-]+:.*## / {printf "  %-17s %s\n", $$1, $$2}' Makefile

web: ## Build the SPA into web/dist
	cd web && bun run build

embed: web ## Copy web/dist into the directory the Go binary embeds
	@rm -rf $(EMBED)/assets
	@cp -R web/dist/. $(EMBED)/

build: embed ## Build the single-binary server
	go build -o $(BIN) ./cmd/bangzi

check: ## Formatting, vet, backend tests, web typecheck and tests
	@test -z "$$(gofmt -l cmd internal)" || { echo "run: gofmt -w cmd internal"; gofmt -l cmd internal; exit 1; }
	go vet ./...
	go test ./... $(GO_TEST_FLAGS)
	cd web && bun run typecheck && bun test

# Mirrors .github/workflows/ci.yml: the backend and frontend jobs with the race
# detector CI uses, then the container job. IMAGE=0 skips docker, and the web
# dependencies are assumed to be installed already.
ci: ## One shot over the whole suite, the way CI runs it
	$(MAKE) check GO_TEST_FLAGS="-count=1 -race"
	go build ./...
	$(MAKE) build
ifeq ($(IMAGE),1)
	$(MAKE) image
else
	@echo "IMAGE=0; skipped the container smoke test"
endif

image: ## Build the container image and run the healthcheck against it
	@command -v docker >/dev/null 2>&1 || { echo "docker is not installed; make ci IMAGE=0 skips this"; exit 1; }
	docker build -t bangzi:ci .
	@docker rm -f bangzi-ci-check >/dev/null 2>&1 || true
	docker run -d --name bangzi-ci-check bangzi:ci
	@ok=0; \
	for i in $$(seq 1 15); do \
		if docker exec bangzi-ci-check /bangzi healthcheck >/dev/null 2>&1; then ok=1; break; \
		fi; \
		sleep 2; \
	done; \
	docker rm -f bangzi-ci-check >/dev/null; \
	if [ $$ok -eq 1 ]; then echo "image is healthy"; else echo "image did not become healthy"; exit 1; fi

run: build ## Run in the foreground; Ctrl-C stops it
	@BANGZI_HTTP_ADDR=$(ADDR) BANGZI_DATA_DIR=$(DATA) ./$(BIN) serve

run-bg: build ## Run in the background and record the pid, so stop cannot hit another instance
	@if [ -s $(PID) ] && kill -0 "$$(cat $(PID))" 2>/dev/null; then \
		echo "already running (pid $$(cat $(PID))); make stop first"; exit 1; \
	fi
	@nohup env BANGZI_HTTP_ADDR=$(ADDR) BANGZI_DATA_DIR=$(DATA) ./$(BIN) serve > $(LOG) 2>&1 & \
		echo $$! > $(PID); \
		sleep 1; \
		if ! curl -fsS -o /dev/null $(API)/api/v1/auth/session; then \
			echo "nothing answered on $(API); last log lines:"; tail -5 $(LOG); exit 1; \
		fi; \
		echo "$(API)  pid $$(cat $(PID))  log $(LOG)"

stop: ## Stop the instance that run-bg started
	@if [ -s $(PID) ]; then \
		pid=$$(cat $(PID)); \
		if kill $$pid 2>/dev/null; then echo "stopped $$pid"; else echo "$$pid was not running"; fi; \
		rm -f $(PID); \
	else \
		echo "no $(PID); nothing to stop"; \
	fi

# The settings endpoint never echoes the status page password back, and saving
# it empty keeps the stored one, so read-patch-write is safe here. Values reach
# jq and curl through the environment, never through make's own expansion.
market-index: ## Point the market at one index URL: make market-index URL=... ADMIN_PASS=...
	@test -n "$$URL" || { echo "URL=... is required"; exit 1; }
	@test -n "$$ADMIN_PASS" || { echo "ADMIN_PASS=... is required"; exit 1; }
	@jq -n --arg u "$$ADMIN_USER" --arg p "$$ADMIN_PASS" '{username:$$u,password:$$p}' \
		| curl -fsS -c $(COOKIE) -X POST $(API)/api/v1/auth/login -H 'Content-Type: application/json' -d @- -o /dev/null
	@curl -fsS -b $(COOKIE) $(API)/api/v1/settings | jq --arg u "$$URL" '.indexUrl = $$u' \
		| curl -fsS -b $(COOKIE) -X PUT $(API)/api/v1/settings -H 'Content-Type: application/json' -d @- \
		| jq -r '"indexUrl = \(.indexUrl)"'

market-failures: ## Print the error envelope for each URL: make market-failures ADMIN_PASS=...
	@test -n "$$ADMIN_PASS" || { echo "ADMIN_PASS=... is required"; exit 1; }
	@jq -n --arg u "$$ADMIN_USER" --arg p "$$ADMIN_PASS" '{username:$$u,password:$$p}' \
		| curl -fsS -c $(COOKIE) -X POST $(API)/api/v1/auth/login -H 'Content-Type: application/json' -d @- -o /dev/null
	@body=$$(mktemp); \
	for u in $$URLS; do \
		curl -fsS -b $(COOKIE) $(API)/api/v1/settings | jq --arg u "$$u" '.indexUrl = $$u' \
			| curl -fsS -b $(COOKIE) -X PUT $(API)/api/v1/settings -H 'Content-Type: application/json' -d @- -o /dev/null; \
		code=$$(curl -s -b $(COOKIE) -o $$body -w '%{http_code}' $(API)/api/v1/market); \
		printf '%s %s\n' "$$code" "$$(jq -r '"\(.code // "uncoded") · \(.attempts | length) attempt(s) · \(.error)"' $$body 2>/dev/null)"; \
		printf '   <- %s\n' "$$u"; \
	done; \
	rm -f $$body
