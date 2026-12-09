-- +goose Up
-- +goose StatementBegin

-- When the host last told anyone that this monitor's certificate is about to
-- expire. The warning is a standing condition, not an event, so it is repeated
-- at most once a day instead of on every check.
ALTER TABLE monitor_state ADD COLUMN cert_warned_at TEXT;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE monitor_state DROP COLUMN cert_warned_at;

-- +goose StatementEnd