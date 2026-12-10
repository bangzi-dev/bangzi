-- name: GetMonitorVerdict :one
SELECT * FROM monitor_verdicts WHERE monitor_id = ?;

-- name: UpsertMonitorVerdict :exec
INSERT INTO monitor_verdicts (monitor_id, status, since, down_probes, updated_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (monitor_id) DO UPDATE SET
    status = excluded.status,
    since = excluded.since,
    down_probes = excluded.down_probes,
    updated_at = excluded.updated_at;
