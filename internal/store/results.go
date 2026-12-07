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
	return s.queries.InsertCheckResult(ctx, dbgen.InsertCheckResultParams{
		MonitorID:  r.MonitorID,
		ProbeID:    r.ProbeID,
		Ts:         fmtTime(r.At),
		Ok:         boolToInt(r.OK),
		LatencyMs:  r.LatencyMs,
		StatusCode: intPtrToInt64(r.StatusCode),
		Message:    r.Message,
	})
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

// DeleteCheckResultsBefore prunes results older than cutoff and reports how
// many rows were removed.
func (s *Store) DeleteCheckResultsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return s.queries.DeleteCheckResultsBefore(ctx, fmtTime(cutoff))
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
	return model.CheckResult{
		ID:         row.ID,
		MonitorID:  row.MonitorID,
		ProbeID:    row.ProbeID,
		At:         parseTime(row.Ts),
		OK:         intToBool(row.Ok),
		LatencyMs:  row.LatencyMs,
		StatusCode: intPtr(row.StatusCode),
		Message:    row.Message,
	}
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
	}
}
