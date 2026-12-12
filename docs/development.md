# Development

Working on Bangzi itself: building, running locally, and the `make` targets. For running a released build, see *Running it* in the README.

```sh
cd web && bun install   # once
make check              # the fast loop over every check
make run-bg             # http://127.0.0.1:8080
```

## Local development login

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
| `probe` | `make probe` runs `web` and `embed`, then `go build -o bangzi-probe ./cmd/bangzi-probe`. |
| `worker` | `make worker` builds `bangzi-worker`, the dedicated plugin worker binary. Building only `bangzi` still works: without a sibling worker binary, plugin workers fall back to the server's `plugin-worker` subcommand. |
| `check` | `make check` runs gofmt, `go vet`, the backend tests, and the web typecheck and tests. |
| `ci` | `make ci` runs what CI runs: `check` with `-race`, `go build ./...`, `build`, then the container smoke test. `make ci IMAGE=0` skips the docker step. |
| `image` | `make image` builds `bangzi:ci` and `bangzi-probe:ci` (staging `bangzi-worker` into both) and repeats CI's healthcheck against the server image. Needs access to the base image registries. |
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
