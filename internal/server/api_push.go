package server

import (
	"net/http"
	"time"

	"github.com/bangzi-dev/bangzi/internal/store"
)

// handlePush records an external heartbeat. The token in the path is the only
// credential, so it is compared by exact match against stored push monitors
// and the response reveals nothing beyond whether the token exists.
func (s *Server) handlePush(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if token == "" {
		writeError(w, http.StatusNotFound, "unknown heartbeat token")
		return
	}

	monitor, err := s.deps.Store.GetPushMonitorByToken(r.Context(), token)
	if err != nil {
		if err == store.ErrNotFound {
			writeError(w, http.StatusNotFound, "unknown heartbeat token")
			return
		}
		writeStoreError(w, err, "monitor")
		return
	}

	if err := s.deps.Store.RecordPushPing(r.Context(), monitor.ID, time.Now().UTC(), clientIP(r)); err != nil {
		writeStoreError(w, err, "monitor")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "monitor": monitor.Name})
}
