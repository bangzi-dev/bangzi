-- +goose Up
-- +goose StatementBegin

-- A status page is a first-class record: several can exist, each with its own
-- slug, access rules and layout. Everything the single-page implementation kept
-- in the settings table now belongs to a row here.
CREATE TABLE status_pages (
    id                       INTEGER PRIMARY KEY AUTOINCREMENT,
    slug                     TEXT    NOT NULL UNIQUE,
    title                    TEXT    NOT NULL,
    description              TEXT    NOT NULL DEFAULT '',
    footer_text              TEXT    NOT NULL DEFAULT '',
    logo                     BLOB,
    logo_mime                TEXT    NOT NULL DEFAULT '',
    theme_id                 TEXT    NOT NULL DEFAULT '',
    color_scheme             TEXT    NOT NULL DEFAULT 'auto',
    published                INTEGER NOT NULL DEFAULT 1,
    search_engine_index      INTEGER NOT NULL DEFAULT 0,
    password_hash            TEXT    NOT NULL DEFAULT '',
    show_tags                INTEGER NOT NULL DEFAULT 0,
    show_powered_by          INTEGER NOT NULL DEFAULT 1,
    show_certificate_expiry  INTEGER NOT NULL DEFAULT 0,
    show_only_last_heartbeat INTEGER NOT NULL DEFAULT 0,
    bar_mode                 TEXT    NOT NULL DEFAULT 'daily',
    bar_days                 INTEGER NOT NULL DEFAULT 30,
    probe_scope              TEXT    NOT NULL DEFAULT 'local',
    auto_refresh_sec         INTEGER NOT NULL DEFAULT 60,
    custom_css               TEXT    NOT NULL DEFAULT '',
    analytics_type           TEXT    NOT NULL DEFAULT '',
    analytics_id             TEXT    NOT NULL DEFAULT '',
    analytics_script_url     TEXT    NOT NULL DEFAULT '',
    rss_title                TEXT    NOT NULL DEFAULT '',
    created_at               TEXT    NOT NULL,
    updated_at               TEXT    NOT NULL
);

-- Monitors are attached through a group so a page can be organised and
-- ordered; weights are rewritten to 1..N on every save.
CREATE TABLE status_page_groups (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    status_page_id INTEGER NOT NULL REFERENCES status_pages(id) ON DELETE CASCADE,
    name           TEXT    NOT NULL DEFAULT '',
    weight         INTEGER NOT NULL DEFAULT 0,
    visible        INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX idx_status_page_groups_page ON status_page_groups(status_page_id, weight, id);

CREATE TABLE status_page_monitors (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    group_id    INTEGER NOT NULL REFERENCES status_page_groups(id) ON DELETE CASCADE,
    monitor_id  INTEGER NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    weight      INTEGER NOT NULL DEFAULT 0,
    custom_name TEXT    NOT NULL DEFAULT '',
    link_url    TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX idx_status_page_monitors_group ON status_page_monitors(group_id, weight, id);
CREATE UNIQUE INDEX idx_status_page_monitors_unique ON status_page_monitors(group_id, monitor_id);

CREATE TABLE status_page_domains (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    status_page_id INTEGER NOT NULL REFERENCES status_pages(id) ON DELETE CASCADE,
    domain         TEXT    NOT NULL UNIQUE
);
CREATE INDEX idx_status_page_domains_page ON status_page_domains(status_page_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE status_page_domains;
DROP TABLE status_page_monitors;
DROP TABLE status_page_groups;
DROP TABLE status_pages;
-- +goose StatementEnd
