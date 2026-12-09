-- name: UpsertMonitorState :exec
INSERT INTO monitor_state (
    monitor_id, probe_id, status, consecutive_failures,
    last_check_at, last_latency_ms, last_message, up_since, cert_warned_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (monitor_id, probe_id) DO UPDATE SET
    status = excluded.status,
    consecutive_failures = excluded.consecutive_failures,
    last_check_at = excluded.last_check_at,
    last_latency_ms = excluded.last_latency_ms,
    last_message = excluded.last_message,
    up_since = excluded.up_since,
    cert_warned_at = excluded.cert_warned_at;

-- name: GetMonitorState :one
SELECT * FROM monitor_state WHERE monitor_id = ? AND probe_id = ?;

-- name: ListMonitorStates :many
SELECT * FROM monitor_state ORDER BY monitor_id, probe_id;

-- name: ListMonitorStatesForMonitors :many
SELECT * FROM monitor_state WHERE monitor_id IN (sqlc.slice('monitor_ids')) ORDER BY monitor_id, probe_id;

-- name: ListMonitorStatesForMonitor :many
SELECT * FROM monitor_state WHERE monitor_id = ? ORDER BY probe_id;