-- name: CreateAppListing :execlastid
INSERT INTO apps (
    slug, name, tagline, description, developer, submitted_by, status,
    video_url, website, appgallery_url,
    pricing, languages, devices, is_open_source, github_url,
    works_offline, discount_offer, discount_code, discount_ends_on,
    badge_enabled, badge_theme, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetAppListing :one
SELECT * FROM apps WHERE id = ?;

-- name: GetAppListingBySlug :one
SELECT * FROM apps WHERE slug = ?;

-- name: ListAppListings :many
SELECT * FROM apps ORDER BY updated_at DESC, id DESC;

-- The icon is written on its own so saving the form never has to carry the
-- bytes, and a save without an icon cannot clear one (status page logo rule).
-- name: UpdateAppListing :exec
UPDATE apps SET
    slug = ?, name = ?, tagline = ?, description = ?, developer = ?,
    video_url = ?, website = ?, appgallery_url = ?,
    pricing = ?, languages = ?, devices = ?, is_open_source = ?,
    github_url = ?, works_offline = ?, discount_offer = ?, discount_code = ?,
    discount_ends_on = ?, badge_enabled = ?, badge_theme = ?, updated_at = ?
WHERE id = ?;

-- name: UpdateAppIcon :exec
UPDATE apps SET icon = ?, icon_mime = ?, icon_width = ?, icon_height = ?, updated_at = ? WHERE id = ?;

-- name: SetAppListingStatus :exec
UPDATE apps SET status = ?, submitted_at = ?, published_at = ?, updated_at = ? WHERE id = ?;

-- name: DeleteAppListing :exec
DELETE FROM apps WHERE id = ?;

-- name: SearchAppListings :many
SELECT id, slug, name FROM apps
WHERE id <> ? AND name LIKE '%' || ? || '%'
ORDER BY name
LIMIT 20;

-- Screenshots -------------------------------------------------------------

-- name: CreateAppScreenshot :execlastid
INSERT INTO app_screenshots (app_id, position, data, mime, width, height, size_bytes, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetAppScreenshot :one
SELECT * FROM app_screenshots WHERE id = ? AND app_id = ?;

-- Meta only: list and edit views never need the bytes.
-- name: ListAppScreenshots :many
SELECT id, app_id, position, mime, width, height, size_bytes, created_at
FROM app_screenshots WHERE app_id = ? ORDER BY position, id;

-- name: DeleteAppScreenshot :exec
DELETE FROM app_screenshots WHERE id = ? AND app_id = ?;

-- name: UpdateAppScreenshotPosition :exec
UPDATE app_screenshots SET position = ? WHERE id = ? AND app_id = ?;

-- Categories --------------------------------------------------------------

-- name: ListAppCategories :many
SELECT * FROM app_categories WHERE active = 1 ORDER BY sort_order, name;

-- name: GetAppCategory :one
SELECT * FROM app_categories WHERE id = ?;

-- name: CreateAppCategory :execlastid
INSERT INTO app_categories (slug, name, icon, sort_order, active) VALUES (?, ?, ?, ?, ?);

-- name: DeleteAppCategoryAssignmentsForApp :exec
DELETE FROM app_category_assignments WHERE app_id = ?;

-- name: CreateAppCategoryAssignment :execlastid
INSERT INTO app_category_assignments (app_id, category_id, is_main, position) VALUES (?, ?, ?, ?);

-- name: ListAppCategoryAssignments :many
SELECT c.id, c.slug, c.name, c.icon, a.is_main, a.position
FROM app_category_assignments a
JOIN app_categories c ON c.id = a.category_id
WHERE a.app_id = ?
ORDER BY a.position, c.name;

-- Alternatives ------------------------------------------------------------

-- name: DeleteAppAlternativesForApp :exec
DELETE FROM app_alternatives WHERE app_id = ?;

-- name: CreateAppAlternative :execlastid
INSERT INTO app_alternatives (app_id, alternative_app_id, position) VALUES (?, ?, ?);

-- name: ListAppAlternatives :many
SELECT a.alternative_app_id AS id, ap.slug, ap.name, a.position
FROM app_alternatives a
JOIN apps ap ON ap.id = a.alternative_app_id
WHERE a.app_id = ?
ORDER BY a.position, ap.name;

-- Social links ------------------------------------------------------------

-- name: DeleteAppSocialLinksForApp :exec
DELETE FROM app_social_links WHERE app_id = ?;

-- name: CreateAppSocialLink :execlastid
INSERT INTO app_social_links (app_id, platform, value, position) VALUES (?, ?, ?, ?);

-- name: ListAppSocialLinks :many
SELECT platform, value, position FROM app_social_links WHERE app_id = ? ORDER BY position, platform;
