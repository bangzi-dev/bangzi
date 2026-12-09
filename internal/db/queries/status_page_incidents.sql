-- name: CreatePageIncident :execlastid
INSERT INTO status_page_incidents (status_page_id, title, content, style, pinned, active, started_at, ended_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetPageIncident :one
SELECT * FROM status_page_incidents WHERE id = ?;

-- name: ListPageIncidents :many
SELECT * FROM status_page_incidents
WHERE status_page_id = ?
ORDER BY pinned DESC, started_at DESC;

-- name: ListEndedPageIncidentsBefore :many
SELECT * FROM status_page_incidents
WHERE status_page_id = ? AND ended_at IS NOT NULL AND started_at < ?
ORDER BY started_at DESC
LIMIT ?;

-- name: UpdatePageIncident :exec
UPDATE status_page_incidents SET
    title = ?, content = ?, style = ?, pinned = ?, active = ?, started_at = ?, ended_at = ?, updated_at = ?
WHERE id = ?;

-- name: DeletePageIncident :exec
DELETE FROM status_page_incidents WHERE id = ?;
