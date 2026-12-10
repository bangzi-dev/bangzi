-- +goose Up
-- +goose StatementBegin

-- The outcome of a notification, recorded once when it finally succeeds or is
-- given up on. No payload, no headers and no configuration: those carry tokens.
CREATE TABLE notification_deliveries (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    channel_id INTEGER NOT NULL REFERENCES notification_channels(id) ON DELETE CASCADE,
    monitor_id INTEGER NOT NULL DEFAULT 0,
    event_type TEXT    NOT NULL,
    at         TEXT    NOT NULL,
    attempts   INTEGER NOT NULL,
    ok         INTEGER NOT NULL,
    error      TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX idx_notification_deliveries_channel ON notification_deliveries(channel_id, id DESC);
CREATE INDEX idx_notification_deliveries_at ON notification_deliveries(at);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE notification_deliveries;

-- +goose StatementEnd
