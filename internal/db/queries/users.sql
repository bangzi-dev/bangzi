-- name: CreateUser :execlastid
INSERT INTO users (username, password_hash, created_at)
VALUES (?, ?, ?);

-- name: GetUserByUsername :one
SELECT id, username, password_hash, created_at
FROM users
WHERE username = ?;

-- name: GetUser :one
SELECT id, username, password_hash, created_at
FROM users
WHERE id = ?;

-- name: CountUsers :one
SELECT COUNT(*) FROM users;

-- name: UpdateUserPassword :exec
UPDATE users SET password_hash = ? WHERE id = ?;
