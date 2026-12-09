-- +goose Up
-- +goose StatementBegin

-- What the host has already told somebody about a standing condition. The key
-- is the condition, not the probe that saw it, so three locations reporting the
-- same certificate announce it once.
CREATE TABLE monitor_notices (
    monitor_id  INTEGER NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL,
    subject     TEXT    NOT NULL,
    band        INTEGER NOT NULL,
    notified_at TEXT    NOT NULL,
    PRIMARY KEY (monitor_id, kind, subject)
);

-- The per-probe watermark cannot deduplicate across locations, and the daily
-- repeat it drove is replaced by bands.
ALTER TABLE monitor_state DROP COLUMN cert_warned_at;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE monitor_state ADD COLUMN cert_warned_at TEXT;
DROP TABLE monitor_notices;

-- +goose StatementEnd
