-- name: CreateAPIToken :execlastid
INSERT INTO api_tokens (name, token_hash, created_at, expires_at) VALUES (?, ?, ?, ?);

-- name: ListAPITokens :many
SELECT * FROM api_tokens ORDER BY id DESC;

-- name: GetAPITokenByHash :one
SELECT * FROM api_tokens WHERE token_hash = ?;

-- name: TouchAPIToken :exec
UPDATE api_tokens SET last_used_at = ? WHERE id = ?;

-- name: DeleteAPIToken :exec
DELETE FROM api_tokens WHERE id = ?;
