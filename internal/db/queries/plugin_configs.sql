-- name: SetPluginConfig :exec
INSERT INTO plugin_configs (plugin_id, key, value) VALUES (?, ?, ?)
ON CONFLICT (plugin_id, key) DO UPDATE SET value = excluded.value;

-- name: GetPluginConfig :one
SELECT value FROM plugin_configs WHERE plugin_id = ? AND key = ?;

-- name: ListPluginConfigs :many
SELECT key, value FROM plugin_configs WHERE plugin_id = ? ORDER BY key;

-- name: DeletePluginConfigs :exec
DELETE FROM plugin_configs WHERE plugin_id = ?;

-- name: DeletePluginConfig :exec
DELETE FROM plugin_configs WHERE plugin_id = ? AND key = ?;
