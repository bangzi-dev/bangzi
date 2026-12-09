package server

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

type announcementInput struct {
	Title     string     `json:"title"`
	Content   string     `json:"content"`
	Style     string     `json:"style"`
	Pinned    bool       `json:"pinned"`
	Active    bool       `json:"active"`
	StartedAt *time.Time `json:"startedAt"`
	EndedAt   *time.Time `json:"endedAt"`
}

type announcementView struct {
	ID           int64      `json:"id"`
	StatusPageID int64      `json:"statusPageId"`
	Title        string     `json:"title"`
	Content      string     `json:"content"`
	Style        string     `json:"style"`
	Pinned       bool       `json:"pinned"`
	Active       bool       `json:"active"`
	StartedAt    time.Time  `json:"startedAt"`
	EndedAt      *time.Time `json:"endedAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

func toAnnouncementView(a model.PageAnnouncement) announcementView {
	return announcementView{
		ID:           a.ID,
		StatusPageID: a.StatusPageID,
		Title:        a.Title,
		Content:      a.Content,
		Style:        a.Style,
		Pinned:       a.Pinned,
		Active:       a.Active,
		StartedAt:    a.StartedAt,
		EndedAt:      a.EndedAt,
		CreatedAt:    a.CreatedAt,
		UpdatedAt:    a.UpdatedAt,
	}
}

func (s *Server) handleListAnnouncements(w http.ResponseWriter, r *http.Request) {
	pageID, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.deps.Store.GetStatusPage(r.Context(), pageID); err != nil {
		writeStoreError(w, err, "status page")
		return
	}
	items, err := s.deps.Store.ListPageAnnouncements(r.Context(), pageID)
	if err != nil {
		writeStoreError(w, err, "announcements")
		return
	}
	out := make([]announcementView, 0, len(items))
	for _, item := range items {
		out = append(out, toAnnouncementView(item))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateAnnouncement(w http.ResponseWriter, r *http.Request) {
	pageID, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.deps.Store.GetStatusPage(r.Context(), pageID); err != nil {
		writeStoreError(w, err, "status page")
		return
	}

	var body announcementInput
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	announcement, err := announcementFromInput(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	announcement.StatusPageID = pageID

	created, err := s.deps.Store.CreatePageAnnouncement(r.Context(), announcement)
	if err != nil {
		writeStoreError(w, err, "announcement")
		return
	}
	writeJSON(w, http.StatusCreated, toAnnouncementView(created))
}

func (s *Server) handleUpdateAnnouncement(w http.ResponseWriter, r *http.Request) {
	pageID, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	announcementID, err := pathIDValue(r, "incidentID")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, err := s.deps.Store.GetPageAnnouncement(r.Context(), announcementID)
	if err != nil {
		writeStoreError(w, err, "announcement")
		return
	}
	if existing.StatusPageID != pageID {
		writeError(w, http.StatusNotFound, "announcement not found")
		return
	}

	var body announcementInput
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	next, err := announcementFromInput(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	next.ID = announcementID
	next.StatusPageID = pageID
	next.CreatedAt = existing.CreatedAt

	updated, err := s.deps.Store.UpdatePageAnnouncement(r.Context(), next)
	if err != nil {
		writeStoreError(w, err, "announcement")
		return
	}
	writeJSON(w, http.StatusOK, toAnnouncementView(updated))
}

func (s *Server) handleDeleteAnnouncement(w http.ResponseWriter, r *http.Request) {
	pageID, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	announcementID, err := pathIDValue(r, "incidentID")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, err := s.deps.Store.GetPageAnnouncement(r.Context(), announcementID)
	if err != nil {
		writeStoreError(w, err, "announcement")
		return
	}
	if existing.StatusPageID != pageID {
		writeError(w, http.StatusNotFound, "announcement not found")
		return
	}
	if err := s.deps.Store.DeletePageAnnouncement(r.Context(), announcementID); err != nil {
		writeStoreError(w, err, "announcement")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func announcementFromInput(in announcementInput) (model.PageAnnouncement, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return model.PageAnnouncement{}, fmt.Errorf("title is required")
	}
	if len(title) > 200 {
		return model.PageAnnouncement{}, fmt.Errorf("title must be 200 characters or fewer")
	}
	if len(in.Content) > 10000 {
		return model.PageAnnouncement{}, fmt.Errorf("content must be 10000 characters or fewer")
	}
	style := in.Style
	switch style {
	case "", model.AnnouncementInfo, model.AnnouncementWarning, model.AnnouncementDanger, model.AnnouncementSuccess:
	default:
		return model.PageAnnouncement{}, fmt.Errorf("style must be info, warning, danger or success")
	}
	if style == "" {
		style = model.AnnouncementWarning
	}

	announcement := model.PageAnnouncement{
		Title:   title,
		Content: in.Content,
		Style:   style,
		Pinned:  in.Pinned,
		Active:  in.Active,
	}
	if in.StartedAt != nil {
		announcement.StartedAt = in.StartedAt.UTC()
	}
	if in.EndedAt != nil {
		ended := in.EndedAt.UTC()
		announcement.EndedAt = &ended
	}
	if announcement.EndedAt != nil && !announcement.StartedAt.IsZero() && announcement.EndedAt.Before(announcement.StartedAt) {
		return model.PageAnnouncement{}, fmt.Errorf("endedAt must not be before startedAt")
	}
	return announcement, nil
}
