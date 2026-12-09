-- name: CreateMaintenance :execlastid
INSERT INTO maintenances (
    title, description, strategy, active, start_at, end_at, timezone,
    recurrence, weekdays, day_of_month, window_start, window_end, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetMaintenance :one
SELECT * FROM maintenances WHERE id = ?;

-- name: ListMaintenances :many
SELECT * FROM maintenances ORDER BY id DESC;

-- name: UpdateMaintenance :exec
UPDATE maintenances SET
    title = ?, description = ?, strategy = ?, active = ?, start_at = ?, end_at = ?, timezone = ?,
    recurrence = ?, weekdays = ?, day_of_month = ?, window_start = ?, window_end = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteMaintenance :exec
DELETE FROM maintenances WHERE id = ?;

-- name: ListMaintenanceMonitors :many
SELECT monitor_id FROM maintenance_monitors WHERE maintenance_id = ? ORDER BY monitor_id;

-- name: ListMaintenanceMonitorLinks :many
SELECT maintenance_id, monitor_id FROM maintenance_monitors;

-- name: CreateMaintenanceMonitor :exec
INSERT INTO maintenance_monitors (maintenance_id, monitor_id) VALUES (?, ?);

-- name: DeleteMaintenanceMonitors :exec
DELETE FROM maintenance_monitors WHERE maintenance_id = ?;

-- name: ListMaintenanceStatusPages :many
SELECT status_page_id FROM maintenance_status_pages WHERE maintenance_id = ? ORDER BY status_page_id;

-- name: ListMaintenanceStatusPageLinks :many
SELECT maintenance_id, status_page_id FROM maintenance_status_pages;

-- name: CreateMaintenanceStatusPage :exec
INSERT INTO maintenance_status_pages (maintenance_id, status_page_id) VALUES (?, ?);

-- name: DeleteMaintenanceStatusPages :exec
DELETE FROM maintenance_status_pages WHERE maintenance_id = ?;
