# API tokens

The REST API under `/api/v1` accepts a bearer token as well as the console's
session cookie, so a deploy script does not have to log in and hold a
session:

```sh
curl -H "Authorization: Bearer $BANGZI_TOKEN" https://monitor.example.com/api/v1/monitors
```

A token is **administrator-equivalent**: it can do everything the console
can, including creating and revoking other tokens. Treat it like an admin
password — see [Security model](#security-model) below.

## Creating a token

In the console, go to **Settings → API tokens**, name the token after the
integration that will use it (required, at most 64 bytes), and copy the
secret when it is shown. The secret is displayed exactly once; it cannot be
retrieved afterwards. If it is lost, revoke the token and create a new one.

Tokens can also be managed from the API itself, using a session cookie or
an existing token:

```sh
curl -X POST -H "Authorization: Bearer $BANGZI_TOKEN" \
  -d '{"name":"deploy"}' https://monitor.example.com/api/v1/tokens

# Optional expiry (RFC 3339, in the future):
curl -X POST -H "Authorization: Bearer $BANGZI_TOKEN" \
  -d '{"name":"ci-temporary","expiresAt":"2027-01-01T00:00:00Z"}' \
  https://monitor.example.com/api/v1/tokens
```

A successful creation answers `201` with the secret and the token's
metadata, e.g.:

```json
{
  "token": "<secret, shown once>",
  "apiToken": {
    "id": 1,
    "name": "deploy",
    "createdAt": "2026-12-11T00:00:00Z",
    "expiresAt": "2027-01-01T00:00:00Z"
  }
}
```

(`lastUsedAt` appears once the token has been used.) The first token on an
instance is created in the console; the API routes below require a session
or an existing token.

## Managing tokens

| Endpoint | Purpose |
| --- | --- |
| `GET /api/v1/tokens` | List tokens (metadata only, never secrets) |
| `POST /api/v1/tokens` | Create a token; `name` required, `expiresAt` optional |
| `DELETE /api/v1/tokens/{id}` | Revoke a token (204) |

## Using a token

Send it as `Authorization: Bearer <token>`. It authenticates every
authenticated `/api/v1` route, and — when Prometheus metrics are enabled —
`GET /metrics` (see [Metrics](metrics.md)).

API tokens are a distinct credential from the others Bangzi uses: they do
not authenticate probe endpoints (each probe has its own token) or
push-monitor heartbeats (keyed by the per-monitor secret in the
`/push/<token>` path).

## Security model

- **Administrator-equivalent.** A leaked token is a leaked admin account.
  Keep it out of browsers, frontend code, source control, and logs. On the
  server side, keep it in a secret manager or an environment variable.
- **One token per integration**, with a descriptive name, so a token can be
  revoked without breaking unrelated automation. Prefer setting an expiry
  for temporary automation, and revoke tokens you no longer use — check
  `lastUsedAt` in the token list before deleting one you do not recognise.
- **Only a SHA-256 hash is stored.** The database never contains a usable
  token, but a leaked token itself must still be revoked immediately.
- **HTTPS only.** A bearer token is a credential sent on every request;
  serve Bangzi over TLS (see
  [Serving Bangzi behind a reverse proxy](reverse-proxy.md)).
- `last_used_at` is recorded at most once a minute per token, which is
  enough to audit roughly when a token was last active without turning
  every request into a database write.

## Behaviour notes

- A missing or malformed `Authorization` header is ignored rather than
  rejected: the request is handled as a browser (session) request, which is
  what keeps the console working.
- A well-formed but unknown, expired, or revoked token is likewise simply
  not authenticated; protected routes then answer `401` unless the request
  also carries a session. Expiry is checked on every request, and revocation
  takes effect immediately.
