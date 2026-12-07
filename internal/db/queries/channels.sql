-- name: CreateChannel :execlastid
INSERT INTO notification_channels (name, type, plugin_id, config_json, enabled, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetChannel :one
SELECT * FROM notification_channels WHERE id = ?;

-- name: ListChannels :many
SELECT * FROM notification_channels ORDER BY id;

-- name: ListEnabledChannels :many
SELECT * FROM notification_channels WHERE enabled = 1 ORDER BY id;

-- name: UpdateChannel :exec
UPDATE notification_channels SET
    name = ?, type = ?, plugin_id = ?, config_json = ?, enabled = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteChannel :exec
DELETE FROM notification_channels WHERE id = ?;

-- name: CountChannels :one
SELECT COUNT(*) FROM notification_channels;
