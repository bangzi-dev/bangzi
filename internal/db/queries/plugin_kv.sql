-- name: KVSet :exec
INSERT INTO plugin_kv (plugin_id, key, value) VALUES (?, ?, ?)
ON CONFLICT (plugin_id, key) DO UPDATE SET value = excluded.value;

-- name: KVGet :one
SELECT value FROM plugin_kv WHERE plugin_id = ? AND key = ?;

-- name: KVDel :exec
DELETE FROM plugin_kv WHERE plugin_id = ? AND key = ?;

-- name: KVList :many
SELECT key, value FROM plugin_kv WHERE plugin_id = ? ORDER BY key;

-- name: KVDeleteAll :exec
DELETE FROM plugin_kv WHERE plugin_id = ?;
