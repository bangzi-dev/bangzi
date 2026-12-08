-- +goose Up
-- +goose StatementBegin

-- The HTTP checker splits one request into its phases; a row without them was
-- measured by a non-HTTP kind, a plugin check or a probe that predates them.
ALTER TABLE check_results ADD COLUMN dns_ms      INTEGER;
ALTER TABLE check_results ADD COLUMN connect_ms  INTEGER;
ALTER TABLE check_results ADD COLUMN tls_ms      INTEGER;
ALTER TABLE check_results ADD COLUMN transfer_ms INTEGER;

-- When the monitor last became up at this probe. NULL while it is down, so the
-- console can show how long it has been continuously up.
ALTER TABLE monitor_state ADD COLUMN up_since TEXT;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE check_results DROP COLUMN dns_ms;
ALTER TABLE check_results DROP COLUMN connect_ms;
ALTER TABLE check_results DROP COLUMN tls_ms;
ALTER TABLE check_results DROP COLUMN transfer_ms;
ALTER TABLE monitor_state DROP COLUMN up_since;

-- +goose StatementEnd
