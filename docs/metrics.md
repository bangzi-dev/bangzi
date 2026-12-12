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
| `bangzi_go_heap_alloc_bytes` | — | Go heap holding live objects, in bytes |
| `bangzi_go_heap_sys_bytes` | — | Bytes obtained from the OS for the heap, in bytes |
| `bangzi_go_heap_idle_bytes` | — | Idle heap spans not yet returned to the OS, in bytes |

The three `bangzi_go_*` series describe the server process itself: `alloc` is the live working set, while `sys` minus `alloc` is what the runtime retains between GC cycles — the gap to watch when tuning `BANGZI_MEMORY_LIMIT_MB`.

`monitor` is the display name, so renaming a monitor starts a new series.

Authentication uses an [API token](api-tokens.md).
