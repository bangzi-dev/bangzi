-- name: UpsertPlugin :exec
INSERT INTO plugins (id, kind, version, source, enabled, failure_count, last_error, installed_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
    kind = excluded.kind,
    version = excluded.version,
    source = excluded.source,
    enabled = excluded.enabled,
    failure_count = excluded.failure_count,
    last_error = excluded.last_error,
    updated_at = excluded.updated_at;

-- name: GetPlugin :one
SELECT * FROM plugins WHERE id = ?;

-- name: ListPlugins :many
SELECT * FROM plugins ORDER BY id;

-- name: ListPluginsByKind :many
SELECT * FROM plugins WHERE kind = ? ORDER BY id;

-- name: SetPluginEnabled :exec
UPDATE plugins SET enabled = ?, updated_at = ? WHERE id = ?;

-- name: SetPluginStatus :exec
UPDATE plugins SET enabled = ?, failure_count = ?, last_error = ?, updated_at = ? WHERE id = ?;

-- name: DeletePlugin :exec
DELETE FROM plugins WHERE id = ?;
