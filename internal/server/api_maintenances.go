package server

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

type maintenanceInput struct {
	Title         string     `json:"title"`
	Description   string     `json:"description"`
	Strategy      string     `json:"strategy"`
	Active        bool       `json:"active"`
	StartAt       *time.Time `json:"startAt"`
	EndAt         *time.Time `json:"endAt"`
	Timezone      string     `json:"timezone"`
	Recurrence    string     `json:"recurrence"`
	Weekdays      []int      `json:"weekdays"`
	DayOfMonth    int        `json:"dayOfMonth"`
	WindowStart   string     `json:"windowStart"`
	WindowEnd     string     `json:"windowEnd"`
	MonitorIDs    []int64    `json:"monitorIds"`
	StatusPageIDs []int64    `json:"statusPageIds"`
}

type maintenanceView struct {
	ID            int64      `json:"id"`
	Title         string     `json:"title"`
	Description   string     `json:"description"`
	Strategy      string     `json:"strategy"`
	Active        bool       `json:"active"`
	Running       bool       `json:"running"`
	StartAt       *time.Time `json:"startAt,omitempty"`
	EndAt         *time.Time `json:"endAt,omitempty"`
	Timezone      string     `json:"timezone"`
	Recurrence    string     `json:"recurrence"`
	Weekdays      []int      `json:"weekdays"`
	DayOfMonth    int        `json:"dayOfMonth"`
	WindowStart   string     `json:"windowStart"`
	WindowEnd     string     `json:"windowEnd"`
	MonitorIDs    []int64    `json:"monitorIds"`
	StatusPageIDs []int64    `json:"statusPageIds"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

func toMaintenanceView(m model.Maintenance, now time.Time) maintenanceView {
	view := maintenanceView{
		ID:            m.ID,
		Title:         m.Title,
		Description:   m.Description,
		Strategy:      m.Strategy,
		Active:        m.Active,
		Running:       m.Covers(now),
		Timezone:      m.Timezone,
		Recurrence:    m.Recurrence,
		Weekdays:      m.Weekdays,
		DayOfMonth:    m.DayOfMonth,
		WindowStart:   m.WindowStart,
		WindowEnd:     m.WindowEnd,
		MonitorIDs:    m.MonitorIDs,
		StatusPageIDs: m.StatusPageIDs,
		CreatedAt:     m.CreatedAt,
		UpdatedAt:     m.UpdatedAt,
	}
	if !m.StartAt.IsZero() {
		view.StartAt = &m.StartAt
	}
	if !m.EndAt.IsZero() {
		view.EndAt = &m.EndAt
	}
	if view.Weekdays == nil {
		view.Weekdays = []int{}
	}
	if view.MonitorIDs == nil {
		view.MonitorIDs = []int64{}
	}
	if view.StatusPageIDs == nil {
		view.StatusPageIDs = []int64{}
	}
	return view
}

func (s *Server) handleListMaintenances(w http.ResponseWriter, r *http.Request) {
	items, err := s.deps.Store.ListMaintenances(r.Context())
	if err != nil {
		writeStoreError(w, err, "maintenances")
		return
	}
	now := time.Now().UTC()
	out := make([]maintenanceView, 0, len(items))
	for _, item := range items {
		out = append(out, toMaintenanceView(item, now))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetMaintenance(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	maintenance, err := s.deps.Store.GetMaintenance(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "maintenance")
		return
	}
	writeJSON(w, http.StatusOK, toMaintenanceView(maintenance, time.Now().UTC()))
}

func (s *Server) handleCreateMaintenance(w http.ResponseWriter, r *http.Request) {
	var body maintenanceInput
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	maintenance, err := s.maintenanceFromInput(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := s.deps.Store.CreateMaintenance(r.Context(), maintenance)
	if err != nil {
		writeStoreError(w, err, "maintenance")
		return
	}
	writeJSON(w, http.StatusCreated, toMaintenanceView(created, time.Now().UTC()))
}

func (s *Server) handleUpdateMaintenance(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.deps.Store.GetMaintenance(r.Context(), id); err != nil {
		writeStoreError(w, err, "maintenance")
		return
	}

	var body maintenanceInput
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	maintenance, err := s.maintenanceFromInput(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	maintenance.ID = id

	updated, err := s.deps.Store.UpdateMaintenance(r.Context(), maintenance)
	if err != nil {
		writeStoreError(w, err, "maintenance")
		return
	}
	writeJSON(w, http.StatusOK, toMaintenanceView(updated, time.Now().UTC()))
}

func (s *Server) handleDeleteMaintenance(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.deps.Store.GetMaintenance(r.Context(), id); err != nil {
		writeStoreError(w, err, "maintenance")
		return
	}
	if err := s.deps.Store.DeleteMaintenance(r.Context(), id); err != nil {
		writeStoreError(w, err, "maintenance")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) maintenanceFromInput(ctx context.Context, in maintenanceInput) (model.Maintenance, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return model.Maintenance{}, fmt.Errorf("title is required")
	}
	if len(title) > 200 {
		return model.Maintenance{}, fmt.Errorf("title must be 200 characters or fewer")
	}
	if len(in.Description) > 5000 {
		return model.Maintenance{}, fmt.Errorf("description must be 5000 characters or fewer")
	}

	maintenance := model.Maintenance{
		Title:         title,
		Description:   in.Description,
		Strategy:      in.Strategy,
		Active:        in.Active,
		Timezone:      strings.TrimSpace(in.Timezone),
		Recurrence:    in.Recurrence,
		Weekdays:      in.Weekdays,
		DayOfMonth:    in.DayOfMonth,
		WindowStart:   strings.TrimSpace(in.WindowStart),
		WindowEnd:     strings.TrimSpace(in.WindowEnd),
		MonitorIDs:    in.MonitorIDs,
		StatusPageIDs: in.StatusPageIDs,
	}
	if in.StartAt != nil {
		maintenance.StartAt = in.StartAt.UTC()
	}
	if in.EndAt != nil {
		maintenance.EndAt = in.EndAt.UTC()
	}

	switch maintenance.Strategy {
	case model.MaintenanceManual:
	case model.MaintenanceSingle:
		if maintenance.StartAt.IsZero() || maintenance.EndAt.IsZero() {
			return model.Maintenance{}, fmt.Errorf("a single maintenance needs a start and an end")
		}
		if !maintenance.StartAt.Before(maintenance.EndAt) {
			return model.Maintenance{}, fmt.Errorf("startAt must be before endAt")
		}
	case model.MaintenanceRecurring:
		if !model.ValidTimezone(maintenance.Timezone) {
			return model.Maintenance{}, fmt.Errorf("timezone must be a valid IANA timezone")
		}
		if !validClock(maintenance.WindowStart) || !validClock(maintenance.WindowEnd) {
			return model.Maintenance{}, fmt.Errorf("windowStart and windowEnd must be HH:MM")
		}
		switch maintenance.Recurrence {
		case model.RecurrenceDaily:
		case model.RecurrenceWeekly:
			if len(maintenance.Weekdays) == 0 {
				return model.Maintenance{}, fmt.Errorf("a weekly maintenance needs at least one weekday")
			}
			for _, day := range maintenance.Weekdays {
				if day < 0 || day > 6 {
					return model.Maintenance{}, fmt.Errorf("weekdays must be between 0 (Sunday) and 6 (Saturday)")
				}
			}
		case model.RecurrenceMonthly:
			if maintenance.DayOfMonth < 1 || maintenance.DayOfMonth > 31 {
				return model.Maintenance{}, fmt.Errorf("dayOfMonth must be between 1 and 31")
			}
		default:
			return model.Maintenance{}, fmt.Errorf("recurrence must be daily, weekly or monthly")
		}
		if !maintenance.StartAt.IsZero() && !maintenance.EndAt.IsZero() && !maintenance.StartAt.Before(maintenance.EndAt) {
			return model.Maintenance{}, fmt.Errorf("startAt must be before endAt")
		}
	default:
		return model.Maintenance{}, fmt.Errorf("strategy must be manual, single or recurring")
	}

	if err := s.validateMaintenanceLinks(ctx, maintenance); err != nil {
		return model.Maintenance{}, err
	}
	return maintenance, nil
}

func (s *Server) validateMaintenanceLinks(ctx context.Context, m model.Maintenance) error {
	if len(m.MonitorIDs) > 0 {
		monitors, err := s.deps.Store.ListMonitors(ctx)
		if err != nil {
			return fmt.Errorf("validate monitors: %w", err)
		}
		known := make(map[int64]struct{}, len(monitors))
		for _, monitor := range monitors {
			known[monitor.ID] = struct{}{}
		}
		for _, id := range m.MonitorIDs {
			if _, ok := known[id]; !ok {
				return fmt.Errorf("unknown monitor %d", id)
			}
		}
	}
	if len(m.StatusPageIDs) > 0 {
		pages, err := s.deps.Store.ListStatusPages(ctx)
		if err != nil {
			return fmt.Errorf("validate status pages: %w", err)
		}
		known := make(map[int64]struct{}, len(pages))
		for _, page := range pages {
			known[page.ID] = struct{}{}
		}
		for _, id := range m.StatusPageIDs {
			if _, ok := known[id]; !ok {
				return fmt.Errorf("unknown status page %d", id)
			}
		}
	}
	return nil
}

func validClock(value string) bool {
	parts := strings.Split(value, ":")
	if len(parts) != 2 {
		return false
	}
	hours, err := strconv.Atoi(parts[0])
	if err != nil || hours < 0 || hours > 23 {
		return false
	}
	minutes, err := strconv.Atoi(parts[1])
	if err != nil || minutes < 0 || minutes > 59 {
		return false
	}
	return true
}
