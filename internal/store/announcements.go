package store

import (
	"context"
	"fmt"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// CreatePageAnnouncement writes an announcement on a page.
func (s *Store) CreatePageAnnouncement(ctx context.Context, a model.PageAnnouncement) (model.PageAnnouncement, error) {
	now := time.Now().UTC()
	if a.StartedAt.IsZero() {
		a.StartedAt = now
	}
	a.CreatedAt = now
	a.UpdatedAt = now
	if a.Style == "" {
		a.Style = model.AnnouncementWarning
	}

	id, err := s.queries.CreatePageIncident(ctx, dbgen.CreatePageIncidentParams{
		StatusPageID: a.StatusPageID,
		Title:        a.Title,
		Content:      a.Content,
		Style:        a.Style,
		Pinned:       boolToInt(a.Pinned),
		Active:       boolToInt(a.Active),
		StartedAt:    fmtTime(a.StartedAt),
		EndedAt:      fmtTimePtr(a.EndedAt),
		CreatedAt:    fmtTime(a.CreatedAt),
		UpdatedAt:    fmtTime(a.UpdatedAt),
	})
	if err != nil {
		return model.PageAnnouncement{}, fmt.Errorf("create announcement: %w", err)
	}
	return s.GetPageAnnouncement(ctx, id)
}

// GetPageAnnouncement loads one announcement.
func (s *Store) GetPageAnnouncement(ctx context.Context, id int64) (model.PageAnnouncement, error) {
	row, err := s.queries.GetPageIncident(ctx, id)
	if err != nil {
		return model.PageAnnouncement{}, wrapNotFound(err)
	}
	return announcementFromRow(row), nil
}

// ListPageAnnouncements returns the announcements of a page, pinned first.
func (s *Store) ListPageAnnouncements(ctx context.Context, pageID int64) ([]model.PageAnnouncement, error) {
	rows, err := s.queries.ListPageIncidents(ctx, pageID)
	if err != nil {
		return nil, fmt.Errorf("list announcements: %w", err)
	}
	out := make([]model.PageAnnouncement, 0, len(rows))
	for _, row := range rows {
		out = append(out, announcementFromRow(row))
	}
	return out, nil
}

// ListEndedPageAnnouncementsBefore returns the announcements of a page that
// have ended, newest first, walking backwards from a cursor.
func (s *Store) ListEndedPageAnnouncementsBefore(ctx context.Context, pageID int64, before time.Time, limit int64) ([]model.PageAnnouncement, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.queries.ListEndedPageIncidentsBefore(ctx, dbgen.ListEndedPageIncidentsBeforeParams{
		StatusPageID: pageID,
		StartedAt:    fmtTime(before),
		Limit:        limit,
	})
	if err != nil {
		return nil, fmt.Errorf("list ended announcements: %w", err)
	}
	out := make([]model.PageAnnouncement, 0, len(rows))
	for _, row := range rows {
		out = append(out, announcementFromRow(row))
	}
	return out, nil
}

// UpdatePageAnnouncement overwrites an announcement.
func (s *Store) UpdatePageAnnouncement(ctx context.Context, a model.PageAnnouncement) (model.PageAnnouncement, error) {
	a.UpdatedAt = time.Now().UTC()
	if err := s.queries.UpdatePageIncident(ctx, dbgen.UpdatePageIncidentParams{
		Title:     a.Title,
		Content:   a.Content,
		Style:     a.Style,
		Pinned:    boolToInt(a.Pinned),
		Active:    boolToInt(a.Active),
		StartedAt: fmtTime(a.StartedAt),
		EndedAt:   fmtTimePtr(a.EndedAt),
		UpdatedAt: fmtTime(a.UpdatedAt),
		ID:        a.ID,
	}); err != nil {
		return model.PageAnnouncement{}, fmt.Errorf("update announcement: %w", err)
	}
	return s.GetPageAnnouncement(ctx, a.ID)
}

// DeletePageAnnouncement removes an announcement.
func (s *Store) DeletePageAnnouncement(ctx context.Context, id int64) error {
	return s.queries.DeletePageIncident(ctx, id)
}

func announcementFromRow(row dbgen.StatusPageIncident) model.PageAnnouncement {
	return model.PageAnnouncement{
		ID:           row.ID,
		StatusPageID: row.StatusPageID,
		Title:        row.Title,
		Content:      row.Content,
		Style:        row.Style,
		Pinned:       intToBool(row.Pinned),
		Active:       intToBool(row.Active),
		StartedAt:    parseTime(row.StartedAt),
		EndedAt:      parseTimePtr(row.EndedAt),
		CreatedAt:    parseTime(row.CreatedAt),
		UpdatedAt:    parseTime(row.UpdatedAt),
	}
}
