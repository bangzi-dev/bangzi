package server

import (
	"net/http"
	"strings"
)

func (s *Server) handleBrowseMarket(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Market, "the plugin market")
	if !ok {
		return
	}
	view, err := service.Browse(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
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
		writeError(w, http.StatusBadGateway, err.Error())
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
		writeError(w, http.StatusBadGateway, err.Error())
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
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}
