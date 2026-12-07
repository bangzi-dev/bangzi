-- name: CreateIncident :execlastid
INSERT INTO incidents (monitor_id, probe_id, started_at, consecutive_failures, last_error)
VALUES (?, ?, ?, ?, ?);

-- name: GetOpenIncident :one
SELECT * FROM incidents
WHERE monitor_id = ? AND probe_id = ? AND resolved_at IS NULL
ORDER BY id DESC
LIMIT 1;

-- name: UpdateIncidentFailures :exec
UPDATE incidents SET consecutive_failures = ?, last_error = ? WHERE id = ?;

-- name: ResolveIncident :exec
UPDATE incidents SET resolved_at = ? WHERE id = ?;

-- name: ListIncidents :many
SELECT * FROM incidents
WHERE monitor_id = ?
ORDER BY started_at DESC
LIMIT ?;

-- name: ListOpenIncidents :many
SELECT * FROM incidents WHERE resolved_at IS NULL ORDER BY started_at DESC;

-- name: ListRecentIncidents :many
SELECT * FROM incidents ORDER BY started_at DESC LIMIT ?;

-- name: DeleteIncidentsBefore :execrows
DELETE FROM incidents WHERE resolved_at IS NOT NULL AND resolved_at < ?;
