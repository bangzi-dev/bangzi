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
| `BANGZI_WORKER_MEMORY_MB` | `256` | Memory cap for each plugin worker |

## Plugins

Official plugins live in [bangzi-dev/plugins](https://github.com/bangzi-dev/plugins):
notifiers (DingTalk, Feishu, WeCom, Server酱, Bark, Telegram, email), check
plugins (MySQL, PostgreSQL, Redis, MongoDB) and status page themes. Install
them from **Plugins** in the web UI; the host pulls the npm artifact, verifies
its sha512 integrity, shows the declared permissions and trial-runs the plugin
before it is enabled.

## Development

```sh
go test ./...                 # backend
cd web && bun install && bun run dev   # frontend
```

The frontend build output is copied into `internal/server/webui/dist` before the
Go build so the binary can embed it; the Dockerfile does this for you.

## Licence

Apache-2.0. See [LICENSE](LICENSE).
