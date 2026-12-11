# Serving Bangzi behind a reverse proxy

Bangzi deliberately ships without built-in TLS. Terminate HTTPS at a
reverse proxy in front of it, and set `BANGZI_COOKIE_SECURE: "true"` in the
app's environment so session cookies are marked `Secure`.

This page lists what any proxy in front of Bangzi must do, and gives
copy-paste examples for Caddy and nginx. Examples use
`monitor.example.com` as the public name and the default `:8080` listen
address.

## Requirements

### Forward the client address and scheme

- `Host` — used for absolute URLs, e.g. in status-page RSS feeds.
- `X-Forwarded-For` — the first hop is recorded as the client IP, e.g. the
  source address stored with push-monitor pings.
- `X-Forwarded-Proto` — used to build absolute `https://` URLs.

Because the app trusts `X-Forwarded-For`, it must only be reachable through
your proxy: share a container network with it, or publish its port on
loopback only (see below). Never expose it directly while a proxy in front
sets these headers.

### Do not buffer or cache the probe stream

Remote probes hold a server-sent-event stream open at
`GET /api/v1/probe/stream` (`Content-Type: text/event-stream`,
`Cache-Control: no-cache`, with a 20-second comment heartbeat). The proxy
must flush events immediately and must not apply response buffering, shared
caching, or short idle timeouts to this path. A probe whose stream breaks
falls back to polling, but a buffering proxy silently delays configuration
pushes until its buffer fills.

### Let the app's cache headers stand

- Files under `/assets/` have content-hashed names and are sent with
  `Cache-Control: public, max-age=31536000, immutable`.
- The entry document (`/` and `/index.html`) and client-side routes are
  sent with `Cache-Control: no-cache`, so a new release is picked up
  immediately.
- Authenticated API responses must never be served from a shared cache.

Do not add your own caching for `/`, `/index.html`, or `/api/*` in the
proxy. If a CDN sits in front, cache `/assets/*` only, and respect the
headers above.

In particular, the hashed files under `/assets/` need no proxy `header`
rules: the app has sent their `immutable` header itself since v0.0.4.
Proxy header directives (Caddy's `header`, nginx's `add_header`) append
to the app's headers rather than replacing them, so setting
`Cache-Control` at the proxy leaves a duplicated header line. Let the
app's headers be the only ones.

### DNS before TLS

ACME proxies such as Caddy can only obtain a certificate once the public
name resolves to the host (A/AAAA). Enabling the site first does not break
anything, but the issuer reports NXDOMAIN and retries with a backoff that
grows to minutes. Add the DNS record, let it propagate, then enable or
reload the site.

### Keep the proxy current

Use a current Caddy 2.x release. Older releases (2.8.x) could fail to
download Let's Encrypt certificate chains (HTTP 404, "Certificate not
found") and never obtain a certificate, even though domain validation
succeeded.

## Reaching the app over a private path

If the proxy runs in a container, put both on an external Docker network
and publish no app port at all:

```yaml
services:
  bangzi:
    image: ghcr.io/bangzi-dev/bangzi:vX.Y.Z # pin a release in production
    restart: unless-stopped
    environment:
      BANGZI_DATA_DIR: /data
      BANGZI_HTTP_ADDR: ":8080"
      BANGZI_COOKIE_SECURE: "true"
    volumes:
      - ./data:/data
    networks:
      - proxy
networks:
  proxy:
    external: true
    name: <the network your proxy stack created>
```

If the proxy runs on the host, publish the loopback port only
(`-p 127.0.0.1:8080:8080`, or `"127.0.0.1:8080:8080"` in Compose) and point
the proxy at `127.0.0.1:8080`.

## Caddy example

Caddy sets `X-Forwarded-For` and `X-Forwarded-Proto`, streams SSE without
buffering, and obtains certificates automatically once DNS resolves, so the
default `reverse_proxy` covers those. Add `encode` for the responses the
app does not compress itself (status pages, API JSON); the app already
gzips its static assets, and Caddy will not compress those a second time:

```caddy
monitor.example.com {
	encode gzip zstd

	reverse_proxy bangzi:8080
}
```

A standalone copy is in
[`examples/reverse-proxy/Caddyfile`](../examples/reverse-proxy/Caddyfile).

With the loopback topology, use `reverse_proxy 127.0.0.1:8080` instead.

## nginx example

```nginx
server {
    listen 443 ssl http2;
    server_name monitor.example.com;

    ssl_certificate     /etc/letsencrypt/live/monitor.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/monitor.example.com/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    # Probe configuration stream (SSE): never buffer or cache it, and allow
    # it to stay open far longer than a normal request.
    location /api/v1/probe/stream {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 1h;
    }
}
```

A standalone copy is in
[`examples/reverse-proxy/nginx-site.conf`](../examples/reverse-proxy/nginx-site.conf).

## Verifying

```sh
curl -s https://monitor.example.com/api/v1/version
curl -sI https://monitor.example.com/ | grep -i cache-control   # no-cache
curl -sI https://monitor.example.com/assets/<hashed-file>.js | grep -i cache-control
# public, max-age=31536000, immutable
```

Then open the site and create the administrator account on first visit,
before sharing the URL.
