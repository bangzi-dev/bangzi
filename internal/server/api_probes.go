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

func (s *Server) handleProbeDetail(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Probes, "probe management")
	if !ok {
		return
	}
	detail, err := service.Detail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err, "probe")
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleUpdateProbe applies a partial edit: fields absent from the body keep
// their stored values, so a caller renaming a probe cannot accidentally
// disable it by omitting "enabled". A name that is sent must be non-empty
// after trimming, as at registration.
func (s *Server) handleUpdateProbe(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Probes, "probe management")
	if !ok {
		return
	}
	var body struct {
		Name     *string `json:"name"`
		Location *string `json:"location"`
		Enabled  *bool   `json:"enabled"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.Name != nil {
		trimmed := strings.TrimSpace(*body.Name)
		if trimmed == "" {
			writeError(w, http.StatusBadRequest, "name is required")
			return
		}
		body.Name = &trimmed
	}
	if body.Location != nil {
		trimmed := strings.TrimSpace(*body.Location)
		body.Location = &trimmed
	}
	probe, err := service.Update(r.Context(), r.PathValue("id"), body.Name, body.Location, body.Enabled)
	if err != nil {
		writeStoreError(w, err, "probe")
		return
	}
	writeJSON(w, http.StatusOK, probe)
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
