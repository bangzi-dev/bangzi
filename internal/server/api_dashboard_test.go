package server

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

// A state left behind by a location the monitor is no longer attached to
// must not appear on the card — the console would read the monitor down or
// degraded forever. The card carries only the bound locations, the same set
// the uptime sums use.
func TestDashboardStatesExcludeDetachedProbes(t *testing.T) {
	s, st := newSecretTestServer(t, testKey())
	ctx := context.Background()

	monitorID, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "api", Kind: model.KindHTTP, Target: "https://example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{model.LocalProbeID}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}

	now := time.Now().UTC()
	for _, state := range []model.MonitorState{
		{MonitorID: monitorID, ProbeID: model.LocalProbeID, Status: model.StatusUp, LastCheckAt: &now},
		{MonitorID: monitorID, ProbeID: "probe-detached", Status: model.StatusDown, LastCheckAt: &now},
	} {
		if err := st.UpsertMonitorState(ctx, state); err != nil {
			t.Fatalf("seed state %s: %v", state.ProbeID, err)
		}
	}

	rec := do(t, s.handleDashboard, http.MethodGet, "/api/v1/dashboard", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard: status %d body %s", rec.Code, rec.Body.String())
	}
	dash := decodeBody[dashboardResponse](t, rec)
	if len(dash.Monitors) != 1 {
		t.Fatalf("monitors = %d, want 1", len(dash.Monitors))
	}
	states := dash.Monitors[0].States
	if len(states) != 1 || states[0].ProbeID != model.LocalProbeID {
		t.Fatalf("states = %+v, want only the local location", states)
	}
}
