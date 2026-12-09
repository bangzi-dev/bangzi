-- Claiming a notice is one statement so two probes reporting the same
-- certificate cannot both announce it: the insert wins once, and the update
-- only fires when the condition has moved into a tighter band.
-- name: ClaimMonitorNotice :execrows
INSERT INTO monitor_notices (monitor_id, kind, subject, band, notified_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (monitor_id, kind, subject) DO UPDATE SET
    band = excluded.band,
    notified_at = excluded.notified_at
WHERE monitor_notices.band > excluded.band;
