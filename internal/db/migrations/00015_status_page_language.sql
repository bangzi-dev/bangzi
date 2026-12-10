-- +goose Up
-- +goose StatementBegin

-- The language the public page renders in. "auto" negotiates from the visitor's
-- Accept-Language header; anything else pins the page.
ALTER TABLE status_pages ADD COLUMN language TEXT NOT NULL DEFAULT 'auto';

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE status_pages DROP COLUMN language;

-- +goose StatementEnd
