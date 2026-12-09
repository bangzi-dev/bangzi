-- +goose Up
-- +goose StatementBegin

-- An announcement an operator writes on a page, as opposed to the incidents a
-- failing check opens on its own. Pinned ones stay at the top.
CREATE TABLE status_page_incidents (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    status_page_id INTEGER NOT NULL REFERENCES status_pages(id) ON DELETE CASCADE,
    title          TEXT    NOT NULL,
    content        TEXT    NOT NULL DEFAULT '',
    style          TEXT    NOT NULL DEFAULT 'warning',
    pinned         INTEGER NOT NULL DEFAULT 0,
    active         INTEGER NOT NULL DEFAULT 1,
    started_at     TEXT    NOT NULL,
    ended_at       TEXT,
    created_at     TEXT    NOT NULL,
    updated_at     TEXT    NOT NULL
);
CREATE INDEX idx_status_page_incidents_page ON status_page_incidents(status_page_id, pinned DESC, started_at DESC);

-- A maintenance window: something the operator planned, so a failure inside it
-- is expected and must not page anybody.
CREATE TABLE maintenances (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    title        TEXT    NOT NULL,
    description  TEXT    NOT NULL DEFAULT '',
    strategy     TEXT    NOT NULL DEFAULT 'single',
    active       INTEGER NOT NULL DEFAULT 1,
    start_at     TEXT    NOT NULL DEFAULT '',
    end_at       TEXT    NOT NULL DEFAULT '',
    timezone     TEXT    NOT NULL DEFAULT 'UTC',
    recurrence   TEXT    NOT NULL DEFAULT '',
    weekdays     TEXT    NOT NULL DEFAULT '[]',
    day_of_month INTEGER NOT NULL DEFAULT 0,
    window_start TEXT    NOT NULL DEFAULT '',
    window_end   TEXT    NOT NULL DEFAULT '',
    created_at   TEXT    NOT NULL,
    updated_at   TEXT    NOT NULL
);

CREATE TABLE maintenance_monitors (
    maintenance_id INTEGER NOT NULL REFERENCES maintenances(id) ON DELETE CASCADE,
    monitor_id     INTEGER NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    PRIMARY KEY (maintenance_id, monitor_id)
);

CREATE TABLE maintenance_status_pages (
    maintenance_id INTEGER NOT NULL REFERENCES maintenances(id) ON DELETE CASCADE,
    status_page_id INTEGER NOT NULL REFERENCES status_pages(id) ON DELETE CASCADE,
    PRIMARY KEY (maintenance_id, status_page_id)
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE maintenance_status_pages;
DROP TABLE maintenance_monitors;
DROP TABLE maintenances;
DROP TABLE status_page_incidents;
-- +goose StatementEnd
