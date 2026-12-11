# Metrics

Prometheus exposition from a Bangzi instance: how to enable it, how to authenticate, and the available series.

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

Authentication uses an [API token](api-tokens.md).
