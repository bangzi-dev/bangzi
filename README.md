<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo/bangzi-mark-dark.svg" />
    <img src="assets/logo/bangzi-mark.svg" alt="Bangzi 梆子 logo" width="144" height="144" />
  </picture>
</p>

<h1 align="center">Bangzi 梆子</h1>

<p align="center">
  <em>The night watchman's clapper, for your servers.</em>
</p>

<p align="center">
  <a href="https://github.com/bangzi-dev/bangzi/actions/workflows/ci.yml"><img src="https://github.com/bangzi-dev/bangzi/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
  <a href="https://github.com/bangzi-dev/bangzi/releases"><img src="https://img.shields.io/github/v/release/bangzi-dev/bangzi" alt="Release" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-blue" alt="License" /></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/go-1.27-00ADD8" alt="Go" /></a>
</p>

Bangzi is a self-hosted uptime monitor that ships as one Go binary: no runtime,
no build stage inside the container, no sidecar database. Checks, incidents,
notifications, a public status page and remote probes all live in that file, and
the parts that cannot fit — new notification channels, new check types, status
page themes — arrive as sandboxed JavaScript plugins you install from the web UI.

The name comes from the clapper a night watchman carried on patrol in ancient
China — it told the time and it raised the alarm. It is the original monitoring
and alerting system.

## What it does

- **Checks**: HTTP(S) with keyword, JSON-path and status-range assertions plus
  certificate expiry, TCP port, ICMP ping, DNS records (A, AAAA, CNAME, MX, TXT,
  NS, SOA, SRV, CAA, PTR), and push heartbeats. Ten-second minimum interval, and
  a monitor that is failing gets polled faster than one that is healthy.
- **Alerting**: a retry threshold before a monitor is declared down, incident
  tracking, recovery notifications, and host-side throttling so a failure storm
  does not get you rate-limited by the chat platform.
- **Notifications**: one built-in channel — a templated webhook that covers most
  simple integrations — and everything else as plugins for channels that need
  signing or multi-step logic.
- **Plugins**: installed from npm through the web UI. The host requires the
  tarball's sha512, shows the permissions the manifest declares, trial-runs the
  plugin before it can be enabled, and keeps the previous version for rollback.
- **Sandbox**: each plugin runs in its own worker subprocess under a JavaScript
  engine with no `require` and no filesystem, started with an environment
  reduced to `TZ`, and allowed to open outbound connections only to the hostnames
  it asked for.
- **Status pages**: as many as you like, each on its own slug or custom domain,
  with its own layout, password, theme and indexing rules. They are rendered on
  the server, so they load with JavaScript disabled, and they carry grouped
  monitors, announcements, incident history, maintenance windows, certificate
  expiry, an RSS feed and an SVG badge. Themes are asset-only plugins that
  apply without a restart.
- **Multiple locations**: a monitor runs from everywhere you attach — the built-in
  `local`, plus one network per `bangzi-probe` you deploy. Availability is tracked
  per location, the monitor page has a status-by-location table, and an alert
  names the location that saw the failure. A probe cut off from the host keeps
  buffering results and backfills them when it reconnects, so a probe going
  offline never reads as the service going down.

## Against Uptime Kuma

Uptime Kuma is the default answer in this category, and Bangzi is not a clone of
it. The differences that matter are structural:

| | Bangzi | Uptime Kuma |
|---|---|---|
| Host runtime | none — one static Go binary | Node.js ≥ 20.4, and Git, npm, pm2 from source |
| Image you pull | ≈11 MiB | ≈149 MiB |
| Minimum check interval | 10 s | 20 s |
| A notification channel it lacks | install a plugin from the web UI | a pull request upstream |
| A check type or theme it lacks | a sandboxed JS plugin, npm-installed, integrity-checked | a source file and a rebuild |
| Status page | server-rendered, loads with JavaScript off; several pages, each with its own slug, password and domain | a Vue SPA; one page per install is the norm, and its password column is dead code |
| Status page history | daily bars for up to a year, or the last 100 checks | the last 100 checks |
| Status page access | per-page password, publish switch and noindex that are enforced | public only |
| Multiple locations | your own probe per site, per-location availability | Globalping's public nodes |

Image sizes are compressed layers for one architecture, read from each registry's
manifest for its `latest` tag.

Bangzi is deliberately narrow: one administrator, no built-in TLS listener —
you put a reverse proxy in front — and no attempt at multi-tenancy. What the effort goes into instead is the plugin boundary, the part of this
category nobody else has bothered to build.

## Running it

### Docker (recommended)

```sh
mkdir -p data && chown -R 65532:65532 data
docker compose up -d
```

Then open <http://localhost:8080> and create the administrator account on first
visit. Without the compose file, one container does the same job:

```sh
docker run -d --restart=unless-stopped -p 8080:8080 -v ./data:/data \
  ghcr.io/bangzi-dev/bangzi:latest
```

Both images are published to Docker Hub under the same tags —
`docker.io/bangzidev/bangzi` and `docker.io/bangzidev/bangzi-probe` — so change
the name if ghcr.io is hard to reach. Tags are `latest` plus `vX` / `vX.Y` /
`vX.Y.Z` per release, and each one is a manifest covering linux/amd64 and
linux/arm64.

### Binary

Releases carry `bangzi` and `bangzi-probe` for linux, darwin and windows on
amd64 and arm64: <https://github.com/bangzi-dev/bangzi/releases>. Unpacked, the
server needs only a data directory:

```sh
BANGZI_DATA_DIR=./data ./bangzi
```

Or build it from a clone, which needs Bun only to produce the web UI that the
binary embeds:

```sh
cd web && bun install && cd ..
make build     # web -> embed -> go build -o bangzi ./cmd/bangzi
```

### Multiple locations

Every monitor has a `local` result from the host itself. Add a location by
registering a probe under **Settings → Detection locations**, copying the
one-time token, and running the probe binary on the machine you want to measure
from:

```sh
./bangzi-probe --server https://bangzi.example.com --token TOKEN \
  --name shanghai --location "Shanghai · Tencent Cloud"
```

Tick the new locations on a monitor and it gets checked from each of them:
availability splits per location, the monitor page shows a status-by-location
table, and an alert names the location that saw the failure. The probe never
listens — every request goes out to the host — and it buffers results while
disconnected, so a dropped link reads as a gap in that probe's row instead of an
outage.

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
| `BANGZI_DEV_PASSWORD` | unset | Development password; loopback or private-LAN listener only |
| `BANGZI_DEV_USER` | `admin` | Account `BANGZI_DEV_PASSWORD` applies to |
| `BANGZI_DEV_AUTOLOGIN` | `false` | Serve every request as the development account; loopback or private-LAN listener only |

### Local development login

Each worktree gets its own database, so each one used to need its own account —
`make run` / `make run-bg` instead apply a fixed development password of
`bangzi-dev` to the `admin` account, resetting it on every start. `make
market-index` and `make market-failures` use it too, so they need no arguments
against a `make`-started server.

For no password at all, start with `make run-bg DEV_AUTOLOGIN=1`: requests
without a session are served as the development account, so the browser opens
straight into the dashboard and **Sign out** does nothing.

Both stay on the local network. The host refuses to start with either one
unless `BANGZI_HTTP_ADDR` is a loopback address (`127.0.0.1:8080`) or this
machine's specific private-LAN address (`192.168.1.10:8080`), so
`make run-bg ADDR=192.168.1.10:8080 DEV_AUTOLOGIN=1` serves the console
passwordlessly to devices on the same LAN — anyone who can reach that address
is an administrator, so keep it to trusted networks. Wildcard binds (`:8080`,
`0.0.0.0:8080`) and public addresses are still refused. Bind a reachable
address with `make run ADDR=0.0.0.0:8080 DEV_PASSWORD=`, and the setup screen
stays in charge.

## Plugins

Official plugins live in [bangzi-dev/plugins](https://github.com/bangzi-dev/plugins):
notifiers (Bark, Telegram, Resend, DingTalk, Feishu, WeCom, ServerChan), check
plugins (MySQL, PostgreSQL, Redis, MongoDB) and status page themes. Install
them from **Plugins** in the web UI; the host pulls the npm artifact, verifies
its sha512 integrity, shows the declared permissions and trial-runs the plugin
before it is enabled.

A plugin that needs no configuration beyond a token is usually a webhook
template away from working already, and that is the cheaper path: point the
built-in webhook channel at whatever endpoint your chat platform gives you and
render the body with `{{placeholder}}`.

The isolation is a cooperative one, not a kernel one. The worker is the same
executable running as the same user, which is exactly why it is handed an
environment of one variable and no `require`: anything the host keeps in
`BANGZI_SECRET_KEY`, a database path or a proxy URL would otherwise be within
reach of plugin code. Put Bangzi in a container if you want the boundary to be
enforced below the process.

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

## Version

`GET /api/v1/version` answers without a session, so a deployment can be
identified before anyone signs in. It is the same build metadata `bangzi
version` prints, minus the Go toolchain line:

```sh
curl -s https://monitor.example.com/api/v1/version
{"version":"0.0.1","tag":"v0.0.1","commit":"1a2b3c4","date":"2026-12-09T01:35:59Z"}
```

The two spellings are both deliberate, and this is the contract clients rely on:

- `version` is the bare form — the same string `bangzi version` prints as
  `bangzi 0.0.1`, and the value backup archives record. Quote this in a report.
- `tag` is the same release as a tag, `v0.0.1`, which is what the container
  images and GitHub releases are named. It is absent for anything that is not a
  release, so `vdev` cannot appear.

A client that wants to show a version prints `tag` when it exists and `version`
otherwise; it should not add a `v` itself. The console does exactly that.

A source build has no commit, date or tag to report and leaves all three fields
out. The response carries `Cache-Control: no-store`: an operator behind a CDN
must not be handed the version from before their upgrade.

The console shows the version under the account name, and activating it (a
click, or Enter on the focused button) reveals the commit hash and build date,
with the date in RFC3339 so it can be pasted into a report unchanged.

### Update notices

Settings has a **Check for new releases** switch, off by default. Turning it on
is the one place a self-hosted instance starts talking to the internet: the
server asks `api.github.com` for the newest release, caches the answer for 20
minutes, and never lets that call fail the request — an unreachable GitHub
either serves the last answer or says nothing. Instances with the switch off make
no outbound request at all.

When the check is on and a newer release exists, the version badge turns amber
and its panel lists the release, links the notes and offers the upgrade command
(`docker pull ghcr.io/bangzi-dev/bangzi:vX.Y.Z`) with a copy button. It is a
notice, never a self-updater: nothing here replaces the running binary.

Source builds (`version == dev`) and builds that are already current report no
update.

## API tokens

The REST API under `/api/v1` accepts a bearer token as well as the console's
session cookie, so a deploy script does not have to log in and hold a session:

```sh
# Create a token in the console (Settings → API tokens) and copy it once.
curl -H "Authorization: Bearer $BANGZI_TOKEN" https://monitor.example.com/api/v1/monitors

# Or from the API itself, with a session or an existing token:
curl -X POST -H "Authorization: Bearer $BANGZI_TOKEN" \
  -d '{"name":"deploy"}' https://monitor.example.com/api/v1/tokens
```

- `GET /api/v1/tokens` lists tokens without their secrets, `POST` creates one and
  returns the secret exactly once, `DELETE /api/v1/tokens/{id}` revokes it.
- Only a SHA-256 of the token is stored. A token is administrator-equivalent: it
  can read and change everything the console can, so keep it out of browsers.
- `last_used_at` is written at most once a minute per token, because SQLite has a
  single writer and an authenticated request should not become a write.
- A missing or malformed `Authorization` header is ignored rather than rejected:
  the request is handled as a browser one, which is what keeps the console
  working.

## Metrics

Enable **Settings → Prometheus metrics** and scrape `/metrics` with an API token:

```yaml
# prometheus.yml
scrape_configs:
  - job_name: bangzi
    authorization:
      credentials: <token from Settings → API tokens>
    static_configs:
      - targets: ["monitor.example.com"]
```

The endpoint is off by default and answers `404` while it is, because its labels
carry monitor names. With it on, a request without a valid bearer token gets
`401`. One scrape is a fixed four queries, whatever the number of monitors.

| Metric | Labels | Meaning |
|---|---|---|
| `bangzi_monitor_up` | `monitor`, `kind`, `probe` | 1 up, 0 down; absent until the first check |
| `bangzi_monitor_uptime_ratio_24h` | `monitor`, `probe` | Availability over the last 24 hours, 0–1 |
| `bangzi_monitor_last_check_timestamp_seconds` | `monitor`, `probe` | Unix time of the newest check |
| `bangzi_monitor_last_latency_seconds` | `monitor`, `probe` | Latency of the newest check |
| `bangzi_incidents_open` | — | Incidents that have not been resolved |
| `bangzi_monitors_total` | `enabled` | Monitors by whether they are enabled |

`monitor` is the display name, so renaming a monitor starts a new series.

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

## Plugin index format

The market reads a `registry.json`:

```json
{
  "version": 2,
  "updatedAt": "2026-12-10T00:00:00.000Z",
  "plugins": [
    {
      "id": "bark",
      "npmPackage": "@bangzi-dev/plugin-bark",
      "version": "1.1.0",
      "integrity": "sha256:<hex digest of the packed tarball>"
    }
  ]
}
```

- `version` is the schema version of the file. This host understands up to
  **2**, and refuses anything newer with a message saying so, because silently
  ignoring a field it has never been taught is how a schema bump weakens checks
  on the machines that did not upgrade.
- `integrity` pins the exact tarball bytes. From schema version 2 every entry
  must carry it, and an entry without one is refused. Version 1 indexes predate
  the field, so they still install, but the marketplace marks those plugins
  **Unverified** and the install result says so.

What this protects: a tampered artifact in transit, in a cache, or at a mirror.
What it cannot protect: a compromised index, because whoever writes the catalogue
also writes the hashes. Signing the index is the follow-up; until then, point
the index URL at a file you control and review the digests. The full threat model
is in the comment on `internal/plugin/market`.

## Plugin API changes

`internal/plugin/manifest/manifest.go` declares `HostAPIVersion`, the contract every
plugin builds against. `bangzi-dev/plugins` mirrors that version by hand in three
places — `devkit/validate.js`, the note at the top of `devkit/host.d.ts`, and
`devkit/README.md` — which is how the devkit came to describe a contract the host
no longer implemented.

A change to that constant now opens (or updates) a pull request in the plugins
repository by itself, through `.github/workflows/plugins-sync.yml`:

- It runs on a push to `main` that touches the manifest, and on demand.
- The branch is fixed per version (`host-api-<version>`) and force-pushed, and
  the pull request is looked up before one is opened, so a re-run updates the
  same PR instead of opening a second one.
- It never pushes to `main` there: the PR is the only path.
- It needs a `PLUGINS_SYNC_TOKEN` secret — a fine-grained PAT with
  `contents: write` and `pull-requests: write` on `bangzi-dev/plugins` and
  nothing else. Without it the job prints what to create and exits 0, so a fork
  or an unconfigured checkout is not red because of a missing secret.
- If a mirror it expects is gone (someone renamed the constant), the job fails
  and names the file: a half-synced devkit is worse than a red workflow.

## Dependencies

Two scanners run on every pull request and again every Monday morning, so a CVE
published after a quiet week still gets noticed:

```sh
make audit
```

- `govulncheck` walks Go's call graph and fails only on a vulnerability this
  binary can actually reach.
- `bun audit` checks the frontend lockfile against the npm advisory API.
  Accepted advisories are listed, with a reason, in
  `.github/bun-audit-ignore`; try `bun audit fix` first.

Dependabot opens one grouped pull request per ecosystem each Monday — Go
modules, the `web` lockfile and the workflow actions — and CI gates them like
any other change. The advisory API is public-registry only, so `make audit`
points the audit at `registry.npmjs.org`; set `AUDIT_REGISTRY=` to keep whatever
bun is already configured with.

## Releasing

A `vX.Y.Z` tag publishes the archives, both containers and the GitHub release
through GoReleaser. **Cut the tag from `main`**, on a commit whose `main` run is
green: a guard reads the tag's ancestry and fails the release before anything
builds if the commit is not on `main`, and refuses a tag whose release already
exists. That leaves `workflow_dispatch` as the only way to re-run a tag, which
is deliberate — a re-pushed tag is almost always a mistake.

To see what a tag would upload without publishing anything — checksums, archive
contents, and the version each binary reports:

```sh
gh workflow run release.yml -f tag=v0.0.1 -f dry_run=true
```

The report is the run's `release-dry-run` artifact. A dry run publishes nothing,
so it skips both the Docker Hub login and the post-publish verification.

`verify` runs after a real publish and checks the published artifacts rather than
the built ones: it pulls both images, runs the server image's own healthcheck,
downloads the `linux_amd64` archives back from the release, and asserts every
binary reports the tag's version. A red run names the artifact that failed.

Images carry `vX.Y.Z`, `vX.Y`, `vX` and (for non-prereleases) `latest`, so pinning
`vX` follows a major line. The release body carries the rollback command for both
install shapes and, computed from the diff against the previous tag, whether the
release adds a SQLite migration.

Forks without a `DOCKERHUB_TOKEN` secret still release: the Docker Hub login is
skipped and the `docker.io` image names are dropped from `.goreleaser.yaml`, so
the images go to `ghcr.io` alone. `release-tag-guard.sh`,
`release-migration-note.sh` and `release-verify-published.sh` under
`.github/scripts` each have a `.test.sh` that CI runs on every pull request.

## License

Apache-2.0. See [LICENSE](LICENSE).
