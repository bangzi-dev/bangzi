-- name: CreateNotificationDelivery :exec
INSERT INTO notification_deliveries (channel_id, monitor_id, event_type, at, attempts, ok, error)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- The monitor name is joined in for the console; a deleted monitor leaves the
-- row behind with no name rather than taking the history with it.
-- name: ListNotificationDeliveries :many
SELECT d.id, d.channel_id, d.monitor_id, d.event_type, d.at, d.attempts, d.ok, d.error,
       COALESCE(m.name, '') AS monitor_name
FROM notification_deliveries d
LEFT JOIN monitors m ON m.id = d.monitor_id
WHERE d.channel_id = ?
ORDER BY d.id DESC
LIMIT ?;

-- Growth stays bounded without a setting: each channel keeps its newest rows.
-- name: TrimNotificationDeliveries :exec
DELETE FROM notification_deliveries
WHERE notification_deliveries.channel_id = ? AND notification_deliveries.id NOT IN (
    SELECT keep.id FROM notification_deliveries AS keep
    WHERE keep.channel_id = ? ORDER BY keep.id DESC LIMIT ?
);

-- name: DeleteNotificationDeliveriesBefore :execrows
DELETE FROM notification_deliveries WHERE at < ?;
