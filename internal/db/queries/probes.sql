-- name: CreateProbe :exec
INSERT INTO probes (id, name, location, token_hash, version, protocol_version, enabled, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetProbe :one
SELECT * FROM probes WHERE id = ?;

-- name: ListProbes :many
SELECT * FROM probes ORDER BY name;

-- name: UpdateProbe :exec
UPDATE probes SET name = ?, location = ?, enabled = ? WHERE id = ?;

-- name: UpdateProbeHeartbeat :exec
UPDATE probes SET version = ?, protocol_version = ?, last_seen_at = ? WHERE id = ?;

-- name: DeleteProbe :exec
DELETE FROM probes WHERE id = ?;

-- name: GetProbeByTokenHash :one
SELECT * FROM probes WHERE token_hash = ?;
