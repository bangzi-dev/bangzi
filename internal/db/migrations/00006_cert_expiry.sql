-- +goose Up
-- +goose StatementBegin

-- When the certificate of an HTTPS target expires, recorded with the check that
-- saw it. NULL for a check that never reached TLS.
ALTER TABLE check_results ADD COLUMN cert_not_after TEXT;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE check_results DROP COLUMN cert_not_after;

-- +goose StatementEnd
