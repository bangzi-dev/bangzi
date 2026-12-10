-- +goose Up
-- +goose StatementBegin

-- How often an operator wants to be reminded that a monitor is still down. Zero
-- keeps the old behaviour: one message when the state changes.
ALTER TABLE monitors ADD COLUMN remind_after_min INTEGER NOT NULL DEFAULT 0;

-- The reminder schedule is driven from the open incident, so a restart does not
-- lose it: when the last reminder went out and how many the incident has had.
ALTER TABLE incidents ADD COLUMN reminders_sent INTEGER NOT NULL DEFAULT 0;
ALTER TABLE incidents ADD COLUMN last_reminder_at TEXT;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE incidents DROP COLUMN last_reminder_at;
ALTER TABLE incidents DROP COLUMN reminders_sent;
ALTER TABLE monitors DROP COLUMN remind_after_min;

-- +goose StatementEnd
