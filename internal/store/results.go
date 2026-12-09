package store

import (
	"context"
	"fmt"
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
		MonitorID:    r.MonitorID,
		ProbeID:      r.ProbeID,
		Ts:           fmtTime(r.At),
		Ok:           boolToInt(r.OK),
		LatencyMs:    r.LatencyMs,
		StatusCode:   intPtrToInt64(r.StatusCode),
		Message:      r.Message,
		CertNotAfter: fmtTimePtr(r.CertNotAfter),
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

// CheckResultDeleteBatch is how many rows one pruning statement removes. SQLite
// tolerates a single writer, so a DELETE over a large backlog is split up rather
// than holding that writer for its whole duration.
const CheckResultDeleteBatch = 5000

// DeleteCheckResultsBatch prunes at most limit results older than cutoff and
// reports how many rows went away. A caller pruning a backlog loops until it
// removes nothing.
func (s *Store) DeleteCheckResultsBatch(ctx context.Context, cutoff time.Time, limit int64) (int64, error) {
	if limit <= 0 {
		limit = CheckResultDeleteBatch
	}
	return s.queries.DeleteCheckResultsBeforeBatch(ctx, dbgen.DeleteCheckResultsBeforeBatchParams{
		Ts:    fmtTime(cutoff),
		Limit: limit,
	})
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
// [from, to). An empty window is not an error: it reports zero checks.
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
	return UptimePoint{MonitorID: monitorID, ProbeID: probeID, Total: int(row.Total), OK: int(row.OkCount)}, nil
}

// FirstCheckResultAt returns when the oldest stored result of one monitor at
// one probe was recorded, or the zero time when there is none.
func (s *Store) FirstCheckResultAt(ctx context.Context, monitorID int64, probeID string) (time.Time, error) {
	raw, err := s.queries.MinCheckResultTsForMonitor(ctx, dbgen.MinCheckResultTsForMonitorParams{
		MonitorID: monitorID,
		ProbeID:   probeID,
	})
	if err != nil {
		return time.Time{}, fmt.Errorf("first check result: %w", err)
	}
	return parseTime(raw), nil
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

// DailyUptime returns one availability point per UTC day.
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
	out := make([]model.UptimeBucket, 0, len(rows))
	for _, row := range rows {
		start, err := time.Parse("2006-01-02", row.Day)
		if err != nil {
			continue
		}
		bucket := model.UptimeBucket{
			Start: start.UTC(),
			Total: int(row.Total),
			OK:    int(row.OkCount),
		}
		if bucket.Total > 0 {
			bucket.UptimeRatio = float64(bucket.OK) / float64(bucket.Total)
		}
		out = append(out, bucket)
	}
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
	out := make([]DailyPoint, 0, len(rows))
	for _, row := range rows {
		out = append(out, DailyPoint{
			MonitorID: row.MonitorID,
			ProbeID:   row.ProbeID,
			Day:       row.Day,
			Total:     int(row.Total),
			OK:        int(row.OkCount),
		})
	}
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
		ID:           row.ID,
		MonitorID:    row.MonitorID,
		ProbeID:      row.ProbeID,
		At:           parseTime(row.Ts),
		OK:           intToBool(row.Ok),
		LatencyMs:    row.LatencyMs,
		StatusCode:   intPtr(row.StatusCode),
		Message:      row.Message,
		CertNotAfter: parseTimePtr(row.CertNotAfter),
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
