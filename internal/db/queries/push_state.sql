-- name: UpsertPushState :exec
INSERT INTO push_state (monitor_id, last_ping_at, last_ping_source)
VALUES (?, ?, ?)
ON CONFLICT (monitor_id) DO UPDATE SET
    last_ping_at = excluded.last_ping_at,
    last_ping_source = excluded.last_ping_source;

-- name: GetPushState :one
SELECT * FROM push_state WHERE monitor_id = ?;

-- name: DeletePushState :exec
DELETE FROM push_state WHERE monitor_id = ?;
