package server

import (
	"net/http"
)

// iconCSP blocks script execution while leaving a styled SVG able to render. An
// <img> already runs an SVG in the browser's non-scripting mode, but this URL can
// also be navigated to or framed, where an SVG is an active document.
const iconCSP = "default-src 'none'; style-src 'unsafe-inline'"

func (s *Server) handlePluginIcon(w http.ResponseWriter, r *http.Request) {
	service, ok := requireService(w, s.deps.Plugins, "the plugin runtime")
	if !ok {
		return
	}
	id := r.PathValue("id")
	payload, contentType, err := service.Icon(r.Context(), id)
	if err != nil {
		// An icon is decoration, so every failure is a plain 404 that the console
		// turns into a placeholder; nothing about the plugin is leaked. no-store
		// matters because a cached 404 would outlive the install that supplies the
		// image, leaving the placeholder on screen until a hard reload.
		w.Header().Set("Cache-Control", "no-store")
		s.deps.Logger.Debug("plugin icon unavailable", "plugin", id, "error", err)
		http.NotFound(w, r)
		return
	}
	// The content type comes from the file extension alone, so a plugin cannot
	// choose what the browser is told about its own bytes.
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", iconCSP)
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Write(payload)
}
