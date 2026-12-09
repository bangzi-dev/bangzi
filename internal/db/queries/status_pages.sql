-- name: CreateStatusPage :execlastid
INSERT INTO status_pages (
    slug, title, description, footer_text, logo, logo_mime, theme_id, color_scheme,
    published, search_engine_index, password_hash, show_tags, show_powered_by,
    show_certificate_expiry, show_only_last_heartbeat, bar_mode, bar_days, probe_scope,
    auto_refresh_sec, custom_css, analytics_type, analytics_id, analytics_script_url,
    rss_title, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetStatusPage :one
SELECT * FROM status_pages WHERE id = ?;

-- name: GetStatusPageBySlug :one
SELECT * FROM status_pages WHERE slug = ?;

-- name: GetStatusPageByDomain :one
SELECT sp.* FROM status_pages sp
JOIN status_page_domains d ON d.status_page_id = sp.id
WHERE d.domain = ?;

-- name: ListStatusPages :many
SELECT * FROM status_pages ORDER BY id;

-- name: CountStatusPages :one
SELECT COUNT(*) FROM status_pages;

-- The logo is written on its own so that saving the page never has to carry the
-- bytes, and a save without a logo cannot clear one.
-- name: UpdateStatusPage :exec
UPDATE status_pages SET
    slug = ?, title = ?, description = ?, footer_text = ?,
    theme_id = ?, color_scheme = ?, published = ?, search_engine_index = ?,
    password_hash = ?, show_tags = ?, show_powered_by = ?, show_certificate_expiry = ?,
    show_only_last_heartbeat = ?, bar_mode = ?, bar_days = ?, probe_scope = ?,
    auto_refresh_sec = ?, custom_css = ?, analytics_type = ?, analytics_id = ?,
    analytics_script_url = ?, rss_title = ?, updated_at = ?
WHERE id = ?;

-- name: UpdateStatusPageLogo :exec
UPDATE status_pages SET logo = ?, logo_mime = ?, updated_at = ? WHERE id = ?;

-- name: DeleteStatusPage :exec
DELETE FROM status_pages WHERE id = ?;

-- name: ListStatusPageGroups :many
SELECT * FROM status_page_groups WHERE status_page_id = ? ORDER BY weight, id;

-- name: CreateStatusPageGroup :execlastid
INSERT INTO status_page_groups (status_page_id, name, weight, visible) VALUES (?, ?, ?, ?);

-- name: DeleteStatusPageGroupsForPage :exec
DELETE FROM status_page_groups WHERE status_page_id = ?;

-- name: ListStatusPageMonitors :many
SELECT m.* FROM status_page_monitors m
JOIN status_page_groups g ON g.id = m.group_id
WHERE g.status_page_id = ?
ORDER BY g.weight, g.id, m.weight, m.id;

-- name: CreateStatusPageMonitor :execlastid
INSERT INTO status_page_monitors (group_id, monitor_id, weight, custom_name, link_url)
VALUES (?, ?, ?, ?, ?);

-- name: DeleteStatusPageMonitorsForPage :exec
DELETE FROM status_page_monitors
WHERE group_id IN (SELECT id FROM status_page_groups WHERE status_page_id = ?);

-- name: ListStatusPageDomains :many
SELECT * FROM status_page_domains WHERE status_page_id = ? ORDER BY id;

-- name: ListStatusPageDomainNames :many
SELECT domain FROM status_page_domains ORDER BY domain;

-- name: ListStatusPageDomainSlugs :many
SELECT d.domain, sp.slug FROM status_page_domains d
JOIN status_pages sp ON sp.id = d.status_page_id
ORDER BY d.domain;

-- name: CreateStatusPageDomain :execlastid
INSERT INTO status_page_domains (status_page_id, domain) VALUES (?, ?);

-- name: DeleteStatusPageDomain :exec
DELETE FROM status_page_domains WHERE id = ? AND status_page_id = ?;

-- name: DeleteStatusPageDomainsForPage :exec
DELETE FROM status_page_domains WHERE status_page_id = ?;
