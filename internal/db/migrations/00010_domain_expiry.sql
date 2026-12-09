-- +goose Up
-- +goose StatementBegin

-- When the registration of the target's domain expires, recorded with the check
-- that saw it. NULL for a check that did not ask, and for targets with no
-- registration of their own.
ALTER TABLE check_results ADD COLUMN domain_not_after TEXT;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE check_results DROP COLUMN domain_not_after;

-- +goose StatementEnd
