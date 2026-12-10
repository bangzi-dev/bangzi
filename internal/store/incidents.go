package store

import (
	"context"
	"fmt"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// CreateIncident opens a new incident and returns its id.
func (s *Store) CreateIncident(ctx context.Context, inc model.Incident) (int64, error) {
	if inc.StartedAt.IsZero() {
		inc.StartedAt = time.Now().UTC()
	}
	id, err := s.queries.CreateIncident(ctx, dbgen.CreateIncidentParams{
		MonitorID:           inc.MonitorID,
		ProbeID:             inc.ProbeID,
		StartedAt:           fmtTime(inc.StartedAt),
		ConsecutiveFailures: int64(inc.ConsecutiveFailures),
		LastError:           inc.LastError,
	})
	if err != nil {
		return 0, fmt.Errorf("create incident: %w", err)
	}
	return id, nil
}

// GetOpenIncident returns the unresolved incident for a monitor at a probe, or
// ErrNotFound when the monitor is not currently in an incident.
func (s *Store) GetOpenIncident(ctx context.Context, monitorID int64, probeID string) (model.Incident, error) {
	row, err := s.queries.GetOpenIncident(ctx, dbgen.GetOpenIncidentParams{
		MonitorID: monitorID,
		ProbeID:   probeID,
	})
	if err != nil {
		return model.Incident{}, wrapNotFound(err)
	}
	return incidentFromRow(row), nil
}

// UpdateIncidentFailures refreshes the failure counter and last error of an
// open incident.
func (s *Store) UpdateIncidentFailures(ctx context.Context, id int64, failures int, lastError string) error {
	return s.queries.UpdateIncidentFailures(ctx, dbgen.UpdateIncidentFailuresParams{
		ConsecutiveFailures: int64(failures),
		LastError:           lastError,
		ID:                  id,
	})
}

// ResolveIncident closes an incident at the given time.
func (s *Store) ResolveIncident(ctx context.Context, id int64, resolvedAt time.Time) error {
	return s.queries.ResolveIncident(ctx, dbgen.ResolveIncidentParams{
		ResolvedAt: fmtTimePtr(&resolvedAt),
		ID:         id,
	})
}

// ListIncidents returns the most recent incidents of one monitor.
func (s *Store) ListIncidents(ctx context.Context, monitorID int64, limit int64) ([]model.Incident, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.queries.ListIncidents(ctx, dbgen.ListIncidentsParams{
		MonitorID: monitorID,
		Limit:     limit,
	})
	if err != nil {
		return nil, fmt.Errorf("list incidents: %w", err)
	}
	return incidentsFromRows(rows), nil
}

// ListIncidentsInWindow returns the incidents of one monitor at one probe that
// overlap [from, to). An incident still open counts as running until to.
func (s *Store) ListIncidentsInWindow(ctx context.Context, monitorID int64, probeID string, from, to time.Time) ([]model.Incident, error) {
	fromText := fmtTime(from)
	rows, err := s.queries.ListIncidentsInWindow(ctx, dbgen.ListIncidentsInWindowParams{
		MonitorID:  monitorID,
		ProbeID:    probeID,
		StartedAt:  fmtTime(to),
		ResolvedAt: &fromText,
	})
	if err != nil {
		return nil, fmt.Errorf("list incidents in window: %w", err)
	}
	return incidentsFromRows(rows), nil
}

// IncidentStats summarizes the incidents of one window.
type IncidentStats struct {
	Count       int
	DowntimeSec int64
	LongestSec  *int64
	AvgSec      *int64
}

// SummarizeIncidents clips every incident to [from, to) and totals the result.
// Clipping is what keeps downtime inside the window when an incident started
// before it or is still open.
func SummarizeIncidents(incidents []model.Incident, from, to time.Time) IncidentStats {
	stats := IncidentStats{Count: len(incidents)}
	var total int64
	for _, incident := range incidents {
		start := incident.StartedAt
		if start.Before(from) {
			start = from
		}
		end := to
		if incident.ResolvedAt != nil && incident.ResolvedAt.Before(to) {
			end = *incident.ResolvedAt
		}
		duration := int64(end.Sub(start) / time.Second)
		if duration < 0 {
			duration = 0
		}
		total += duration
		if stats.LongestSec == nil || duration > *stats.LongestSec {
			longest := duration
			stats.LongestSec = &longest
		}
	}
	stats.DowntimeSec = total
	if stats.Count > 0 {
		avg := total / int64(stats.Count)
		stats.AvgSec = &avg
	}
	return stats
}

// ListOpenIncidents returns every incident that is still unresolved.
func (s *Store) ListOpenIncidents(ctx context.Context) ([]model.Incident, error) {
	rows, err := s.queries.ListOpenIncidents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list open incidents: %w", err)
	}
	return incidentsFromRows(rows), nil
}

// ListRecentIncidents returns the most recent incidents across all monitors.
func (s *Store) ListRecentIncidents(ctx context.Context, limit int64) ([]model.Incident, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.queries.ListRecentIncidents(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list recent incidents: %w", err)
	}
	return incidentsFromRows(rows), nil
}

// ListIncidentsForMonitors returns the incidents of a set of monitors that
// overlap [from, to), newest first.
func (s *Store) ListIncidentsForMonitors(ctx context.Context, monitorIDs []int64, from, to time.Time, limit int64) ([]model.Incident, error) {
	if len(monitorIDs) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	fromText := fmtTime(from)
	rows, err := s.queries.ListIncidentsForMonitors(ctx, dbgen.ListIncidentsForMonitorsParams{
		MonitorIds: monitorIDs,
		StartedAt:  fmtTime(to),
		ResolvedAt: &fromText,
		Limit:      limit,
	})
	if err != nil {
		return nil, fmt.Errorf("list incidents for monitors: %w", err)
	}
	return incidentsFromRows(rows), nil
}

// ListIncidentHistoryForMonitors returns one page of incident history, walking
// backwards from the cursor.
func (s *Store) ListIncidentHistoryForMonitors(ctx context.Context, monitorIDs []int64, before time.Time, limit int64) ([]model.Incident, error) {
	if len(monitorIDs) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.queries.ListIncidentHistoryForMonitors(ctx, dbgen.ListIncidentHistoryForMonitorsParams{
		MonitorIds: monitorIDs,
		StartedAt:  fmtTime(before),
		Limit:      limit,
	})
	if err != nil {
		return nil, fmt.Errorf("list incident history: %w", err)
	}
	return incidentsFromRows(rows), nil
}

// DeleteIncidentsBefore prunes resolved incidents older than cutoff.
func (s *Store) DeleteIncidentsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return s.queries.DeleteIncidentsBefore(ctx, fmtTimePtr(&cutoff))
}

// RecordIncidentReminder marks one reminder as sent, so the schedule survives a
// restart and the cap holds across one.
func (s *Store) RecordIncidentReminder(ctx context.Context, id int64, at time.Time) error {
	if err := s.queries.RecordIncidentReminder(ctx, dbgen.RecordIncidentReminderParams{
		LastReminderAt: fmtTimePtr(&at),
		ID:             id,
	}); err != nil {
		return fmt.Errorf("record incident reminder: %w", err)
	}
	return nil
}

func incidentFromRow(row dbgen.Incident) model.Incident {
	return model.Incident{
		ID:                  row.ID,
		MonitorID:           row.MonitorID,
		ProbeID:             row.ProbeID,
		StartedAt:           parseTime(row.StartedAt),
		ResolvedAt:          parseTimePtr(row.ResolvedAt),
		ConsecutiveFailures: int(row.ConsecutiveFailures),
		LastError:           row.LastError,
		RemindersSent:       int(row.RemindersSent),
		LastReminderAt:      parseTimePtr(row.LastReminderAt),
	}
}

func incidentsFromRows(rows []dbgen.Incident) []model.Incident {
	out := make([]model.Incident, 0, len(rows))
	for _, row := range rows {
		out = append(out, incidentFromRow(row))
	}
	return out
}

// CountOpenIncidents reports how many incidents are still running.
func (s *Store) CountOpenIncidents(ctx context.Context) (int64, error) {
	count, err := s.queries.CountOpenIncidents(ctx)
	if err != nil {
		return 0, fmt.Errorf("count open incidents: %w", err)
	}
	return count, nil
}
