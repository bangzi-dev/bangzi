-- name: ListConfigSecrets :many
SELECT key, ciphertext FROM config_secrets
WHERE owner_type = ? AND owner_id = ?
ORDER BY key;

-- name: ListConfigSecretKeys :many
SELECT key FROM config_secrets
WHERE owner_type = ? AND owner_id = ?
ORDER BY key;

-- name: UpsertConfigSecret :exec
INSERT INTO config_secrets (owner_type, owner_id, key, ciphertext, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (owner_type, owner_id, key) DO UPDATE SET
    ciphertext = excluded.ciphertext,
    updated_at = excluded.updated_at;

-- name: DeleteConfigSecret :exec
DELETE FROM config_secrets
WHERE owner_type = ? AND owner_id = ? AND key = ?;

-- name: DeleteConfigSecretsForOwner :exec
DELETE FROM config_secrets
WHERE owner_type = ? AND owner_id = ?;
