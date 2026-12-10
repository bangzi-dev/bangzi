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

-- name: ListIncidentsInWindow :many
-- Every incident that overlaps [from, to); the caller clamps the durations,
-- because an incident may start before the window or still be open.
SELECT * FROM incidents
WHERE monitor_id = ? AND probe_id = ?
  AND started_at < ? AND (resolved_at IS NULL OR resolved_at > ?)
ORDER BY started_at DESC;

-- name: CountOpenIncidents :one
SELECT COUNT(*) FROM incidents WHERE resolved_at IS NULL;

-- name: RecordIncidentReminder :exec
UPDATE incidents SET reminders_sent = reminders_sent + 1, last_reminder_at = ? WHERE id = ?;

-- name: ListOpenIncidents :many
SELECT * FROM incidents WHERE resolved_at IS NULL ORDER BY started_at DESC;

-- name: ListRecentIncidents :many
SELECT * FROM incidents ORDER BY started_at DESC LIMIT ?;

-- Every incident of a page's monitors that overlaps [from, to), newest first.
-- name: ListIncidentsForMonitors :many
SELECT * FROM incidents
WHERE monitor_id IN (sqlc.slice('monitor_ids'))
  AND started_at < ? AND (resolved_at IS NULL OR resolved_at > ?)
ORDER BY started_at DESC
LIMIT ?;

-- One page of incident history, walking backwards from a cursor that is the
-- started_at of the last row already seen.
-- name: ListIncidentHistoryForMonitors :many
SELECT * FROM incidents
WHERE monitor_id IN (sqlc.slice('monitor_ids')) AND started_at < ?
ORDER BY started_at DESC
LIMIT ?;

-- name: DeleteIncidentsBefore :execrows
DELETE FROM incidents WHERE resolved_at IS NOT NULL AND resolved_at < ?;
