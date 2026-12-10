package server

import (
	"github.com/bangzi-dev/bangzi/internal/metrics"
	"github.com/bangzi-dev/bangzi/internal/settings"
	"net/http"
)

// handleMetrics serves the Prometheus scrape endpoint. It is off unless an
// operator enabled it, and it always needs a bearer token: the labels carry
// monitor names, which the public status page may deliberately hide.
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	cfg, err := settings.Load(r.Context(), s.deps.Store)
	if err != nil {
		s.deps.Logger.Error("load settings for metrics", "error", err)
		writeError(w, http.StatusInternalServerError, "could not read settings")
		return
	}
	if !cfg.MetricsEnabled {
		http.NotFound(w, r)
		return
	}
	if !s.bearerAuthorised(r) {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	body, err := metrics.Render(r.Context(), s.deps.Store, s.clock())
	if err != nil {
		s.deps.Logger.Error("render metrics", "error", err)
		writeError(w, http.StatusInternalServerError, "could not render metrics")
		return
	}
	w.Header().Set("Content-Type", metrics.ContentType())
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(body)
}
