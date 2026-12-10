package server

import (
	"context"
	"net/http"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/settings"
)

// The update check is the one setting that changes what the server sends to a
// third party, so it has to survive the round trip a console save makes: the
// form posts every field, and a dropped flag would silently opt everyone in or
// out depending on which way it defaults.
func TestSettingsRoundTripIncludesTheUpdateCheck(t *testing.T) {
	s := newDevAuthServer(t, true, true)

	_, before := get(t, s, "/api/v1/settings")
	if before["updateCheckEnabled"] != false {
		t.Errorf("default updateCheckEnabled = %v, want false", before["updateCheckEnabled"])
	}

	body := `{"pluginRegistry":"https://registry.npmjs.org","indexUrl":"https://example.invalid/registry.json","retentionDays":30,"timezone":"UTC","entryPageSlug":"","metricsEnabled":true,"incidentRetentionDays":7,"updateCheckEnabled":true}`
	rec := do(t, s.handleUpdateSettings, http.MethodPut, "/api/v1/settings", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}

	_, after := get(t, s, "/api/v1/settings")
	if after["updateCheckEnabled"] != true {
		t.Errorf("after save updateCheckEnabled = %v, want true", after["updateCheckEnabled"])
	}
	// Every field the console form posts has to survive the view it is decoded
	// into, not just the one this change is about.
	if after["metricsEnabled"] != true {
		t.Errorf("after save metricsEnabled = %v, want true", after["metricsEnabled"])
	}
	if after["incidentRetentionDays"] != float64(7) {
		t.Errorf("after save incidentRetentionDays = %v, want 7", after["incidentRetentionDays"])
	}

	// And it is stored, not just echoed: a restart reads it back through the
	// settings package.
	current, err := settings.Load(context.Background(), s.deps.Store)
	if err != nil {
		t.Fatalf("load settings: %v", err)
	}
	if !current.UpdateCheckEnabled {
		t.Error("the stored settings lost updateCheckEnabled")
	}
}
