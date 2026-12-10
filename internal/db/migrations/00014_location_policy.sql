-- +goose Up
-- +goose StatementBegin

-- How a monitor's locations are combined into one verdict. "any" is the old
-- behaviour, where every location speaks for itself.
ALTER TABLE monitors ADD COLUMN probe_policy TEXT NOT NULL DEFAULT 'any';

-- The aggregate verdict, remembered so a policy can tell a change from a
-- repetition. Per-probe state and per-probe incidents are untouched: the page
-- still shows which location saw what.
CREATE TABLE monitor_verdicts (
    monitor_id  INTEGER PRIMARY KEY REFERENCES monitors(id) ON DELETE CASCADE,
    status      TEXT NOT NULL,
    since       TEXT NOT NULL,
    down_probes TEXT NOT NULL DEFAULT '[]',
    updated_at  TEXT NOT NULL
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE monitor_verdicts;
ALTER TABLE monitors DROP COLUMN probe_policy;

-- +goose StatementEnd
