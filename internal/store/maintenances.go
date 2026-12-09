package store

import (
	"context"
	"fmt"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// CreateMaintenance stores a maintenance window with its monitors and pages.
func (s *Store) CreateMaintenance(ctx context.Context, m model.Maintenance) (model.Maintenance, error) {
	now := time.Now().UTC()
	m.CreatedAt = now
	m.UpdatedAt = now

	var id int64
	err := s.WithTx(ctx, func(q *dbgen.Queries) error {
		created, err := q.CreateMaintenance(ctx, dbgen.CreateMaintenanceParams{
			Title:       m.Title,
			Description: m.Description,
			Strategy:    m.Strategy,
			Active:      boolToInt(m.Active),
			StartAt:     fmtTime(m.StartAt),
			EndAt:       fmtTime(m.EndAt),
			Timezone:    m.Timezone,
			Recurrence:  m.Recurrence,
			Weekdays:    marshalJSONList(m.Weekdays),
			DayOfMonth:  int64(m.DayOfMonth),
			WindowStart: m.WindowStart,
			WindowEnd:   m.WindowEnd,
			CreatedAt:   fmtTime(m.CreatedAt),
			UpdatedAt:   fmtTime(m.UpdatedAt),
		})
		if err != nil {
			return fmt.Errorf("create maintenance: %w", err)
		}
		id = created
		return writeMaintenanceLinks(ctx, q, id, m)
	})
	if err != nil {
		return model.Maintenance{}, err
	}
	return s.GetMaintenance(ctx, id)
}

// GetMaintenance loads one window with its monitors and pages.
func (s *Store) GetMaintenance(ctx context.Context, id int64) (model.Maintenance, error) {
	row, err := s.queries.GetMaintenance(ctx, id)
	if err != nil {
		return model.Maintenance{}, wrapNotFound(err)
	}
	return s.hydrateMaintenance(ctx, maintenanceFromRow(row))
}

// ListMaintenances returns every window, newest first.
func (s *Store) ListMaintenances(ctx context.Context) ([]model.Maintenance, error) {
	rows, err := s.queries.ListMaintenances(ctx)
	if err != nil {
		return nil, fmt.Errorf("list maintenances: %w", err)
	}

	monitorLinks, err := s.queries.ListMaintenanceMonitorLinks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list maintenance monitors: %w", err)
	}
	pageLinks, err := s.queries.ListMaintenanceStatusPageLinks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list maintenance pages: %w", err)
	}
	monitorsByID := make(map[int64][]int64, len(rows))
	for _, link := range monitorLinks {
		monitorsByID[link.MaintenanceID] = append(monitorsByID[link.MaintenanceID], link.MonitorID)
	}
	pagesByID := make(map[int64][]int64, len(rows))
	for _, link := range pageLinks {
		pagesByID[link.MaintenanceID] = append(pagesByID[link.MaintenanceID], link.StatusPageID)
	}

	out := make([]model.Maintenance, 0, len(rows))
	for _, row := range rows {
		maintenance := maintenanceFromRow(row)
		maintenance.MonitorIDs = monitorsByID[maintenance.ID]
		maintenance.StatusPageIDs = pagesByID[maintenance.ID]
		out = append(out, maintenance)
	}
	return out, nil
}

// UpdateMaintenance overwrites a window and replaces its links.
func (s *Store) UpdateMaintenance(ctx context.Context, m model.Maintenance) (model.Maintenance, error) {
	m.UpdatedAt = time.Now().UTC()
	err := s.WithTx(ctx, func(q *dbgen.Queries) error {
		if err := q.UpdateMaintenance(ctx, dbgen.UpdateMaintenanceParams{
			Title:       m.Title,
			Description: m.Description,
			Strategy:    m.Strategy,
			Active:      boolToInt(m.Active),
			StartAt:     fmtTime(m.StartAt),
			EndAt:       fmtTime(m.EndAt),
			Timezone:    m.Timezone,
			Recurrence:  m.Recurrence,
			Weekdays:    marshalJSONList(m.Weekdays),
			DayOfMonth:  int64(m.DayOfMonth),
			WindowStart: m.WindowStart,
			WindowEnd:   m.WindowEnd,
			UpdatedAt:   fmtTime(m.UpdatedAt),
			ID:          m.ID,
		}); err != nil {
			return fmt.Errorf("update maintenance: %w", err)
		}
		if err := q.DeleteMaintenanceMonitors(ctx, m.ID); err != nil {
			return fmt.Errorf("clear maintenance monitors: %w", err)
		}
		if err := q.DeleteMaintenanceStatusPages(ctx, m.ID); err != nil {
			return fmt.Errorf("clear maintenance pages: %w", err)
		}
		return writeMaintenanceLinks(ctx, q, m.ID, m)
	})
	if err != nil {
		return model.Maintenance{}, err
	}
	return s.GetMaintenance(ctx, m.ID)
}

// DeleteMaintenance removes a window and its links.
func (s *Store) DeleteMaintenance(ctx context.Context, id int64) error {
	return s.queries.DeleteMaintenance(ctx, id)
}

// ListActiveMaintenances returns the windows running at an instant. A window
// is cheap to evaluate, so the whole set is walked rather than encoded in SQL.
func (s *Store) ListActiveMaintenances(ctx context.Context, at time.Time) ([]model.Maintenance, error) {
	all, err := s.ListMaintenances(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]model.Maintenance, 0, len(all))
	for _, maintenance := range all {
		if maintenance.Covers(at) {
			out = append(out, maintenance)
		}
	}
	return out, nil
}

// MonitorUnderMaintenance reports whether a monitor is inside a running
// window. The links narrow the set to the windows that actually cover the
// monitor; whether one is running depends on the recurrence and can only be
// decided in Go, so the rows are read and evaluated here.
func (s *Store) MonitorUnderMaintenance(ctx context.Context, monitorID int64, at time.Time) (bool, error) {
	rows, err := s.queries.ListActiveMaintenancesForMonitor(ctx, monitorID)
	if err != nil {
		return false, fmt.Errorf("list maintenance windows for monitor %d: %w", monitorID, err)
	}
	for _, row := range rows {
		if maintenanceFromRow(row).Covers(at) {
			return true, nil
		}
	}
	return false, nil
}

func (s *Store) hydrateMaintenance(ctx context.Context, m model.Maintenance) (model.Maintenance, error) {
	monitors, err := s.queries.ListMaintenanceMonitors(ctx, m.ID)
	if err != nil {
		return model.Maintenance{}, fmt.Errorf("list maintenance monitors: %w", err)
	}
	pages, err := s.queries.ListMaintenanceStatusPages(ctx, m.ID)
	if err != nil {
		return model.Maintenance{}, fmt.Errorf("list maintenance pages: %w", err)
	}
	m.MonitorIDs = monitors
	m.StatusPageIDs = pages
	return m, nil
}

func writeMaintenanceLinks(ctx context.Context, q *dbgen.Queries, id int64, m model.Maintenance) error {
	for _, monitorID := range m.MonitorIDs {
		if err := q.CreateMaintenanceMonitor(ctx, dbgen.CreateMaintenanceMonitorParams{
			MaintenanceID: id,
			MonitorID:     monitorID,
		}); err != nil {
			return fmt.Errorf("attach monitor %d to maintenance: %w", monitorID, err)
		}
	}
	for _, pageID := range m.StatusPageIDs {
		if err := q.CreateMaintenanceStatusPage(ctx, dbgen.CreateMaintenanceStatusPageParams{
			MaintenanceID: id,
			StatusPageID:  pageID,
		}); err != nil {
			return fmt.Errorf("attach status page %d to maintenance: %w", pageID, err)
		}
	}
	return nil
}

func maintenanceFromRow(row dbgen.Maintenance) model.Maintenance {
	return model.Maintenance{
		ID:          row.ID,
		Title:       row.Title,
		Description: row.Description,
		Strategy:    row.Strategy,
		Active:      intToBool(row.Active),
		StartAt:     parseTime(row.StartAt),
		EndAt:       parseTime(row.EndAt),
		Timezone:    row.Timezone,
		Recurrence:  row.Recurrence,
		Weekdays:    unmarshalJSONList[int](row.Weekdays),
		DayOfMonth:  int(row.DayOfMonth),
		WindowStart: row.WindowStart,
		WindowEnd:   row.WindowEnd,
		CreatedAt:   parseTime(row.CreatedAt),
		UpdatedAt:   parseTime(row.UpdatedAt),
	}
}
