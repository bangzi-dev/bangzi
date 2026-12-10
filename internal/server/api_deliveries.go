package server

import (
	"net/http"
	"strconv"
)

// maxDeliveryPage bounds one page of delivery history.
const maxDeliveryPage = 200

// handleChannelDeliveries serves what a channel was actually asked to send, so
// an operator can tell a rotated webhook from a quiet night.
func (s *Server) handleChannelDeliveries(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid channel id")
		return
	}
	limit := int64(20)
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "limit must be a positive number")
			return
		}
		limit = min(parsed, maxDeliveryPage)
	}
	deliveries, err := s.deps.Store.ListNotificationDeliveries(r.Context(), id, limit)
	if err != nil {
		s.deps.Logger.Error("list notification deliveries", "channel", id, "error", err)
		writeError(w, http.StatusInternalServerError, "could not list deliveries")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deliveries": deliveries})
}
