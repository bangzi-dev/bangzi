package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/bangzi-dev/bangzi/internal/settings"
)

// settingsView is the API shape of the settings. The status page password is
// write-only: it is never echoed back, so reading it always yields "".
type settingsView struct {
	PluginRegistry     string `json:"pluginRegistry"`
	IndexURL           string `json:"indexUrl"`
	RetentionDays      int    `json:"retentionDays"`
	Timezone           string `json:"timezone"`
	StatusPageEnabled  bool   `json:"statusPageEnabled"`
	StatusPagePassword string `json:"statusPagePassword"`
	AllowIndexing      bool   `json:"allowIndexing"`
	ActiveTheme        string `json:"activeTheme"`
}

func toSettingsView(s settings.Settings) settingsView {
	return settingsView{
		PluginRegistry:    s.PluginRegistry,
		IndexURL:          s.IndexURL,
		RetentionDays:     s.RetentionDays,
		Timezone:          s.Timezone,
		StatusPageEnabled: s.StatusPageEnabled,
		AllowIndexing:     s.AllowIndexing,
		ActiveTheme:       s.ActiveTheme,
	}
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	current, err := settings.Load(r.Context(), s.deps.Store)
	if err != nil {
		writeStoreError(w, err, "settings")
		return
	}
	writeJSON(w, http.StatusOK, toSettingsView(current))
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	current, err := settings.Load(r.Context(), s.deps.Store)
	if err != nil {
		writeStoreError(w, err, "settings")
		return
	}

	var body settingsView
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	next := settings.Settings{
		PluginRegistry:    strings.TrimSpace(body.PluginRegistry),
		IndexURL:          strings.TrimSpace(body.IndexURL),
		RetentionDays:     body.RetentionDays,
		Timezone:          strings.TrimSpace(body.Timezone),
		StatusPageEnabled: body.StatusPageEnabled,
		AllowIndexing:     body.AllowIndexing,
		ActiveTheme:       strings.TrimSpace(body.ActiveTheme),
		// An empty password on save means "keep the stored one".
		StatusPagePassword: current.StatusPagePassword,
	}
	if body.StatusPagePassword != "" {
		next.StatusPagePassword = body.StatusPagePassword
	}

	if err := validateSettings(next); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := next.Save(r.Context(), s.deps.Store); err != nil {
		writeStoreError(w, err, "settings")
		return
	}
	writeJSON(w, http.StatusOK, toSettingsView(next))
}

func validateSettings(s settings.Settings) error {
	if !strings.HasPrefix(s.PluginRegistry, "http://") && !strings.HasPrefix(s.PluginRegistry, "https://") {
		return fmt.Errorf("pluginRegistry must be an http or https URL")
	}
	if !strings.HasPrefix(s.IndexURL, "http://") && !strings.HasPrefix(s.IndexURL, "https://") {
		return fmt.Errorf("indexUrl must be an http or https URL")
	}
	if s.RetentionDays < 1 || s.RetentionDays > 3650 {
		return fmt.Errorf("retentionDays must be between 1 and 3650")
	}
	if s.Timezone == "" {
		return fmt.Errorf("timezone is required")
	}
	return nil
}
