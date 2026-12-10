-- name: CreateMonitor :execlastid
INSERT INTO monitors (
    name, kind, plugin_id, target, config_json,
    interval_sec, timeout_sec, retries, retry_interval_sec, remind_after_min,
    probe_policy, channel_ids, probe_ids, tags, enabled, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetMonitor :one
SELECT * FROM monitors WHERE id = ?;

-- name: ListMonitors :many
SELECT * FROM monitors ORDER BY id;

-- name: ListMonitorsForIDs :many
SELECT * FROM monitors WHERE id IN (sqlc.slice('monitor_ids')) ORDER BY id;

-- name: ListEnabledMonitors :many
SELECT * FROM monitors WHERE enabled = 1 ORDER BY id;

-- name: UpdateMonitor :exec
UPDATE monitors SET
    name = ?, kind = ?, plugin_id = ?, target = ?, config_json = ?,
    interval_sec = ?, timeout_sec = ?, retries = ?, retry_interval_sec = ?,
    remind_after_min = ?, probe_policy = ?, channel_ids = ?, probe_ids = ?, tags = ?, enabled = ?, updated_at = ?
WHERE id = ?;

-- name: SetMonitorEnabled :exec
UPDATE monitors SET enabled = ?, updated_at = ? WHERE id = ?;

-- name: DeleteMonitor :exec
DELETE FROM monitors WHERE id = ?;

-- name: CountMonitors :one
SELECT COUNT(*) FROM monitors;

-- name: GetPushMonitorByToken :one
SELECT * FROM monitors WHERE kind = 'push' AND target = ?;
