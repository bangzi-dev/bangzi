# Bangzi 梆子

*The night watchman's clapper, for your servers.*

Bangzi is a lightweight, self-hosted uptime monitor: one Go binary, one data
directory, and a plugin ecosystem for notification channels and extra check
types.

The name comes from the clapper a night watchman carried on patrol in ancient
China — it told the time and it raised the alarm. It is the original
monitoring and alerting system.

## What it does

- **Checks**: HTTP(S) with keyword / JSON-path assertions and certificate
  expiry, TCP port, ICMP ping, DNS records, and push heartbeats.
- **Alerting**: a retry threshold before a monitor is declared down, incident
  tracking, recovery notifications, and host-side throttling so a failure storm
  does not get you rate-limited by the chat platform.
- **Notifications**: a built-in webhook template channel that covers most
  simple integrations, plus JavaScript plugins for channels that need signing
  or multi-step logic.
- **Plugins**: installed from npm through the web UI, executed in an isolated
  worker subprocess with a declared, host-enforced permission set.
- **Status page**: server-rendered, so it still loads when everything else is
  on fire. Themes are asset-only plugins and apply without a restart.
- **Probes**: run checks from other locations with a separate `bangzi-probe`
  binary that only makes outbound connections and buffers results while
  offline.

## Running it

### Docker (recommended)

```sh
mkdir -p data && chown -R 65532:65532 data
docker compose up -d
```

Then open <http://localhost:8080> and create the administrator account on first
visit.

The images are published to two registries under the same tags (`latest`, and
`vX` / `vX.Y` / `vX.Y.Z` per release), so either name works if one is hard to
reach:

```sh
docker run -d -p 8080:8080 -v ./data:/data ghcr.io/bangzi-dev/bangzi:latest
docker run -d -p 8080:8080 -v ./data:/data docker.io/bangzidev/bangzi:latest
```

The probe image follows the same naming: `ghcr.io/bangzi-dev/bangzi-probe` and
`docker.io/bangzidev/bangzi-probe`.

### Binary

```sh
go build -o bangzi ./cmd/bangzi
BANGZI_DATA_DIR=./data ./bangzi
```

### Probes

Register a probe in **Settings**, copy the one-time token, then run the probe
binary on the machine you want to measure from:

```sh
go build -o bangzi-probe ./cmd/bangzi-probe
./bangzi-probe --server https://bangzi.example.com --token TOKEN \
  --name shanghai --location "上海 · 腾讯云"
```

Assign monitors to a location from the monitor form. Any location failing
alerts with that location attached, and a probe that loses its connection
buffers results and backfills them when it reconnects.

### Configuration

Process-level settings come from the environment; everything else is edited in
the web UI and stored in SQLite.

| Variable | Default | Meaning |
|---|---|---|
| `BANGZI_HTTP_ADDR` | `:8080` | Listen address |
| `BANGZI_DATA_DIR` | `./data` | SQLite database, plugins, themes |
| `BANGZI_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `BANGZI_LOG_FORMAT` | `text` | `text` or `json` |
| `BANGZI_COOKIE_SECURE` | `false` | Set to `true` when served over HTTPS |
| `BANGZI_WORKER_MEMORY_MB` | `256` | Heap budget per plugin worker; soft, pair it with a container memory limit |
| `BANGZI_SECRET_KEY` | generated | 32-byte key (base64 or hex) that encrypts plugin secrets |
| `BANGZI_DEV_PASSWORD` | unset | Development password; loopback listener only |
| `BANGZI_DEV_USER` | `admin` | Account `BANGZI_DEV_PASSWORD` applies to |
| `BANGZI_DEV_AUTOLOGIN` | `false` | Serve every request as the development account; loopback only |

### Local development login

Each worktree gets its own database, so each one used to need its own account —
`make run` / `make run-bg` instead apply a fixed development password of
`bangzi-dev` to the `admin` account, resetting it on every start. `make
market-index` and `make market-failures` use it too, so they need no arguments
against a `make`-started server.

For no password at all, start with `make run-bg DEV_AUTOLOGIN=1`: requests
without a session are served as the development account, so the browser opens
straight into the dashboard and **Sign out** does nothing.

Both are local-only. The host refuses to start with either one unless
`BANGZI_HTTP_ADDR` names a loopback address — `127.0.0.1:8080` is accepted,
`:8080` and `0.0.0.0:8080` are not. Bind a reachable address with
`make run ADDR=0.0.0.0:8080 DEV_PASSWORD=`, and the setup screen stays in charge.

## Secrets

A plugin marks a configuration field as secret with `format: "password"` or
`writeOnly: true` in its `configSchema`. Those values are stored encrypted
(AES-256-GCM) in their own table, outside the configuration document, and are
never returned by any API: a read reports only whether each secret is `set` or
`unreadable`. Writing follows one rule set — leaving the field empty keeps the
stored value, `null` clears it, and a new value replaces it.

The key comes from `BANGZI_SECRET_KEY` when it is set; otherwise the host
generates `<data-dir>/secret.key` with mode `0600` on first start and reuses it
afterwards. Keep it safe:

- Backups do not include the key. Restoring an archive on another host needs
  the same `BANGZI_SECRET_KEY` or a copy of `secret.key`, otherwise the stored
  secrets come back as `unreadable` and have to be entered again.
- Changing or losing the key orphans every stored ciphertext. The UI says so
  per field and asks for the value again; there is no key rotation yet.
- Plugin log output masks the secret values of the configuration in use, which
  catches the common case of a plugin printing its own config. A plugin that
  encodes a secret before logging it still gets through.

### Probe transport

A probe authenticates with a bearer token and receives its monitor assignment —
including plugin secrets in cleartext — as JSON over the same connection it
uses for results. Terminate TLS in front of the host and keep probe tokens
scoped to a single probe; payload encryption is deliberately not implemented.

## Plugins

Official plugins live in [bangzi-dev/plugins](https://github.com/bangzi-dev/plugins):
notifiers (DingTalk, Feishu, WeCom, Server酱, Bark, Telegram, email), check
plugins (MySQL, PostgreSQL, Redis, MongoDB) and status page themes. Install
them from **Plugins** in the web UI; the host pulls the npm artifact, verifies
its sha512 integrity, shows the declared permissions and trial-runs the plugin
before it is enabled.

## Development

```sh
cd web && bun install   # once
make check              # the fast loop over every check
make run-bg             # http://127.0.0.1:8080
```

Bare `make` lists the targets and `make -n <target>` shows what one would run.

| Target | Usage |
| --- | --- |
| `web` | `make web` builds the SPA into `web/dist`. |
| `embed` | `make embed` copies `web/dist` into `internal/server/webui/dist`, the directory the Go binary embeds. |
| `build` | `make build` runs `web` and `embed`, then `go build -o bangzi ./cmd/bangzi`. |
| `check` | `make check` runs gofmt, `go vet`, the backend tests, and the web typecheck and tests. |
| `ci` | `make ci` runs what CI runs: `check` with `-race`, `go build ./...`, `build`, then the container smoke test. `make ci IMAGE=0` skips the docker step. |
| `image` | `make image` builds `bangzi:ci` and repeats CI's healthcheck against it. Needs access to the base image registries. |
| `run` | `make run ADDR=127.0.0.1:8080 DATA=./data` serves in the foreground; Ctrl-C stops it. |
| `run-bg` | `make run-bg` serves in the background, records the pid in `.bangzi.pid`, logs to `.bangzi.log`, and fails if nothing answered. `DEV_AUTOLOGIN=1` drops the login screen. |
| `stop` | `make stop` stops the pid in `.bangzi.pid` only, so it cannot reach another instance. |
| `stop-all` | `make stop-all` stops every `bangzi serve` on the machine, including other worktrees'. |
| `market-index` | `make market-index URL=https://example.com/registry.json` logs in and changes the market index URL, leaving the other settings alone. |
| `market-failures` | `make market-failures URLS="url1 url2"` prints the error envelope for each index URL; the default set covers 404, DNS and a refused port. |

Overridable variables: `ADDR` (`127.0.0.1:8080`), `DATA` (`./data`), `BIN`
(`bangzi`), `PID`, `LOG`, `COOKIE` (the `.bangzi.*` scratch files), `DEV_PASSWORD`
(`bangzi-dev`), `DEV_AUTOLOGIN` (`0`), `ADMIN_USER` (`admin`), `ADMIN_PASS` (the
`DEV_PASSWORD`), `URL`, `URLS`, `IMAGE`, `GO_TEST_FLAGS`.

The frontend build output has to be copied into `internal/server/webui/dist`
before the Go build so the binary can embed it; `make build` keeps that order
and the Dockerfile follows it too.

## Licence

Apache-2.0. See [LICENSE](LICENSE).
