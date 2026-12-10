package store

import (
	"context"
	"fmt"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// CreateMonitor inserts a monitor and returns its id.
func (s *Store) CreateMonitor(ctx context.Context, m model.Monitor) (int64, error) {
	now := time.Now().UTC()
	if m.CreatedAt.IsZero() {
		m.CreatedAt = now
	}
	m.UpdatedAt = now

	id, err := s.queries.CreateMonitor(ctx, dbgen.CreateMonitorParams{
		Name:             m.Name,
		Kind:             string(m.Kind),
		PluginID:         m.PluginID,
		Target:           m.Target,
		ConfigJson:       marshalJSONObject(m.Config),
		IntervalSec:      int64(m.IntervalSec),
		TimeoutSec:       int64(m.TimeoutSec),
		Retries:          int64(m.Retries),
		RetryIntervalSec: int64(m.RetryIntervalSec),
		RemindAfterMin:   int64(m.RemindAfterMin),
		ProbePolicy:      m.ProbePolicy,
		ChannelIds:       marshalJSONList(m.ChannelIDs),
		ProbeIds:         marshalJSONList(m.ProbeIDs),
		Tags:             marshalJSONList(m.Tags),
		Enabled:          boolToInt(m.Enabled),
		CreatedAt:        fmtTime(m.CreatedAt),
		UpdatedAt:        fmtTime(m.UpdatedAt),
	})
	if err != nil {
		return 0, fmt.Errorf("create monitor: %w", err)
	}
	return id, nil
}

// GetMonitor loads one monitor by id.
func (s *Store) GetMonitor(ctx context.Context, id int64) (model.Monitor, error) {
	row, err := s.queries.GetMonitor(ctx, id)
	if err != nil {
		return model.Monitor{}, wrapNotFound(err)
	}
	return monitorFromRow(row), nil
}

// ListMonitors returns every monitor ordered by id.
func (s *Store) ListMonitors(ctx context.Context) ([]model.Monitor, error) {
	rows, err := s.queries.ListMonitors(ctx)
	if err != nil {
		return nil, fmt.Errorf("list monitors: %w", err)
	}
	return monitorsFromRows(rows), nil
}

// ListMonitorsForIDs returns the monitors among ids, in id order. A caller
// that renders one selection asks for that selection rather than every monitor
// the installation has.
func (s *Store) ListMonitorsForIDs(ctx context.Context, ids []int64) ([]model.Monitor, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.queries.ListMonitorsForIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list monitors for ids: %w", err)
	}
	return monitorsFromRows(rows), nil
}

// ListEnabledMonitors returns the monitors the scheduler should run.
func (s *Store) ListEnabledMonitors(ctx context.Context) ([]model.Monitor, error) {
	rows, err := s.queries.ListEnabledMonitors(ctx)
	if err != nil {
		return nil, fmt.Errorf("list enabled monitors: %w", err)
	}
	return monitorsFromRows(rows), nil
}

// UpdateMonitor overwrites a monitor definition.
func (s *Store) UpdateMonitor(ctx context.Context, m model.Monitor) error {
	m.UpdatedAt = time.Now().UTC()
	return s.queries.UpdateMonitor(ctx, dbgen.UpdateMonitorParams{
		Name:             m.Name,
		Kind:             string(m.Kind),
		PluginID:         m.PluginID,
		Target:           m.Target,
		ConfigJson:       marshalJSONObject(m.Config),
		IntervalSec:      int64(m.IntervalSec),
		TimeoutSec:       int64(m.TimeoutSec),
		Retries:          int64(m.Retries),
		RetryIntervalSec: int64(m.RetryIntervalSec),
		RemindAfterMin:   int64(m.RemindAfterMin),
		ProbePolicy:      m.ProbePolicy,
		ChannelIds:       marshalJSONList(m.ChannelIDs),
		ProbeIds:         marshalJSONList(m.ProbeIDs),
		Tags:             marshalJSONList(m.Tags),
		Enabled:          boolToInt(m.Enabled),
		UpdatedAt:        fmtTime(m.UpdatedAt),
		ID:               m.ID,
	})
}

// SetMonitorEnabled toggles a monitor without touching the rest of its config.
func (s *Store) SetMonitorEnabled(ctx context.Context, id int64, enabled bool) error {
	return s.queries.SetMonitorEnabled(ctx, dbgen.SetMonitorEnabledParams{
		Enabled:   boolToInt(enabled),
		UpdatedAt: fmtTime(time.Now().UTC()),
		ID:        id,
	})
}

// DeleteMonitor removes a monitor and everything cascading from it, including
// the secrets stored outside its configuration document.
func (s *Store) DeleteMonitor(ctx context.Context, id int64) error {
	return s.WithTx(ctx, func(q *dbgen.Queries) error {
		if err := q.DeleteConfigSecretsForOwner(ctx, dbgen.DeleteConfigSecretsForOwnerParams{
			OwnerType: SecretOwnerMonitor,
			OwnerID:   id,
		}); err != nil {
			return fmt.Errorf("delete monitor secrets: %w", err)
		}
		return q.DeleteMonitor(ctx, id)
	})
}

// CountMonitors returns the total number of monitors.
func (s *Store) CountMonitors(ctx context.Context) (int64, error) {
	return s.queries.CountMonitors(ctx)
}

func monitorFromRow(row dbgen.Monitor) model.Monitor {
	return model.Monitor{
		ID:               row.ID,
		Name:             row.Name,
		Kind:             model.MonitorKind(row.Kind),
		PluginID:         row.PluginID,
		Target:           row.Target,
		Config:           unmarshalJSONObject(row.ConfigJson),
		IntervalSec:      int(row.IntervalSec),
		TimeoutSec:       int(row.TimeoutSec),
		Retries:          int(row.Retries),
		RetryIntervalSec: int(row.RetryIntervalSec),
		RemindAfterMin:   int(row.RemindAfterMin),
		ProbePolicy:      row.ProbePolicy,
		ChannelIDs:       unmarshalJSONList[int64](row.ChannelIds),
		ProbeIDs:         unmarshalJSONList[string](row.ProbeIds),
		Tags:             unmarshalJSONList[string](row.Tags),
		Enabled:          intToBool(row.Enabled),
		CreatedAt:        parseTime(row.CreatedAt),
		UpdatedAt:        parseTime(row.UpdatedAt),
	}
}

func monitorsFromRows(rows []dbgen.Monitor) []model.Monitor {
	out := make([]model.Monitor, 0, len(rows))
	for _, row := range rows {
		out = append(out, monitorFromRow(row))
	}
	return out
}

// GetPushMonitorByToken resolves the push monitor addressed by a heartbeat
// token.
func (s *Store) GetPushMonitorByToken(ctx context.Context, token string) (model.Monitor, error) {
	row, err := s.queries.GetPushMonitorByToken(ctx, token)
	if err != nil {
		return model.Monitor{}, wrapNotFound(err)
	}
	return monitorFromRow(row), nil
}
