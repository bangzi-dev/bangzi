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
# Every worktree gets the same development password, so testing one does not
# mean remembering which account was set up in which checkout. The host refuses
# these variables unless ADDR is loopback or a private LAN address; devFallbackPassword in
# cmd/bangzi/main.go is the same string, so an autologin-only server that had to
# create its account still answers to this password.
DEV_PASSWORD ?= bangzi-dev
DEV_AUTOLOGIN ?= 0
ADMIN_PASS ?= $(DEV_PASSWORD)
URL        ?=
IMAGE      ?= 1
# The Dockerfiles read the binary out of a $TARGETPLATFORM directory, which is the
# layout GoReleaser stages its docker context in. So the image build stages the same
# layout locally and one Dockerfile serves both paths.
GOARCH     ?= $(shell go env GOARCH)
PLATFORM   := linux/$(GOARCH)
IMAGE_CTX  ?= .imagectx
# Unset means the Dockerfile's own default base. Point it at a mirror when gcr.io is
# unreachable from here, or at something with a shell when the image needs debugging:
#   make image BASE_IMAGE=docker.io/library/alpine:3.20
BASE_IMAGE ?=
BASE_ARG   := $(if $(BASE_IMAGE),--build-arg BASE_IMAGE=$(BASE_IMAGE),)
GO_TEST_FLAGS ?= -count=1
URLS       ?= https://cdn.jsdelivr.net/gh/bangzi-dev/plugins@main/registry.json https://no-such-host.invalid/registry.json http://127.0.0.1:9/registry.json

API := http://$(ADDR)

export ADDR API DATA BIN PID LOG COOKIE ADMIN_USER ADMIN_PASS URL URLS DEV_PASSWORD DEV_AUTOLOGIN

# Bound to a loopback address by default, which is what lets the development
# password through the host's check. For passwordless access from other
# devices on the same LAN, bind this machine's private address instead, e.g.
# `make run-bg ADDR=192.168.1.10:8080 DEV_AUTOLOGIN=1` — anyone who can reach
# that address is then an administrator with no login. Bind a wildcard or
# public address with `make run ADDR=0.0.0.0:8080 DEV_PASSWORD=` to opt out of
# both conveniences.
DEV_ENV := BANGZI_DEV_PASSWORD=$(DEV_PASSWORD) BANGZI_DEV_AUTOLOGIN=$(DEV_AUTOLOGIN)

.PHONY: help web embed build probe worker check ci image smoke-image run run-bg stop stop-all market-index market-failures sqlc audit

help: ## List the available targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-z0-9_-]+:.*## / {printf "  %-17s %s\n", $$1, $$2}' Makefile

sqlc: ## Regenerate the database queries from internal/db/queries
	sqlc generate

web: ## Build the SPA into web/dist
	cd web && bun run build

embed: web ## Copy web/dist into the directory the Go binary embeds
	@rm -rf $(EMBED)/assets
	@cp -R web/dist/. $(EMBED)/

# CGO and the host OS are the defaults for `make build`, but an image needs a linux
# binary, so the image target asks for one. Without this a macOS host happily packs a
# Mach-O into a linux/ image, which is exactly what the linux-only CI never caught.
IMAGE_GOENV := GOOS=linux GOARCH=$(GOARCH) CGO_ENABLED=0
GO_BUILD_ENV ?=

build: embed ## Build the single-binary server
	$(GO_BUILD_ENV) go build -o $(BIN) ./cmd/bangzi

probe: embed ## Build the probe binary, which the probe image copies in
	$(GO_BUILD_ENV) go build -o bangzi-probe ./cmd/bangzi-probe

worker: ## Build the dedicated plugin worker binary shipped next to the server and probe
	$(GO_BUILD_ENV) go build -o bangzi-worker ./cmd/bangzi-worker

# Same two scanners CI runs in the Vulnerabilities job, so a dependency bump can
# be checked before it becomes a red pull request. govulncheck is installed on
# demand at the version the workflow pins.
# Pinned, and installed with `go install` into GOPATH/bin so the wrapper script
# finds the same binary CI runs.
GOVULNCHECK_VERSION ?= v1.10.0
# The advisory API is only on the public npm registry, and a workstation pointed
# at a mirror would otherwise get a 404 instead of an audit. Override with
# `make audit AUDIT_REGISTRY=` to use whatever bun is already configured with.
AUDIT_REGISTRY ?= https://registry.npmjs.org

audit: ## Dependency vulnerability scan: go reachability and the frontend lockfile
	@go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
	@PATH="$$(go env GOPATH)/bin:$$PATH" bash .github/scripts/go-vulncheck.sh -show=traces ./...
	@BANGZI_AUDIT_REGISTRY=$(AUDIT_REGISTRY) bash .github/scripts/frontend-audit.sh

check: ## Formatting, vet, backend tests, web typecheck and tests
	@test -z "$$(gofmt -l cmd internal)" || { echo "run: gofmt -w cmd internal"; gofmt -l cmd internal; exit 1; }
	go vet ./...
	go test ./... $(GO_TEST_FLAGS)
	cd web && bun run typecheck && bun run format:check && bun run lint && bun test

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

image: ## Build both container images and run the healthcheck against the server
	@command -v docker >/dev/null 2>&1 || { echo "docker is not installed; make ci IMAGE=0 skips this"; exit 1; }
	$(MAKE) --no-print-directory build probe worker GO_BUILD_ENV="$(IMAGE_GOENV)"
	@rm -rf $(IMAGE_CTX) && mkdir -p $(IMAGE_CTX)/$(PLATFORM) $(IMAGE_CTX)/docker
	@cp $(BIN) $(IMAGE_CTX)/$(PLATFORM)/bangzi
	@cp bangzi-probe $(IMAGE_CTX)/$(PLATFORM)/bangzi-probe
	@cp bangzi-worker $(IMAGE_CTX)/$(PLATFORM)/bangzi-worker
	@cp -R docker/data $(IMAGE_CTX)/docker/
	docker build --platform=$(PLATFORM) $(BASE_ARG) -f Dockerfile -t bangzi:ci $(IMAGE_CTX)
	docker build --platform=$(PLATFORM) $(BASE_ARG) -f Dockerfile.probe -t bangzi-probe:ci $(IMAGE_CTX)
	docker run --rm bangzi-probe:ci version
	$(MAKE) --no-print-directory smoke-image SMOKE_IMAGE=bangzi:ci

# The healthcheck half of `image`, split out so the edge workflow can smoke-
# test its own multi-arch build (loaded for the host platform only) without
# re-deriving it: a workflow that copies this loop is a second place for the
# copy to go stale. SMOKE_IMAGE names an already-built server image.
SMOKE_IMAGE ?=
smoke-image: ## Run SMOKE_IMAGE and poll its healthcheck until it answers
	@docker rm -f bangzi-ci-check >/dev/null 2>&1 || true
	docker run -d --name bangzi-ci-check $(SMOKE_IMAGE)
	@ok=0; \
	for i in $$(seq 1 15); do \
		if docker exec bangzi-ci-check /bangzi healthcheck >/dev/null 2>&1; then ok=1; break; \
		fi; \
		sleep 2; \
	done; \
	docker rm -f bangzi-ci-check >/dev/null; \
	if [ $$ok -eq 1 ]; then echo "image is healthy"; else echo "image did not become healthy"; exit 1; fi

run: build ## Run in the foreground; Ctrl-C stops it
	@BANGZI_HTTP_ADDR=$(ADDR) BANGZI_DATA_DIR=$(DATA) $(DEV_ENV) ./$(BIN) serve

run-bg: build ## Run in the background and record the pid, so stop cannot hit another instance
	@if [ -s $(PID) ] && kill -0 "$$(cat $(PID))" 2>/dev/null; then \
		echo "already running (pid $$(cat $(PID))); make stop first"; exit 1; \
	fi
	@nohup env BANGZI_HTTP_ADDR=$(ADDR) BANGZI_DATA_DIR=$(DATA) $(DEV_ENV) ./$(BIN) serve > $(LOG) 2>&1 & \
		echo $$! > $(PID); \
		sleep 1; \
		if ! curl -fsS -o /dev/null $(API)/api/v1/auth/session; then \
			echo "nothing answered on $(API); last log lines:"; tail -5 $(LOG); exit 1; \
		fi; \
		if [ "$(DEV_AUTOLOGIN)" = "1" ]; then \
			echo "$(API)  pid $$(cat $(PID))  log $(LOG)  login $(ADMIN_USER) (no password needed)"; \
		else \
			echo "$(API)  pid $$(cat $(PID))  log $(LOG)  login $(ADMIN_USER)/$(DEV_PASSWORD)"; \
		fi

stop: ## Stop the instance that run-bg started
	@if [ -s $(PID) ]; then \
		pid=$$(cat $(PID)); \
		if kill $$pid 2>/dev/null; then echo "stopped $$pid"; else echo "$$pid was not running"; fi; \
		rm -f $(PID); \
	else \
		echo "no $(PID); nothing to stop"; \
	fi

# The bracket in the pattern keeps pgrep from matching the shell that runs this
# recipe, whose command line contains the same text. Other worktrees keep a stale
# .bangzi.pid after this; make stop reports "was not running" and make run-bg
# starts over, so nothing needs cleaning up by hand.
stop-all: ## Stop every bangzi server on this machine, pidfile or not
	@pids=$$(pgrep -f '[b]angzi serve' 2>/dev/null); \
	if [ -z "$$pids" ]; then echo "no bangzi server is running"; rm -f $(PID); exit 0; fi; \
	pgrep -fl '[b]angzi serve' | sed 's/^/  stopping /'; \
	kill $$pids 2>/dev/null; \
	sleep 1; \
	if pgrep -f '[b]angzi serve' >/dev/null 2>&1; then \
		echo "still running: $$(pgrep -f '[b]angzi serve' | tr '\n' ' ')"; exit 1; \
	fi; \
	rm -f $(PID); echo "all stopped"

# The settings endpoint never echoes the status page password back, and saving
# it empty keeps the stored one, so read-patch-write is safe here. Values reach
# jq and curl through the environment, never through make's own expansion. A
# DEV_AUTOLOGIN server needs no session cookie, so it skips the login call.
market-index: ## Point the market at one index URL: make market-index URL=...
	@test -n "$$URL" || { echo "URL=... is required"; exit 1; }
	@test -n "$$ADMIN_PASS" || [ "$(DEV_AUTOLOGIN)" = "1" ] || { echo "ADMIN_PASS=... is required unless DEV_AUTOLOGIN=1"; exit 1; }
	@if [ "$(DEV_AUTOLOGIN)" = "1" ]; then echo "DEV_AUTOLOGIN=1: no login needed"; else \
		jq -n --arg u "$$ADMIN_USER" --arg p "$$ADMIN_PASS" '{username:$$u,password:$$p}' \
			| curl -fsS -c $(COOKIE) -X POST $(API)/api/v1/auth/login -H 'Content-Type: application/json' -d @- -o /dev/null; \
	fi
	@curl -fsS -b $(COOKIE) $(API)/api/v1/settings | jq --arg u "$$URL" '.indexUrl = $$u' \
		| curl -fsS -b $(COOKIE) -X PUT $(API)/api/v1/settings -H 'Content-Type: application/json' -d @- \
		| jq -r '"indexUrl = \(.indexUrl)"'

market-failures: ## Print the error envelope for each URL: make market-failures
	@test -n "$$ADMIN_PASS" || [ "$(DEV_AUTOLOGIN)" = "1" ] || { echo "ADMIN_PASS=... is required unless DEV_AUTOLOGIN=1"; exit 1; }
	@if [ "$(DEV_AUTOLOGIN)" = "1" ]; then echo "DEV_AUTOLOGIN=1: no login needed"; else \
		jq -n --arg u "$$ADMIN_USER" --arg p "$$ADMIN_PASS" '{username:$$u,password:$$p}' \
			| curl -fsS -c $(COOKIE) -X POST $(API)/api/v1/auth/login -H 'Content-Type: application/json' -d @- -o /dev/null; \
	fi
	@body=$$(mktemp); \
	for u in $$URLS; do \
		curl -fsS -b $(COOKIE) $(API)/api/v1/settings | jq --arg u "$$u" '.indexUrl = $$u' \
			| curl -fsS -b $(COOKIE) -X PUT $(API)/api/v1/settings -H 'Content-Type: application/json' -d @- -o /dev/null; \
		code=$$(curl -s -b $(COOKIE) -o $$body -w '%{http_code}' $(API)/api/v1/market); \
		printf '%s %s\n' "$$code" "$$(jq -r '"\(.code // "uncoded") · \(.attempts | length) attempt(s) · \(.error)"' $$body 2>/dev/null)"; \
		printf '   <- %s\n' "$$u"; \
	done; \
	rm -f $$body
