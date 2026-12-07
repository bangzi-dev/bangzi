-- +goose Up
-- +goose StatementBegin

CREATE TABLE users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    username      TEXT    NOT NULL UNIQUE,
    password_hash TEXT    NOT NULL,
    created_at    TEXT    NOT NULL
);

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE sessions (
    token  TEXT PRIMARY KEY,
    data   BLOB NOT NULL,
    expiry REAL NOT NULL
);
CREATE INDEX idx_sessions_expiry ON sessions(expiry);

CREATE TABLE plugins (
    id            TEXT    PRIMARY KEY,
    kind          TEXT    NOT NULL DEFAULT 'notifier',
    version       TEXT    NOT NULL,
    source        TEXT    NOT NULL DEFAULT 'local',
    enabled       INTEGER NOT NULL DEFAULT 1,
    failure_count INTEGER NOT NULL DEFAULT 0,
    last_error    TEXT    NOT NULL DEFAULT '',
    installed_at  TEXT    NOT NULL,
    updated_at    TEXT    NOT NULL
);

CREATE TABLE plugin_configs (
    plugin_id TEXT NOT NULL,
    key       TEXT NOT NULL,
    value     TEXT NOT NULL,
    PRIMARY KEY (plugin_id, key)
);

CREATE TABLE plugin_kv (
    plugin_id TEXT NOT NULL,
    key       TEXT NOT NULL,
    value     TEXT NOT NULL,
    PRIMARY KEY (plugin_id, key)
);

CREATE TABLE notification_channels (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT    NOT NULL,
    type        TEXT    NOT NULL,
    plugin_id   TEXT    NOT NULL DEFAULT '',
    config_json TEXT    NOT NULL DEFAULT '{}',
    enabled     INTEGER NOT NULL DEFAULT 1,
    created_at  TEXT    NOT NULL,
    updated_at  TEXT    NOT NULL
);

CREATE TABLE monitors (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    name               TEXT    NOT NULL,
    kind               TEXT    NOT NULL,
    plugin_id          TEXT    NOT NULL DEFAULT '',
    target             TEXT    NOT NULL,
    config_json        TEXT    NOT NULL DEFAULT '{}',
    interval_sec       INTEGER NOT NULL DEFAULT 60,
    timeout_sec        INTEGER NOT NULL DEFAULT 10,
    retries            INTEGER NOT NULL DEFAULT 3,
    retry_interval_sec INTEGER NOT NULL DEFAULT 20,
    channel_ids        TEXT    NOT NULL DEFAULT '[]',
    probe_ids          TEXT    NOT NULL DEFAULT '["local"]',
    tags               TEXT    NOT NULL DEFAULT '[]',
    enabled            INTEGER NOT NULL DEFAULT 1,
    created_at         TEXT    NOT NULL,
    updated_at         TEXT    NOT NULL
);
CREATE INDEX idx_monitors_enabled ON monitors(enabled);

CREATE TABLE check_results (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    monitor_id  INTEGER NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    probe_id    TEXT    NOT NULL DEFAULT 'local',
    ts          TEXT    NOT NULL,
    ok          INTEGER NOT NULL,
    latency_ms  INTEGER,
    status_code INTEGER,
    message     TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX idx_check_results_lookup ON check_results(monitor_id, probe_id, ts DESC);
CREATE INDEX idx_check_results_ts ON check_results(ts);

CREATE TABLE monitor_state (
    monitor_id           INTEGER NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    probe_id             TEXT    NOT NULL DEFAULT 'local',
    status               TEXT    NOT NULL DEFAULT 'pending',
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    last_check_at        TEXT,
    last_latency_ms      INTEGER,
    last_message         TEXT    NOT NULL DEFAULT '',
    PRIMARY KEY (monitor_id, probe_id)
);

CREATE TABLE incidents (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    monitor_id            INTEGER NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    probe_id              TEXT    NOT NULL DEFAULT 'local',
    started_at            TEXT    NOT NULL,
    resolved_at           TEXT,
    consecutive_failures  INTEGER NOT NULL DEFAULT 0,
    last_error            TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX idx_incidents_open ON incidents(monitor_id, probe_id, resolved_at);

CREATE TABLE push_state (
    monitor_id       INTEGER PRIMARY KEY REFERENCES monitors(id) ON DELETE CASCADE,
    last_ping_at     TEXT    NOT NULL,
    last_ping_source TEXT    NOT NULL DEFAULT ''
);

CREATE TABLE probes (
    id               TEXT    PRIMARY KEY,
    name             TEXT    NOT NULL,
    location         TEXT    NOT NULL DEFAULT '',
    token_hash       TEXT    NOT NULL,
    version          TEXT    NOT NULL DEFAULT '',
    protocol_version INTEGER NOT NULL DEFAULT 1,
    enabled          INTEGER NOT NULL DEFAULT 1,
    last_seen_at     TEXT,
    created_at       TEXT    NOT NULL
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE probes;
DROP TABLE push_state;
DROP TABLE incidents;
DROP TABLE monitor_state;
DROP TABLE check_results;
DROP TABLE monitors;
DROP TABLE notification_channels;
DROP TABLE plugin_kv;
DROP TABLE plugin_configs;
DROP TABLE plugins;
DROP TABLE sessions;
DROP TABLE settings;
DROP TABLE users;
-- +goose StatementEnd
