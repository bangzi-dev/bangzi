package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/bangzi-dev/bangzi/internal/settings"
	"github.com/bangzi-dev/bangzi/internal/statuspage"
)

// settingsView is the API shape of the settings, and it has to carry every
// field the console form posts: the request body is strict about unknown
// fields, so a field the console sends and this view lacks fails the save.
type settingsView struct {
	PluginRegistry string `json:"pluginRegistry"`
	IndexURL       string `json:"indexUrl"`
	RetentionDays  int    `json:"retentionDays"`
	Timezone       string `json:"timezone"`
	EntryPageSlug  string `json:"entryPageSlug"`
	// MetricsEnabled and IncidentRetentionDays were added to the settings after
	// the view was written and had been missing here; see the note above.
	MetricsEnabled        bool `json:"metricsEnabled"`
	IncidentRetentionDays int  `json:"incidentRetentionDays"`
	// UpdateCheckEnabled is opt-in: enabling it makes the server call
	// api.github.com, which the console says out loud next to the switch.
	UpdateCheckEnabled bool `json:"updateCheckEnabled"`
}

func toSettingsView(s settings.Settings) settingsView {
	return settingsView{
		PluginRegistry:        s.PluginRegistry,
		IndexURL:              s.IndexURL,
		RetentionDays:         s.RetentionDays,
		Timezone:              s.Timezone,
		EntryPageSlug:         s.EntryPageSlug,
		MetricsEnabled:        s.MetricsEnabled,
		IncidentRetentionDays: s.IncidentRetentionDays,
		UpdateCheckEnabled:    s.UpdateCheckEnabled,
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
	var body settingsView
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	next := settings.Settings{
		PluginRegistry:        strings.TrimSpace(body.PluginRegistry),
		IndexURL:              strings.TrimSpace(body.IndexURL),
		RetentionDays:         body.RetentionDays,
		Timezone:              strings.TrimSpace(body.Timezone),
		EntryPageSlug:         strings.TrimSpace(body.EntryPageSlug),
		MetricsEnabled:        body.MetricsEnabled,
		IncidentRetentionDays: body.IncidentRetentionDays,
		UpdateCheckEnabled:    body.UpdateCheckEnabled,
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
	if s.EntryPageSlug != "" && !statuspage.ValidSlug(s.EntryPageSlug) {
		return fmt.Errorf("entryPageSlug is not a valid status page slug")
	}
	return nil
}
