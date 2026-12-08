package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/bangzi-dev/bangzi/internal/plugin/market"
)

// writeMarketError reports a market failure, keeping the classification a
// typed index error carries. The bare {"error": ...} envelope is all a browser
// can act on otherwise, and it turns two candidate URLs into a wall of text.
func writeMarketError(w http.ResponseWriter, status int, err error) {
	var indexErr *market.IndexError
	if !errors.As(err, &indexErr) {
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, status, map[string]any{
		"error":    err.Error(),
		"code":     string(indexErr.Code),
		"attempts": indexErr.Attempts,
	})
}

func (s *Server) handleBrowseMarket(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Market, "the plugin market")
	if !ok {
		return
	}
	view, err := service.Browse(r.Context())
	if err != nil {
		writeMarketError(w, http.StatusBadGateway, err)
		return
	}
	if view.Plugins == nil {
		view.Plugins = []MarketEntry{}
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleInstallPlugin(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Market, "the plugin market")
	if !ok {
		return
	}
	var body struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.ID) == "" {
		writeError(w, http.StatusBadRequest, "id is required")
		return
	}

	result, err := service.Install(r.Context(), body.ID, body.Version)
	if err != nil {
		writeMarketError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) handleUpgradePlugin(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Market, "the plugin market")
	if !ok {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.ID) == "" {
		writeError(w, http.StatusBadRequest, "id is required")
		return
	}

	result, err := service.Upgrade(r.Context(), body.ID)
	if err != nil {
		writeMarketError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleRollbackPlugin(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Market, "the plugin market")
	if !ok {
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.ID) == "" {
		writeError(w, http.StatusBadRequest, "id is required")
		return
	}

	result, err := service.Rollback(r.Context(), body.ID)
	if err != nil {
		writeMarketError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
