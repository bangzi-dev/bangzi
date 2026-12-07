package server

import (
	"net/http"
)

func (s *Server) handleListPlugins(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Plugins, "the plugin runtime")
	if !ok {
		return
	}
	plugins, err := service.List(r.Context())
	if err != nil {
		writeStoreError(w, err, "plugins")
		return
	}
	if plugins == nil {
		plugins = []PluginView{}
	}
	writeJSON(w, http.StatusOK, plugins)
}

func (s *Server) handleGetPlugin(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Plugins, "the plugin runtime")
	if !ok {
		return
	}
	id := r.PathValue("id")
	detail, err := service.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "plugin")
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleSetPluginEnabled(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Plugins, "the plugin runtime")
	if !ok {
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id := r.PathValue("id")
	if err := service.SetEnabled(r.Context(), id, body.Enabled); err != nil {
		writeStoreError(w, err, "plugin")
		return
	}
	detail, err := service.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "plugin")
		return
	}
	writeJSON(w, http.StatusOK, detail.PluginView)
}

func (s *Server) handleUninstallPlugin(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Plugins, "the plugin runtime")
	if !ok {
		return
	}
	if err := service.Uninstall(r.Context(), r.PathValue("id")); err != nil {
		writeStoreError(w, err, "plugin")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
