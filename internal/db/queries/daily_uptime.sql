-- The daily history that outlives the retention window. Every query here
-- speaks in "YYYY-MM-DD" days, because a rollup row is a whole UTC day.

-- Roll up the results of one day, the day a sweep is about to delete. Totals
-- are added to whatever the day already holds and the average is re-weighted,
-- so a day can be rolled up in more than one pass without losing or doubling a
-- check.
-- name: RollupDailyUptimeForRange :execrows
INSERT INTO daily_uptime (monitor_id, probe_id, day, total, ok_count, avg_latency_ms)
SELECT monitor_id, probe_id, substr(ts, 1, 10) AS day,
       COUNT(*) AS total,
       CAST(SUM(ok) AS INTEGER) AS ok_count,
       AVG(latency_ms) AS avg_latency_ms
FROM check_results
WHERE ts >= ? AND ts < ?
GROUP BY monitor_id, probe_id, day
ON CONFLICT (monitor_id, probe_id, day) DO UPDATE SET
    total = daily_uptime.total + excluded.total,
    ok_count = daily_uptime.ok_count + excluded.ok_count,
    avg_latency_ms = (
        COALESCE(daily_uptime.avg_latency_ms, 0) * daily_uptime.total
        + COALESCE(excluded.avg_latency_ms, 0) * excluded.total
    ) / (daily_uptime.total + excluded.total);

-- name: DailyUptimeRollupSeries :many
SELECT day, total, ok_count FROM daily_uptime
WHERE monitor_id = ? AND probe_id = ? AND day >= ? AND day < ?
ORDER BY day;

-- name: DailyUptimeRollupForMonitors :many
SELECT monitor_id, probe_id, day, total, ok_count FROM daily_uptime
WHERE monitor_id IN (sqlc.slice('monitor_ids')) AND day >= ? AND day < ?
ORDER BY monitor_id, probe_id, day;

-- name: AvailabilityRollupForMonitor :one
SELECT CAST(COALESCE(SUM(total), 0) AS INTEGER) AS total,
       CAST(COALESCE(SUM(ok_count), 0) AS INTEGER) AS ok_count
FROM daily_uptime
WHERE monitor_id = ? AND probe_id = ? AND day >= ? AND day < ?;

-- name: MinDailyUptimeDayForMonitor :one
SELECT CAST(COALESCE(MIN(day), '') AS TEXT) AS min_day
FROM daily_uptime
WHERE monitor_id = ? AND probe_id = ?;