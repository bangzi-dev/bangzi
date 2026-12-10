package store

import (
	"context"
	"fmt"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// GetMonitorVerdict loads the combined status of a monitor's locations.
func (s *Store) GetMonitorVerdict(ctx context.Context, monitorID int64) (model.MonitorVerdict, error) {
	row, err := s.queries.GetMonitorVerdict(ctx, monitorID)
	if err != nil {
		return model.MonitorVerdict{}, wrapNotFound(err)
	}
	return model.MonitorVerdict{
		MonitorID:  row.MonitorID,
		Status:     model.MonitorStatus(row.Status),
		Since:      parseTime(row.Since),
		DownProbes: unmarshalJSONList[string](row.DownProbes),
		UpdatedAt:  parseTime(row.UpdatedAt),
	}, nil
}

// SaveMonitorVerdict stores the combined status after a change.
func (s *Store) SaveMonitorVerdict(ctx context.Context, verdict model.MonitorVerdict) error {
	if err := s.queries.UpsertMonitorVerdict(ctx, dbgen.UpsertMonitorVerdictParams{
		MonitorID:  verdict.MonitorID,
		Status:     string(verdict.Status),
		Since:      fmtTime(verdict.Since),
		DownProbes: marshalJSONList(verdict.DownProbes),
		UpdatedAt:  fmtTime(time.Now().UTC()),
	}); err != nil {
		return fmt.Errorf("save monitor verdict: %w", err)
	}
	return nil
}
