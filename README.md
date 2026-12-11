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

Bangzi is a self-hosted uptime monitor in a single static Go binary — no runtime,
no sidecar database. Checks, incidents, alerts, status pages and probes are all
in that file; new channels, check types and themes arrive as sandboxed
JavaScript plugins from the web UI. Named after the night watchman's clapper,
which told the time and raised the alarm.

**At a glance:** one binary · ≈11 MiB · checks from 10 s · status pages without
JavaScript → [Quick start](#docker-compose-recommended)

<p align="center">
  <img src="assets/screenshots/dashboard.webp" alt="Bangzi overview: every monitor operational, 100% availability over 24 hours" width="920" />
</p>

<table>
  <tr>
    <td width="50%">
      <img src="assets/screenshots/status-page.webp" alt="Public status page: groups of monitors with 30-day uptime bars" width="100%" />
      <p align="center"><em>Public status page, rendered on the server</em></p>
    </td>
    <td width="50%">
      <img src="assets/screenshots/monitor-detail.webp" alt="Monitor detail: response-time history and availability table" width="100%" />
      <p align="center"><em>Monitor detail with response-time history</em></p>
    </td>
  </tr>
</table>

## What it does

| Capability | Highlights |
|---|---|
| **Checks** | HTTP(S) assertions, TLS expiry, TCP, ping, DNS, push heartbeats · 10 s minimum, faster when down |
| **Alerting** | Retry threshold, incident tracking, recovery alerts, storm throttling |
| **Notifications** | Built-in templated webhook; signed or multi-step channels as plugins |
| **Plugins** | npm-installed from the web UI · extend with custom checks, notification channels and status-page themes · sha512-verified · trial-run · rollback |
| **Sandbox** | Own worker per plugin · no `require`, no filesystem · egress to declared hosts only |
| **Status pages** | Unlimited, own domains · server-rendered, works with JavaScript off · passwords, maintenance, RSS, badge |
| **Locations** | Local + your own probes · per-location availability · offline probe ≠ outage |

## Against Uptime Kuma

Bangzi is not a clone of Uptime Kuma — the differences are structural:

| | Bangzi | Uptime Kuma |
|---|---|---|
| Host runtime | none — one static Go binary | Node.js ≥ 20.4, and Git, npm, pm2 from source |
| Image you pull | ≈11 MiB | ≈149 MiB |
| Minimum check interval | 10 s | 20 s |
| A notification channel it lacks | install a plugin from the web UI | a pull request upstream |
| A check type or theme it lacks | a sandboxed JS plugin, npm-installed, integrity-checked | a source file and a rebuild |
| Status page | server-rendered (works with JavaScript off); several pages, each with its own slug, password and domain | a Vue SPA; one page per install is the norm |
| Status page history | daily bars for up to a year, or the last 100 checks | the last 100 checks |
| Status page access | per-page password, publish switch and noindex that are enforced | public only |
| Multiple locations | your own probe per site, per-location availability | Globalping's public nodes |

Image sizes are compressed layers for one architecture (`latest` tag).

Deliberately narrow — one administrator, no built-in TLS, no multi-tenancy — so the effort goes into the plugin boundary.

## Running it

Three ways to run Bangzi: with Docker Compose (recommended), as a single
Docker container, or as a standalone binary with no Docker at all. All three
end at <http://localhost:8080>, where you create the administrator account on
first visit.

### Docker Compose (recommended)

Using the repo's [`docker-compose.yml`](docker-compose.yml):

```sh
mkdir -p data && chown -R 65532:65532 data
docker compose up -d
```

Bangzi is now running at <http://localhost:8080>.

> [!NOTE]
> Keep `data` on a local disk: everything Bangzi persists — the SQLite
> database, installed plugins and themes — lives there, and backing up is a
> file copy.

### Docker

```sh
docker run -d --restart=unless-stopped --name bangzi -p 8080:8080 \
  -v ./data:/data ghcr.io/bangzi-dev/bangzi:latest
```

Bangzi is now running at <http://localhost:8080>. To bind it to this machine
only instead of every interface, publish just the loopback port:
`-p 127.0.0.1:8080:8080`.

Both images are also published to Docker Hub under the same tags —
`docker.io/bangzidev/bangzi` and `docker.io/bangzidev/bangzi-probe` — so swap
the registry name if ghcr.io is hard to reach. Tags are `latest` plus
`vX` / `vX.Y` / `vX.Y.Z` per release, and each one is a manifest covering
linux/amd64 and linux/arm64.

### Manual install (no Docker)

Download the `bangzi` archive for your platform from the
[releases page](https://github.com/bangzi-dev/bangzi/releases) — linux,
darwin and windows builds for amd64 and arm64, with `bangzi-probe` alongside —
unpack it, and run the server with a data directory:

```sh
mkdir -p data
BANGZI_DATA_DIR=./data ./bangzi
```

Bangzi is now running at <http://localhost:8080>.

To build from a clone instead, you need Bun only to produce the web UI that
the binary embeds:

```sh
git clone https://github.com/bangzi-dev/bangzi.git
cd bangzi/web && bun install && cd ..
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

### Upgrading

An upgrade replaces the image or binary and restarts the server; the data
directory is not touched, and any SQLite migration the new release carries is
applied automatically on its first start — there is no migration step to run
by hand. The [release notes](https://github.com/bangzi-dev/bangzi/releases)
say whether a release adds a migration and name the previous tag; this
section is the stable procedure those notes refer back to.

Before upgrading, note the current version (`bangzi version`, or
`GET /api/v1/version` as described under [Version](#version)) and back up
the data directory with the server stopped. A stopped copy is the simplest
rollback point, and unlike a backup archive downloaded from the UI it
includes `secret.key` — an archive restored without the same key comes back
with its plugin secrets `unreadable` (see [Secrets](#secrets)). Keep the
previous binary or image until the new version checks out.

With Docker Compose, pull and recreate:

```sh
docker compose pull
docker compose up -d
```

The repo's compose file pins `latest`, so that pair is all it takes; if yours
pins a specific tag, change the image tag to the release you want first.

With a single container, pull the new tag and recreate the container with
the same command you first ran it with, only the tag changed:

```sh
docker pull ghcr.io/bangzi-dev/bangzi:vX.Y.Z
docker rm -f bangzi
docker run -d --restart=unless-stopped --name bangzi -p 8080:8080 \
  -v ./data:/data ghcr.io/bangzi-dev/bangzi:vX.Y.Z
```

Repeat any other flags your original `docker run` carried (for example a
loopback-only `-p 127.0.0.1:8080:8080`). On Docker Hub the same tags live
under `docker.io/bangzidev/bangzi`.

Without Docker, stop the server, set the previous `bangzi` file aside, unpack
the new release archive in its place, and start it again with the same
`BANGZI_DATA_DIR` — through your service manager, if that is how it is
running. Either way, confirm the new version is the one answering:

```sh
curl -s http://localhost:8080/api/v1/version
```

Upgrade the server before the probes. The server accepts the previous probe
protocol generation, so registered probes keep reporting while you roll the
new `bangzi-probe` — from the same release archive, or the `bangzi-probe`
image — out to each location. The exception is a probe whose handshake is
answered `426 Upgrade Required`: that probe must be upgraded before the
server will serve it again.

**Rolling back.** A container deployment goes back by restarting with the
previous tag, which the release notes name; a binary deployment by putting
the previous `bangzi` (and `bangzi-probe`) files back and restarting. One
condition decides whether the data directory can stay as it is: if the
release you are leaving carries a SQLite migration, an older binary opening
the migrated database is not verified to work, so restore the pre-upgrade
backup first and start the old version against that. With no new migration,
the old version can keep using the same data directory.

## Plugins

Official plugins live in [bangzi-dev/plugins](https://github.com/bangzi-dev/plugins):
notifiers (Bark, Telegram, Resend, DingTalk, Feishu, WeCom, ServerChan), check
plugins (MySQL, PostgreSQL, Redis, MongoDB) and status page themes. Install
them from **Plugins** in the web UI; the host pulls the npm artifact, verifies
its sha512 integrity, shows the declared permissions and trial-runs the plugin
before it is enabled.

Many notification plugins are a webhook template away: point the built-in
webhook channel at your chat platform's endpoint and render the body with
`{{placeholder}}`.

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
`unreadable`. Writing follows one rule set:

- empty field: keep the stored value
- `null`: clear it
- a new value: replace it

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
- Source (`dev`) builds omit commit, date and tag. The response sends
  `Cache-Control: no-store`, so a CDN cannot serve a stale version after an upgrade.

### Update notices

Settings has a **Check for new releases** switch, off by default — the one
place a self-hosted instance talks to the internet. When on, the server asks
`api.github.com` for the newest release (cached 20 minutes); a failed call never
fails the request. With the switch off, no outbound request is made.

When the check is on and a newer release exists, the version badge turns amber
and its panel lists the release, links the notes and offers the upgrade command
(`docker pull ghcr.io/bangzi-dev/bangzi:vX.Y.Z`) with a copy button. That
command is only the middle step, and only for a container deployment: what to
do after pulling — recreating the container, restarting a binary, rolling
probes — is spelled out under [Upgrading](#upgrading). It is a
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
- `last_used_at` updates at most once a minute per token.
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
`401`.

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

### Local development login

Each worktree has its own database. For local work, `make run` / `make run-bg`
set a fixed development password (`bangzi-dev`) on the `admin` account at every
start, so `make market-index` and `make market-failures` need no arguments
against a `make`-started server.

For no password at all, `make run-bg DEV_AUTOLOGIN=1` serves every request as
the development account: the browser opens straight into the dashboard and
**Sign out** does nothing.

Both stay on the local network: the host refuses to start with either unless
`BANGZI_HTTP_ADDR` is a loopback address or this machine's private-LAN address
(e.g. `192.168.1.10:8080`), and wildcard or public binds are refused. Anyone
who can reach that address is an administrator — keep it to trusted networks. To
bind a reachable address without it, use `make run ADDR=0.0.0.0:8080
DEV_PASSWORD=` and the setup screen stays in charge.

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
