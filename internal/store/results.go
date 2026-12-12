package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// InsertCheckResult records one check execution.
func (s *Store) InsertCheckResult(ctx context.Context, r model.CheckResult) error {
	if r.At.IsZero() {
		r.At = time.Now().UTC()
	}
	if r.ProbeID == "" {
		r.ProbeID = model.LocalProbeID
	}
	params := dbgen.InsertCheckResultParams{
		MonitorID:      r.MonitorID,
		ProbeID:        r.ProbeID,
		Ts:             fmtTime(r.At),
		Ok:             boolToInt(r.OK),
		LatencyMs:      r.LatencyMs,
		StatusCode:     intPtrToInt64(r.StatusCode),
		Message:        r.Message,
		CertNotAfter:   fmtTimePtr(r.CertNotAfter),
		DomainNotAfter: fmtTimePtr(r.DomainNotAfter),
	}
	if r.Phases != nil {
		params.DnsMs = r.Phases.DNSMs
		params.ConnectMs = r.Phases.ConnectMs
		params.TlsMs = r.Phases.TLSMs
		params.TransferMs = r.Phases.TransferMs
	}
	return s.queries.InsertCheckResult(ctx, params)
}

// ListCheckResults returns the newest results for one monitor at one probe.
func (s *Store) ListCheckResults(ctx context.Context, monitorID int64, probeID string, from, to time.Time, limit int64) ([]model.CheckResult, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := s.queries.ListCheckResults(ctx, dbgen.ListCheckResultsParams{
		MonitorID: monitorID,
		ProbeID:   probeID,
		Ts:        fmtTime(from),
		Ts_2:      fmtTime(to),
		Limit:     limit,
	})
	if err != nil {
		return nil, fmt.Errorf("list check results: %w", err)
	}
	out := make([]model.CheckResult, 0, len(rows))
	for _, row := range rows {
		out = append(out, checkResultFromRow(row))
	}
	return out, nil
}

// RollupAndPruneDay moves one whole UTC day of results into the daily history
// and then deletes them, in one transaction. A day is the unit because the
// rollup and the delete have to agree on exactly which rows they cover: done
// separately, a day would be counted twice while the sweep is running.
func (s *Store) RollupAndPruneDay(ctx context.Context, day time.Time) (int64, error) {
	start := dayStartOf(day)
	end := start.AddDate(0, 0, 1)
	var removed int64
	err := s.WithTx(ctx, func(q *dbgen.Queries) error {
		if _, err := q.RollupDailyUptimeForRange(ctx, dbgen.RollupDailyUptimeForRangeParams{
			Ts:   fmtTime(start),
			Ts_2: fmtTime(end),
		}); err != nil {
			return fmt.Errorf("roll up %s: %w", start.Format("2006-01-02"), err)
		}
		deleted, err := q.DeleteCheckResultsOnDay(ctx, dbgen.DeleteCheckResultsOnDayParams{
			Ts:   fmtTime(start),
			Ts_2: fmtTime(end),
		})
		if err != nil {
			return fmt.Errorf("delete %s: %w", start.Format("2006-01-02"), err)
		}
		removed = deleted
		return nil
	})
	if err != nil {
		return 0, err
	}
	return removed, nil
}

// CheckResultDaysBefore lists the UTC days that still hold results older than
// before, oldest first. Pruning walks it so each day is one short write.
func (s *Store) CheckResultDaysBefore(ctx context.Context, before time.Time) ([]time.Time, error) {
	days, err := s.queries.ListCheckResultDaysBefore(ctx, fmtTime(before))
	if err != nil {
		return nil, fmt.Errorf("list check result days: %w", err)
	}
	out := make([]time.Time, 0, len(days))
	for _, day := range days {
		if start, ok := parseDay(day); ok {
			out = append(out, start)
		}
	}
	return out, nil
}

// CountCheckResults returns the total number of stored results.
func (s *Store) CountCheckResults(ctx context.Context) (int64, error) {
	return s.queries.CountCheckResults(ctx)
}

// UptimePoint is an availability aggregate over a time window.
type UptimePoint struct {
	MonitorID    int64
	ProbeID      string
	Total        int
	OK           int
	AvgLatencyMs *float64
}

// Ratio is the availability of the point, 0 when nothing was recorded.
func (p UptimePoint) Ratio() float64 {
	if p.Total == 0 {
		return 0
	}
	return float64(p.OK) / float64(p.Total)
}

// UptimeSummary aggregates availability for every monitor and probe in a window.
func (s *Store) UptimeSummary(ctx context.Context, from, to time.Time) ([]UptimePoint, error) {
	rows, err := s.queries.UptimeSummary(ctx, dbgen.UptimeSummaryParams{
		Ts:   fmtTime(from),
		Ts_2: fmtTime(to),
	})
	if err != nil {
		return nil, fmt.Errorf("uptime summary: %w", err)
	}
	out := make([]UptimePoint, 0, len(rows))
	for _, row := range rows {
		out = append(out, UptimePoint{
			MonitorID:    row.MonitorID,
			ProbeID:      row.ProbeID,
			Total:        int(row.Total),
			OK:           int(row.OkCount),
			AvgLatencyMs: row.AvgLatencyMs,
		})
	}
	return out, nil
}

// ProbeWindowTotal is one probe's check totals over a window.
type ProbeWindowTotal struct {
	ProbeID      string
	Total        int
	OK           int
	AvgLatencyMs *float64
}

// ProbeRawTotals returns window totals per probe over raw results still on
// hand (see the UptimeSummaryForProbes query).
func (s *Store) ProbeRawTotals(ctx context.Context, from, to time.Time) ([]ProbeWindowTotal, error) {
	rows, err := s.queries.UptimeSummaryForProbes(ctx, dbgen.UptimeSummaryForProbesParams{
		Ts:   fmtTime(from),
		Ts_2: fmtTime(to),
	})
	if err != nil {
		return nil, fmt.Errorf("probe raw totals: %w", err)
	}
	out := make([]ProbeWindowTotal, 0, len(rows))
	for _, row := range rows {
		out = append(out, ProbeWindowTotal{ProbeID: row.ProbeID, Total: int(row.Total), OK: int(row.OkCount), AvgLatencyMs: row.AvgLatencyMs})
	}
	return out, nil
}

// ProbeRollupTotals returns window totals per probe over rolled-up days.
// Hand-written because sqlc cannot type the nullable weighted mean of the
// daily averages (see RecentBeatsForMonitors for the same escape hatch).
// The weight is each row's total: the only denominator a rollup row still
// carries, as in the rollup query itself.
func (s *Store) ProbeRollupTotals(ctx context.Context, from, to time.Time) ([]ProbeWindowTotal, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT probe_id,
		       CAST(SUM(total) AS INTEGER),
		       CAST(SUM(ok_count) AS INTEGER),
		       CAST(SUM(avg_latency_ms * total) / NULLIF(SUM(CASE WHEN avg_latency_ms IS NOT NULL THEN total END), 0) AS REAL)
		FROM daily_uptime
		WHERE day >= ? AND day < ?
		GROUP BY probe_id`, dayKey(from), dayKey(to))
	if err != nil {
		return nil, fmt.Errorf("probe rollup totals: %w", err)
	}
	defer rows.Close()
	out := []ProbeWindowTotal{}
	for rows.Next() {
		var total ProbeWindowTotal
		var avg sql.NullFloat64
		if err := rows.Scan(&total.ProbeID, &total.Total, &total.OK, &avg); err != nil {
			return nil, fmt.Errorf("scan probe rollup total: %w", err)
		}
		if avg.Valid {
			v := avg.Float64
			total.AvgLatencyMs = &v
		}
		out = append(out, total)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("probe rollup totals: %w", err)
	}
	return out, nil
}

// ProbeCheckBuckets returns one probe's checks in fixed-size buckets over a
// window (bucketSec is the bucket width in seconds), oldest first. Buckets
// without checks are absent; callers zero-fill for display.
func (s *Store) ProbeCheckBuckets(ctx context.Context, probeID string, from, to time.Time, bucketSec int64) ([]model.ProbeTrendPoint, error) {
	if bucketSec <= 0 {
		bucketSec = 3600
	}
	rows, err := s.queries.ProbeCheckBuckets(ctx, dbgen.ProbeCheckBucketsParams{
		Column1: bucketSec,
		ProbeID: probeID,
		Ts:      fmtTime(from),
		Ts_2:    fmtTime(to),
	})
	if err != nil {
		return nil, fmt.Errorf("probe check buckets: %w", err)
	}
	out := make([]model.ProbeTrendPoint, 0, len(rows))
	for _, row := range rows {
		out = append(out, model.ProbeTrendPoint{
			Start:        time.Unix(row.Bucket*bucketSec, 0).UTC(),
			Total:        int(row.Total),
			OK:           int(row.OkCount),
			AvgLatencyMs: row.AvgLatencyMs,
		})
	}
	return out, nil
}

// ProbeDailyPoints returns one probe's checks per UTC day over a window,
// merging raw results still on hand with rolled-up days (a day is either
// raw or rolled up, never both). Averages re-weight by segment totals.
func (s *Store) ProbeDailyPoints(ctx context.Context, probeID string, from, to time.Time) ([]model.ProbeTrendPoint, error) {
	type agg struct {
		total, ok    int
		latencySum   float64
		latencyTotal int
	}
	byDay := map[string]*agg{}
	add := func(day string, total, ok int, avg *float64) {
		a := byDay[day]
		if a == nil {
			a = &agg{}
			byDay[day] = a
		}
		a.total += total
		a.ok += ok
		if avg != nil && total > 0 {
			a.latencySum += *avg * float64(total)
			a.latencyTotal += total
		}
	}

	raw, err := s.queries.DailyCheckCountsForProbe(ctx, dbgen.DailyCheckCountsForProbeParams{
		ProbeID: probeID,
		Ts:      fmtTime(from),
		Ts_2:    fmtTime(to),
	})
	if err != nil {
		return nil, fmt.Errorf("probe daily raw points: %w", err)
	}
	for _, row := range raw {
		add(row.Day, int(row.Total), int(row.OkCount), row.AvgLatencyMs)
	}

	// Same hand-written weighted mean as ProbeRollupTotals, per day.
	rows, err := s.db.QueryContext(ctx, `
		SELECT day,
		       CAST(SUM(total) AS INTEGER),
		       CAST(SUM(ok_count) AS INTEGER),
		       CAST(SUM(avg_latency_ms * total) / NULLIF(SUM(CASE WHEN avg_latency_ms IS NOT NULL THEN total END), 0) AS REAL)
		FROM daily_uptime
		WHERE probe_id = ? AND day >= ? AND day < ?
		GROUP BY day
		ORDER BY day`, probeID, dayKey(from), dayKey(to))
	if err != nil {
		return nil, fmt.Errorf("probe daily rollup points: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var day string
		var total, ok int
		var avg sql.NullFloat64
		if err := rows.Scan(&day, &total, &ok, &avg); err != nil {
			return nil, fmt.Errorf("scan probe daily rollup point: %w", err)
		}
		var avgPtr *float64
		if avg.Valid {
			v := avg.Float64
			avgPtr = &v
		}
		add(day, total, ok, avgPtr)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("probe daily rollup points: %w", err)
	}

	out := make([]model.ProbeTrendPoint, 0, len(byDay))
	for day, a := range byDay {
		start, ok := parseDay(day)
		if !ok {
			continue
		}
		point := model.ProbeTrendPoint{Start: start, Total: a.total, OK: a.ok}
		if a.latencyTotal > 0 {
			v := a.latencySum / float64(a.latencyTotal)
			point.AvgLatencyMs = &v
		}
		out = append(out, point)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

// UptimeSummaryForMonitor aggregates availability for one monitor at one probe.
func (s *Store) UptimeSummaryForMonitor(ctx context.Context, monitorID int64, probeID string, from, to time.Time) (UptimePoint, error) {
	row, err := s.queries.UptimeSummaryForMonitor(ctx, dbgen.UptimeSummaryForMonitorParams{
		MonitorID: monitorID,
		ProbeID:   probeID,
		Ts:        fmtTime(from),
		Ts_2:      fmtTime(to),
	})
	if err != nil {
		if wrapNotFound(err) == ErrNotFound {
			return UptimePoint{MonitorID: monitorID, ProbeID: probeID}, nil
		}
		return UptimePoint{}, fmt.Errorf("uptime summary for monitor: %w", err)
	}
	return UptimePoint{
		MonitorID:    row.MonitorID,
		ProbeID:      row.ProbeID,
		Total:        int(row.Total),
		OK:           int(row.OkCount),
		AvgLatencyMs: row.AvgLatencyMs,
	}, nil
}

// AvailabilityForMonitor counts the checks of one monitor at one probe in
// [from, to). An empty window is not an error: it reports zero checks. Days
// that retention already rolled up are added to the raw rows still on hand, so
// a window longer than the retention period keeps its history.
func (s *Store) AvailabilityForMonitor(ctx context.Context, monitorID int64, probeID string, from, to time.Time) (UptimePoint, error) {
	row, err := s.queries.AvailabilityForMonitor(ctx, dbgen.AvailabilityForMonitorParams{
		MonitorID: monitorID,
		ProbeID:   probeID,
		Ts:        fmtTime(from),
		Ts_2:      fmtTime(to),
	})
	if err != nil {
		return UptimePoint{}, fmt.Errorf("availability for monitor: %w", err)
	}
	rolled, err := s.queries.AvailabilityRollupForMonitor(ctx, dbgen.AvailabilityRollupForMonitorParams{
		MonitorID: monitorID,
		ProbeID:   probeID,
		Day:       dayKey(from),
		Day_2:     dayKey(to),
	})
	if err != nil {
		return UptimePoint{}, fmt.Errorf("availability for monitor: %w", err)
	}
	return UptimePoint{
		MonitorID: monitorID,
		ProbeID:   probeID,
		Total:     int(row.Total + rolled.Total),
		OK:        int(row.OkCount + rolled.OkCount),
	}, nil
}

// FirstCheckResultAt returns when the oldest stored result of one monitor at
// one probe was recorded, or the zero time when there is none. A rolled-up day
// is older than anything retention left behind, so it wins when present.
func (s *Store) FirstCheckResultAt(ctx context.Context, monitorID int64, probeID string) (time.Time, error) {
	raw, err := s.queries.MinCheckResultTsForMonitor(ctx, dbgen.MinCheckResultTsForMonitorParams{
		MonitorID: monitorID,
		ProbeID:   probeID,
	})
	if err != nil {
		return time.Time{}, fmt.Errorf("first check result: %w", err)
	}
	first := parseTime(raw)
	day, err := s.queries.MinDailyUptimeDayForMonitor(ctx, dbgen.MinDailyUptimeDayForMonitorParams{
		MonitorID: monitorID,
		ProbeID:   probeID,
	})
	if err != nil {
		return time.Time{}, fmt.Errorf("first check result: %w", err)
	}
	if rolledStart, ok := parseDay(day); ok && (first.IsZero() || rolledStart.Before(first)) {
		return rolledStart, nil
	}
	return first, nil
}

// LatestDomainExpiryForMonitors returns, per monitor, the registration expiry
// the newest lookup saw. Monitors that never looked one up are absent.
func (s *Store) LatestDomainExpiryForMonitors(ctx context.Context, monitorIDs []int64) (map[int64]time.Time, error) {
	if len(monitorIDs) == 0 {
		return nil, nil
	}
	rows, err := s.queries.LatestDomainExpiryForMonitors(ctx, monitorIDs)
	if err != nil {
		return nil, fmt.Errorf("latest domain expiry: %w", err)
	}
	out := make(map[int64]time.Time, len(rows))
	for _, row := range rows {
		if row.DomainNotAfter == nil {
			continue
		}
		if parsed := parseTime(*row.DomainNotAfter); !parsed.IsZero() {
			out[row.MonitorID] = parsed
		}
	}
	return out, nil
}

// LatencySeries returns availability and latency aggregated into fixed buckets.
func (s *Store) LatencySeries(ctx context.Context, monitorID int64, probeID string, from, to time.Time, bucketSec int64) ([]model.UptimeBucket, error) {
	if bucketSec <= 0 {
		bucketSec = 60
	}
	rows, err := s.queries.LatencySeries(ctx, dbgen.LatencySeriesParams{
		Column1:   bucketSec,
		MonitorID: monitorID,
		ProbeID:   probeID,
		Ts:        fmtTime(from),
		Ts_2:      fmtTime(to),
	})
	if err != nil {
		return nil, fmt.Errorf("latency series: %w", err)
	}
	out := make([]model.UptimeBucket, 0, len(rows))
	for _, row := range rows {
		bucket := model.UptimeBucket{
			Start:      time.Unix(row.Bucket*bucketSec, 0).UTC(),
			Total:      int(row.Total),
			OK:         int(row.OkCount),
			AvgLatency: row.AvgLatencyMs,
		}
		if bucket.Total > 0 {
			bucket.UptimeRatio = float64(bucket.OK) / float64(bucket.Total)
		}
		out = append(out, bucket)
	}
	return out, nil
}

// DailyUptime returns one availability point per UTC day, drawing on the
// rollup for the days retention has already pruned.
func (s *Store) DailyUptime(ctx context.Context, monitorID int64, probeID string, from, to time.Time) ([]model.UptimeBucket, error) {
	rows, err := s.queries.DailyUptimeSeries(ctx, dbgen.DailyUptimeSeriesParams{
		MonitorID: monitorID,
		ProbeID:   probeID,
		Ts:        fmtTime(from),
		Ts_2:      fmtTime(to),
	})
	if err != nil {
		return nil, fmt.Errorf("daily uptime: %w", err)
	}
	dayTotals := make(map[string]UptimePoint, len(rows))
	for _, row := range rows {
		dayTotals[row.Day] = UptimePoint{Total: int(row.Total), OK: int(row.OkCount)}
	}
	rolled, err := s.queries.DailyUptimeRollupSeries(ctx, dbgen.DailyUptimeRollupSeriesParams{
		MonitorID: monitorID,
		ProbeID:   probeID,
		Day:       dayKey(from),
		Day_2:     dayKey(to),
	})
	if err != nil {
		return nil, fmt.Errorf("daily uptime: %w", err)
	}
	for _, row := range rolled {
		point := dayTotals[row.Day]
		point.Total += int(row.Total)
		point.OK += int(row.OkCount)
		dayTotals[row.Day] = point
	}

	out := make([]model.UptimeBucket, 0, len(dayTotals))
	for day, point := range dayTotals {
		start, ok := parseDay(day)
		if !ok {
			continue
		}
		bucket := model.UptimeBucket{Start: start, Total: point.Total, OK: point.OK}
		if bucket.Total > 0 {
			bucket.UptimeRatio = float64(bucket.OK) / float64(bucket.Total)
		}
		out = append(out, bucket)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

// UptimeSummaryForMonitors aggregates availability for a set of monitors across
// every probe, which is what a status page needs to render in one round trip.
func (s *Store) UptimeSummaryForMonitors(ctx context.Context, monitorIDs []int64, from, to time.Time) ([]UptimePoint, error) {
	if len(monitorIDs) == 0 {
		return nil, nil
	}
	rows, err := s.queries.UptimeSummaryForMonitors(ctx, dbgen.UptimeSummaryForMonitorsParams{
		MonitorIds: monitorIDs,
		Ts:         fmtTime(from),
		Ts_2:       fmtTime(to),
	})
	if err != nil {
		return nil, fmt.Errorf("uptime summary for monitors: %w", err)
	}
	out := make([]UptimePoint, 0, len(rows))
	for _, row := range rows {
		out = append(out, UptimePoint{
			MonitorID: row.MonitorID,
			ProbeID:   row.ProbeID,
			Total:     int(row.Total),
			OK:        int(row.OkCount),
		})
	}
	return out, nil
}

// DailyPoint is one day of availability for one monitor at one probe.
type DailyPoint struct {
	MonitorID int64
	ProbeID   string
	Day       string
	Total     int
	OK        int
}

// DailyUptimeForMonitors returns the daily availability of a set of monitors
// across every probe.
func (s *Store) DailyUptimeForMonitors(ctx context.Context, monitorIDs []int64, from, to time.Time) ([]DailyPoint, error) {
	if len(monitorIDs) == 0 {
		return nil, nil
	}
	rows, err := s.queries.DailyUptimeForMonitors(ctx, dbgen.DailyUptimeForMonitorsParams{
		MonitorIds: monitorIDs,
		Ts:         fmtTime(from),
		Ts_2:       fmtTime(to),
	})
	if err != nil {
		return nil, fmt.Errorf("daily uptime for monitors: %w", err)
	}
	type dailyKey struct {
		monitorID int64
		probeID   string
		day       string
	}
	points := make(map[dailyKey]DailyPoint, len(rows))
	for _, row := range rows {
		key := dailyKey{monitorID: row.MonitorID, probeID: row.ProbeID, day: row.Day}
		points[key] = DailyPoint{
			MonitorID: row.MonitorID,
			ProbeID:   row.ProbeID,
			Day:       row.Day,
			Total:     int(row.Total),
			OK:        int(row.OkCount),
		}
	}
	rolled, err := s.queries.DailyUptimeRollupForMonitors(ctx, dbgen.DailyUptimeRollupForMonitorsParams{
		MonitorIds: monitorIDs,
		Day:        dayKey(from),
		Day_2:      dayKey(to),
	})
	if err != nil {
		return nil, fmt.Errorf("daily uptime for monitors: %w", err)
	}
	for _, row := range rolled {
		key := dailyKey{monitorID: row.MonitorID, probeID: row.ProbeID, day: row.Day}
		point := points[key]
		point.MonitorID = row.MonitorID
		point.ProbeID = row.ProbeID
		point.Day = row.Day
		point.Total += int(row.Total)
		point.OK += int(row.OkCount)
		points[key] = point
	}

	out := make([]DailyPoint, 0, len(points))
	for _, point := range points {
		out = append(out, point)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.MonitorID != b.MonitorID {
			return a.MonitorID < b.MonitorID
		}
		if a.ProbeID != b.ProbeID {
			return a.ProbeID < b.ProbeID
		}
		return a.Day < b.Day
	})
	return out, nil
}

// LatestCertExpiryForMonitors returns, for each monitor that reached TLS, when
// the certificate seen by its newest such check expires.
func (s *Store) LatestCertExpiryForMonitors(ctx context.Context, monitorIDs []int64) (map[int64]time.Time, error) {
	if len(monitorIDs) == 0 {
		return nil, nil
	}
	rows, err := s.queries.LatestCertExpiryForMonitors(ctx, monitorIDs)
	if err != nil {
		return nil, fmt.Errorf("latest certificate expiry: %w", err)
	}
	out := make(map[int64]time.Time, len(rows))
	for _, row := range rows {
		if row.CertNotAfter == nil {
			continue
		}
		if parsed := parseTime(*row.CertNotAfter); !parsed.IsZero() {
			out[row.MonitorID] = parsed
		}
	}
	return out, nil
}

// RecentBeatsForMonitors returns the newest checks of a set of monitors, at
// most limit per monitor and probe, newest first.
//
// This one is hand-written because the generated layer cannot express a window
// function whose result is filtered outside the subquery, and asking per
// monitor would turn one page render into one query per monitor.
func (s *Store) RecentBeatsForMonitors(ctx context.Context, monitorIDs []int64, from, to time.Time, limit int) ([]model.CheckResult, error) {
	if len(monitorIDs) == 0 || limit <= 0 {
		return nil, nil
	}
	args := make([]any, 0, len(monitorIDs)+3)
	for _, id := range monitorIDs {
		args = append(args, id)
	}
	args = append(args, fmtTime(from), fmtTime(to), limit)

	query := `SELECT monitor_id, probe_id, ts, ok, latency_ms, message FROM (
	    SELECT monitor_id, probe_id, ts, ok, latency_ms, message,
	           ROW_NUMBER() OVER (PARTITION BY monitor_id, probe_id ORDER BY ts DESC) AS rn
	    FROM check_results
	    WHERE monitor_id IN (` + placeholders(len(monitorIDs)) + `) AND ts >= ? AND ts < ?
	) WHERE rn <= ?
	ORDER BY monitor_id, probe_id, ts DESC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("recent beats for monitors: %w", err)
	}
	defer rows.Close()

	out := make([]model.CheckResult, 0, limit)
	for rows.Next() {
		var (
			result    model.CheckResult
			ts        string
			ok        int64
			latencyMs *int64
		)
		if err := rows.Scan(&result.MonitorID, &result.ProbeID, &ts, &ok, &latencyMs, &result.Message); err != nil {
			return nil, fmt.Errorf("scan recent beat: %w", err)
		}
		result.At = parseTime(ts)
		result.OK = intToBool(ok)
		result.LatencyMs = latencyMs
		out = append(out, result)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read recent beats: %w", err)
	}
	return out, nil
}

// UpsertMonitorState writes the rolling state of a monitor at one probe.
func (s *Store) UpsertMonitorState(ctx context.Context, st model.MonitorState) error {
	return s.queries.UpsertMonitorState(ctx, dbgen.UpsertMonitorStateParams{
		MonitorID:           st.MonitorID,
		ProbeID:             st.ProbeID,
		Status:              string(st.Status),
		ConsecutiveFailures: int64(st.ConsecutiveFailures),
		LastCheckAt:         fmtTimePtr(st.LastCheckAt),
		LastLatencyMs:       st.LastLatencyMs,
		LastMessage:         st.LastMessage,
		UpSince:             fmtTimePtr(st.UpSince),
	})
}

// GetMonitorState loads the rolling state of a monitor at one probe.
func (s *Store) GetMonitorState(ctx context.Context, monitorID int64, probeID string) (model.MonitorState, error) {
	row, err := s.queries.GetMonitorState(ctx, dbgen.GetMonitorStateParams{
		MonitorID: monitorID,
		ProbeID:   probeID,
	})
	if err != nil {
		return model.MonitorState{}, wrapNotFound(err)
	}
	return monitorStateFromRow(row), nil
}

// ListMonitorStates returns the state of every monitor at every probe.
func (s *Store) ListMonitorStates(ctx context.Context) ([]model.MonitorState, error) {
	rows, err := s.queries.ListMonitorStates(ctx)
	if err != nil {
		return nil, fmt.Errorf("list monitor states: %w", err)
	}
	out := make([]model.MonitorState, 0, len(rows))
	for _, row := range rows {
		out = append(out, monitorStateFromRow(row))
	}
	return out, nil
}

// ListMonitorStatesForMonitors returns the state of the given monitors at
// every probe. A caller that renders one selection asks for that selection
// rather than every state the installation has.
func (s *Store) ListMonitorStatesForMonitors(ctx context.Context, ids []int64) ([]model.MonitorState, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.queries.ListMonitorStatesForMonitors(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list monitor states for monitors: %w", err)
	}
	out := make([]model.MonitorState, 0, len(rows))
	for _, row := range rows {
		out = append(out, monitorStateFromRow(row))
	}
	return out, nil
}

// ListMonitorStatesForMonitor returns the state of one monitor at every probe.
func (s *Store) ListMonitorStatesForMonitor(ctx context.Context, monitorID int64) ([]model.MonitorState, error) {
	rows, err := s.queries.ListMonitorStatesForMonitor(ctx, monitorID)
	if err != nil {
		return nil, fmt.Errorf("list monitor states for monitor: %w", err)
	}
	out := make([]model.MonitorState, 0, len(rows))
	for _, row := range rows {
		out = append(out, monitorStateFromRow(row))
	}
	return out, nil
}

func checkResultFromRow(row dbgen.CheckResult) model.CheckResult {
	out := model.CheckResult{
		ID:             row.ID,
		MonitorID:      row.MonitorID,
		ProbeID:        row.ProbeID,
		At:             parseTime(row.Ts),
		OK:             intToBool(row.Ok),
		LatencyMs:      row.LatencyMs,
		StatusCode:     intPtr(row.StatusCode),
		Message:        row.Message,
		CertNotAfter:   parseTimePtr(row.CertNotAfter),
		DomainNotAfter: parseTimePtr(row.DomainNotAfter),
	}
	if row.DnsMs != nil || row.ConnectMs != nil || row.TlsMs != nil || row.TransferMs != nil {
		out.Phases = &model.CheckPhases{
			DNSMs:      row.DnsMs,
			ConnectMs:  row.ConnectMs,
			TLSMs:      row.TlsMs,
			TransferMs: row.TransferMs,
		}
	}
	return out
}

func monitorStateFromRow(row dbgen.MonitorState) model.MonitorState {
	return model.MonitorState{
		MonitorID:           row.MonitorID,
		ProbeID:             row.ProbeID,
		Status:              model.MonitorStatus(row.Status),
		ConsecutiveFailures: int(row.ConsecutiveFailures),
		LastCheckAt:         parseTimePtr(row.LastCheckAt),
		LastLatencyMs:       row.LastLatencyMs,
		LastMessage:         row.LastMessage,
		UpSince:             parseTimePtr(row.UpSince),
	}
}

// dayStartOf is the instant the UTC day of t begins.
func dayStartOf(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

// dayKey is the UTC day a rollup row belongs to.
func dayKey(t time.Time) string { return t.UTC().Format("2006-01-02") }

// parseDay reads a rollup day back into the instant it starts at.
func parseDay(day string) (time.Time, bool) {
	start, err := time.Parse("2006-01-02", day)
	if err != nil {
		return time.Time{}, false
	}
	return start.UTC(), true
}

// ClaimMonitorNotice reports whether a standing condition about subject should
// be announced now, and records the announcement when it should. The claim is
// one statement, so two probes reporting the same certificate at the same time
// cannot both win it; a band that is not tighter than the one already announced
// leaves everything as it was.
func (s *Store) ClaimMonitorNotice(ctx context.Context, monitorID int64, kind string, subject time.Time, band int, at time.Time) (bool, error) {
	if kind == "" || band <= 0 {
		return false, nil
	}
	claimed, err := s.queries.ClaimMonitorNotice(ctx, dbgen.ClaimMonitorNoticeParams{
		MonitorID:  monitorID,
		Kind:       kind,
		Subject:    subject.UTC().Format(time.RFC3339),
		Band:       int64(band),
		NotifiedAt: fmtTime(at),
	})
	if err != nil {
		return false, fmt.Errorf("claim monitor notice: %w", err)
	}
	return claimed > 0, nil
}
