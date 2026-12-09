-- +goose Up
-- +goose StatementBegin

-- Named credentials for automation. Only the SHA-256 of a token is stored; the
-- plaintext exists once, in the response that created it.
CREATE TABLE api_tokens (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    name         TEXT    NOT NULL,
    token_hash   TEXT    NOT NULL UNIQUE,
    created_at   TEXT    NOT NULL,
    last_used_at TEXT,
    expires_at   TEXT
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE api_tokens;

-- +goose StatementEnd
