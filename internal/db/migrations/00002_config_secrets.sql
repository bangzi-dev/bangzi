-- +goose Up
-- +goose StatementBegin

-- Plugin credentials live here instead of in the configuration document, so a
-- dump of monitors.config_json or notification_channels.config_json never
-- carries a secret. The owner is polymorphic, so the application deletes the
-- rows when it deletes the monitor or channel.
CREATE TABLE config_secrets (
    owner_type TEXT    NOT NULL CHECK (owner_type IN ('monitor', 'channel')),
    owner_id   INTEGER NOT NULL,
    key        TEXT    NOT NULL,
    ciphertext TEXT    NOT NULL,
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL,
    PRIMARY KEY (owner_type, owner_id, key)
);
CREATE INDEX idx_config_secrets_owner ON config_secrets(owner_type, owner_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE config_secrets;

-- +goose StatementEnd
