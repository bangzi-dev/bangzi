-- +goose Up
-- +goose StatementBegin

-- Daily availability rolled up from check_results before retention deletes
-- them, so a year of history survives a ninety-day window. The totals
-- accumulate rather than replace: a result that reaches the host late for a
-- day that was already rolled up is added on the next sweep, which is what
-- lets a backfilling probe stay correct.
CREATE TABLE daily_uptime (
    monitor_id     INTEGER NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    probe_id       TEXT    NOT NULL,
    day            TEXT    NOT NULL,
    total          INTEGER NOT NULL,
    ok_count       INTEGER NOT NULL,
    avg_latency_ms REAL,
    PRIMARY KEY (monitor_id, probe_id, day)
);
CREATE INDEX idx_daily_uptime_day ON daily_uptime(day);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX idx_daily_uptime_day;
DROP TABLE daily_uptime;

-- +goose StatementEnd