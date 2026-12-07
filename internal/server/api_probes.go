package server

import (
	"net/http"
	"strings"
)

func (s *Server) handleListProbes(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Probes, "probe management")
	if !ok {
		return
	}
	probes, err := service.List(r.Context())
	if err != nil {
		writeStoreError(w, err, "probes")
		return
	}
	writeJSON(w, http.StatusOK, probes)
}

func (s *Server) handleRegisterProbe(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Probes, "probe management")
	if !ok {
		return
	}
	var body struct {
		Name     string `json:"name"`
		Location string `json:"location"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	probe, token, err := service.Register(r.Context(), strings.TrimSpace(body.Name), strings.TrimSpace(body.Location))
	if err != nil {
		writeStoreError(w, err, "probe")
		return
	}
	// The token is shown exactly once; only its hash is stored.
	writeJSON(w, http.StatusCreated, map[string]any{"probe": probe, "token": token})
}

func (s *Server) handleDeleteProbe(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Probes, "probe management")
	if !ok {
		return
	}
	if err := service.Remove(r.Context(), r.PathValue("id")); err != nil {
		writeStoreError(w, err, "probe")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
