-- name: InsertCheckResult :exec
INSERT INTO check_results (monitor_id, probe_id, ts, ok, latency_ms, status_code, message,
                           dns_ms, connect_ms, tls_ms, transfer_ms, cert_not_after,
                           domain_not_after)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListCheckResults :many
SELECT * FROM check_results
WHERE monitor_id = ? AND probe_id = ? AND ts >= ? AND ts < ?
ORDER BY ts DESC
LIMIT ?;

-- Pruning walks the days that have results to remove, so one statement never
-- holds the single SQLite writer for a whole backlog.
-- name: ListCheckResultDaysBefore :many
SELECT DISTINCT substr(ts, 1, 10) AS day FROM check_results WHERE ts < ? ORDER BY day;

-- name: DeleteCheckResultsOnDay :execrows
DELETE FROM check_results WHERE ts >= ? AND ts < ?;

-- name: CountCheckResults :one
SELECT COUNT(*) FROM check_results;

-- The certificate seen by the newest check of each monitor that reached TLS.
-- name: LatestCertExpiryForMonitors :many
SELECT outer_results.monitor_id, outer_results.cert_not_after FROM check_results AS outer_results
WHERE outer_results.id IN (
    SELECT MAX(inner_results.id) FROM check_results AS inner_results
    WHERE inner_results.monitor_id IN (sqlc.slice('monitor_ids')) AND inner_results.cert_not_after IS NOT NULL
    GROUP BY inner_results.monitor_id
);

-- The registration seen by the newest check of each monitor that looked one up.
-- name: LatestDomainExpiryForMonitors :many
SELECT outer_results.monitor_id, outer_results.domain_not_after FROM check_results AS outer_results
WHERE outer_results.id IN (
    SELECT MAX(inner_results.id) FROM check_results AS inner_results
    WHERE inner_results.monitor_id IN (sqlc.slice('monitor_ids')) AND inner_results.domain_not_after IS NOT NULL
    GROUP BY inner_results.monitor_id
);

-- name: UptimeSummary :many
SELECT monitor_id, probe_id,
       COUNT(*) AS total,
       CAST(SUM(ok) AS INTEGER) AS ok_count,
       AVG(latency_ms) AS avg_latency_ms
FROM check_results
WHERE ts >= ? AND ts < ?
GROUP BY monitor_id, probe_id;

-- name: UptimeSummaryForMonitor :one
SELECT monitor_id, probe_id,
       COUNT(*) AS total,
       CAST(SUM(ok) AS INTEGER) AS ok_count,
       AVG(latency_ms) AS avg_latency_ms
FROM check_results
WHERE monitor_id = ? AND probe_id = ? AND ts >= ? AND ts < ?
GROUP BY monitor_id, probe_id;

-- name: AvailabilityForMonitor :one
SELECT COUNT(*) AS total,
       CAST(COALESCE(SUM(ok), 0) AS INTEGER) AS ok_count
FROM check_results
WHERE monitor_id = ? AND probe_id = ? AND ts >= ? AND ts < ?;

-- name: MinCheckResultTsForMonitor :one
SELECT CAST(COALESCE(MIN(ts), '') AS TEXT) AS min_ts
FROM check_results
WHERE monitor_id = ? AND probe_id = ?;

-- name: LatencySeries :many
-- Bucket start is floor(unix_seconds / bucket_sec); callers multiply back when
-- they need a wall-clock timestamp.
SELECT CAST(strftime('%s', ts) AS INTEGER) / CAST(? AS INTEGER) AS bucket,
       COUNT(*) AS total,
       CAST(SUM(ok) AS INTEGER) AS ok_count,
       AVG(latency_ms) AS avg_latency_ms
FROM check_results
WHERE monitor_id = ? AND probe_id = ? AND ts >= ? AND ts < ?
GROUP BY bucket
ORDER BY bucket;

-- name: DailyUptimeSeries :many
SELECT substr(ts, 1, 10) AS day,
       COUNT(*) AS total,
       CAST(SUM(ok) AS INTEGER) AS ok_count
FROM check_results
WHERE monitor_id = ? AND probe_id = ? AND ts >= ? AND ts < ?
GROUP BY day
ORDER BY day;

-- The status page renders every monitor of a page at once, so the same
-- aggregates are asked for a set of monitors rather than one at a time.
-- name: UptimeSummaryForMonitors :many
SELECT monitor_id, probe_id,
       COUNT(*) AS total,
       CAST(SUM(ok) AS INTEGER) AS ok_count
FROM check_results
WHERE monitor_id IN (sqlc.slice('monitor_ids')) AND ts >= ? AND ts < ?
GROUP BY monitor_id, probe_id;

-- name: DailyUptimeForMonitors :many
SELECT monitor_id, probe_id,
       substr(ts, 1, 10) AS day,
       COUNT(*) AS total,
       CAST(SUM(ok) AS INTEGER) AS ok_count
FROM check_results
WHERE monitor_id IN (sqlc.slice('monitor_ids')) AND ts >= ? AND ts < ?
GROUP BY monitor_id, probe_id, day
ORDER BY monitor_id, probe_id, day;

-- Window totals per probe over raw results still on hand. Callers add the
-- rolled-up days (DailyUptimeTotalsForProbes) for windows that reach past
-- retention; a day is either raw or rolled up, never both, because the
-- rollup deletes the raw rows it folds in.
-- name: UptimeSummaryForProbes :many
SELECT probe_id,
       COUNT(*) AS total,
       CAST(SUM(ok) AS INTEGER) AS ok_count,
       AVG(latency_ms) AS avg_latency_ms
FROM check_results
WHERE ts >= ? AND ts < ?
GROUP BY probe_id;

-- Fixed-bucket series for one probe (bucket start is
-- floor(unix_seconds / bucket_sec), as in LatencySeries).
-- name: ProbeCheckBuckets :many
SELECT CAST(strftime('%s', ts) AS INTEGER) / CAST(? AS INTEGER) AS bucket,
       COUNT(*) AS total,
       CAST(SUM(ok) AS INTEGER) AS ok_count,
       AVG(latency_ms) AS avg_latency_ms
FROM check_results
WHERE probe_id = ? AND ts >= ? AND ts < ?
GROUP BY bucket
ORDER BY bucket;

-- Per-day totals for one probe over raw results still on hand, for trend
-- windows at day granularity.
-- name: DailyCheckCountsForProbe :many
SELECT substr(ts, 1, 10) AS day,
       COUNT(*) AS total,
       CAST(SUM(ok) AS INTEGER) AS ok_count,
       AVG(latency_ms) AS avg_latency_ms
FROM check_results
WHERE probe_id = ? AND ts >= ? AND ts < ?
GROUP BY day
ORDER BY day;
