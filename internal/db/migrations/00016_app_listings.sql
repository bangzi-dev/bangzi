-- +goose Up
-- +goose StatementBegin

-- An app listing is a HarmonyOS directory entry submitted through the
-- console form: identity and copy, media, where to get it (website and
-- AppGallery link), price and requirements (pricing model, supported
-- devices),
-- categories, alternatives, social links, a member deal and a badge.
-- The form saves a draft freely, so most columns default to empty and the
-- required-section rules are enforced at publish time (see
-- model.AppListing), while hard limits (lengths, enums, the paired
-- discount) are CHECKs here.
CREATE TABLE apps (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    slug               TEXT    NOT NULL UNIQUE,
    name               TEXT    NOT NULL DEFAULT '',
    tagline            TEXT    NOT NULL DEFAULT '',
    description        TEXT    NOT NULL DEFAULT '',
    developer          TEXT    NOT NULL DEFAULT '',
    submitted_by       INTEGER REFERENCES users(id) ON DELETE SET NULL,
    status             TEXT    NOT NULL DEFAULT 'draft'
                       CHECK (status IN ('draft', 'pending', 'published', 'rejected', 'archived')),
    -- The icon rides on the row like a status page logo; screenshots are many
    -- and up to 10 MiB each, so they get their own table.
    icon               BLOB,
    icon_mime          TEXT    NOT NULL DEFAULT '',
    icon_width         INTEGER NOT NULL DEFAULT 0,
    icon_height        INTEGER NOT NULL DEFAULT 0,
    video_url          TEXT    NOT NULL DEFAULT '',
    -- Where to get it.
    website            TEXT    NOT NULL DEFAULT '',
    appgallery_url     TEXT    NOT NULL DEFAULT '',
    -- Price and requirements. Languages and supported devices are JSON
    -- lists, the same shape as monitors.tags: ordered sets the form edits
    -- as chips.
    pricing            TEXT    NOT NULL DEFAULT ''
                       CHECK (pricing IN ('', 'free', 'freemium', 'one_time', 'subscription')),
    languages          TEXT    NOT NULL DEFAULT '[]',
    devices            TEXT    NOT NULL DEFAULT '[]',
    is_open_source     INTEGER NOT NULL DEFAULT 0,
    github_url         TEXT    NOT NULL DEFAULT '',
    works_offline      INTEGER NOT NULL DEFAULT 0,
    -- Deal for members: one offer, its code, and when it stops showing.
    -- Offer and code are a pair; an end date without an offer is meaningless.
    discount_offer     TEXT    NOT NULL DEFAULT '',
    discount_code      TEXT    NOT NULL DEFAULT '',
    discount_ends_on   TEXT,
    -- Badge embed shown on the developer's own site.
    badge_enabled      INTEGER NOT NULL DEFAULT 1,
    badge_theme        TEXT    NOT NULL DEFAULT 'auto'
                       CHECK (badge_theme IN ('auto', 'light', 'dark')),
    submitted_at       TEXT,
    published_at       TEXT,
    created_at         TEXT    NOT NULL,
    updated_at         TEXT    NOT NULL,
    CHECK (length(name) <= 40),
    CHECK (length(tagline) <= 60),
    CHECK (length(description) <= 4000),
    CHECK (length(developer) <= 80),
    CHECK (length(discount_offer) <= 20),
    CHECK ((discount_offer = '') = (discount_code = '')),
    CHECK (discount_ends_on IS NULL OR discount_offer <> '')
);
CREATE INDEX idx_apps_status ON apps(status, published_at DESC);
CREATE INDEX idx_apps_submitted_by ON apps(submitted_by);

CREATE TABLE app_screenshots (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    app_id      INTEGER NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    position    INTEGER NOT NULL,
    data        BLOB    NOT NULL,
    mime        TEXT    NOT NULL DEFAULT '',
    width       INTEGER NOT NULL DEFAULT 0,
    height      INTEGER NOT NULL DEFAULT 0,
    size_bytes  INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT    NOT NULL,
    -- Positions are rewritten to 1..N by the store on every reorder/delete.
    UNIQUE (app_id, position)
);
CREATE INDEX idx_app_screenshots_app ON app_screenshots(app_id, position);

-- Categories are shared reference data with a stable slug and a lucide icon
-- name for the picker. Seeded with the catalogue the submission form offers;
-- adding one is a row, not a migration.
CREATE TABLE app_categories (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    slug       TEXT    NOT NULL UNIQUE,
    name       TEXT    NOT NULL,
    icon       TEXT    NOT NULL DEFAULT '',
    sort_order INTEGER NOT NULL DEFAULT 0,
    active     INTEGER NOT NULL DEFAULT 1
);

INSERT INTO app_categories (slug, name, icon, sort_order) VALUES
    ('ai-agents',            'AI Agents',            'bot',             10),
    ('ai-chat',              'AI Chat & Assistants', 'messages-square', 20),
    ('backup-sync',          'Backup & Sync',        'refresh-ccw',     30),
    ('books-reference',      'Books & Reference',    'book-open',       40),
    ('browsers',             'Browsers',             'compass',         50),
    ('business',             'Business',             'briefcase',       60),
    ('cleanup-storage',      'Cleanup & Storage',    'hard-drive',      70),
    ('clipboard',            'Clipboard',            'clipboard-paste', 80),
    ('design-graphics',      'Design & Graphics',    'pen-tool',        90),
    ('games',                'Games',                'gamepad-2',      100),
    ('medical',              'Medical',              'heart-pulse',    110),
    ('music-audio',          'Music & Audio',        'music',          120),
    ('productivity',         'Productivity',         'zap',            130),
    ('tasks-calendar',       'Tasks & Calendar',     'calendar-check', 140);

-- One main category plus up to two more: the partial unique index is what
-- keeps "exactly one main" true even if a caller bypasses the store.
CREATE TABLE app_category_assignments (
    app_id      INTEGER NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    category_id INTEGER NOT NULL REFERENCES app_categories(id) ON DELETE CASCADE,
    is_main     INTEGER NOT NULL DEFAULT 0,
    position    INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (app_id, category_id)
);
CREATE UNIQUE INDEX idx_app_category_main ON app_category_assignments(app_id) WHERE is_main = 1;
CREATE INDEX idx_app_category_category ON app_category_assignments(category_id, is_main);

-- "An alternative to" points at other listings, so both ends are apps rows
-- and the reverse direction ("apps that list this one as an alternative")
-- is an indexed lookup.
CREATE TABLE app_alternatives (
    app_id             INTEGER NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    alternative_app_id INTEGER NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    position           INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (app_id, alternative_app_id),
    CHECK (app_id <> alternative_app_id)
);
CREATE INDEX idx_app_alternatives_reverse ON app_alternatives(alternative_app_id);

-- Social links are a fixed set of platforms today; a row per platform keeps
-- adding one a validation-list change instead of a migration.
CREATE TABLE app_social_links (
    app_id   INTEGER NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    platform TEXT    NOT NULL
             CHECK (platform IN ('x', 'bluesky', 'threads', 'mastodon', 'discord', 'youtube', 'github')),
    value    TEXT    NOT NULL DEFAULT '',
    position INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (app_id, platform)
);
CREATE INDEX idx_app_social_links_app ON app_social_links(app_id, position);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE app_social_links;
DROP TABLE app_alternatives;
DROP TABLE app_category_assignments;
DROP TABLE app_categories;
DROP TABLE app_screenshots;
DROP TABLE apps;
-- +goose StatementEnd
