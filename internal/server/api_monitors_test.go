package server

import (
	"context"
	"net/http"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/checker"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/scheduler"
)

func newTestCheckServer(t *testing.T) (*Server, interface {
	ListMonitors(ctx context.Context) ([]model.Monitor, error)
}) {
	t.Helper()
	s, st := newSecretTestServer(t, testKey())
	s.deps.Scheduler = scheduler.New(st, checker.NewRegistry(), nil, nil, scheduler.Options{})
	return s, st
}

// A draft test runs the check and reports the outcome, but stores nothing:
// the monitor must not exist afterwards and no result is recorded for it.
func TestHandleTestMonitorRunsDraftWithoutSaving(t *testing.T) {
	s, st := newTestCheckServer(t)

	rec := do(t, s.handleTestMonitor, http.MethodPost, "/api/v1/monitors/test",
		`{"name":"draft","kind":"tcp","target":"127.0.0.1:1","config":{},"intervalSec":60,"timeoutSec":2,"retries":0,"retryIntervalSec":30,"remindAfterMin":0,"probePolicy":"any","channelIds":[],"probeIds":["local"],"tags":[],"enabled":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("test draft: status %d body %s", rec.Code, rec.Body.String())
	}
	outcome := decodeBody[model.CheckOutcome](t, rec)
	if outcome.OK {
		t.Fatalf("closed loopback port should not pass: %+v", outcome)
	}
	if outcome.Message == "" {
		t.Fatalf("failed draft check should explain itself: %+v", outcome)
	}

	monitors, err := st.ListMonitors(context.Background())
	if err != nil {
		t.Fatalf("list monitors: %v", err)
	}
	if len(monitors) != 0 {
		t.Fatalf("draft test persisted %d monitors, want 0", len(monitors))
	}
}

func TestHandleTestMonitorRejectsPushAndInvalidDrafts(t *testing.T) {
	s, _ := newTestCheckServer(t)

	rec := do(t, s.handleTestMonitor, http.MethodPost, "/api/v1/monitors/test",
		`{"name":"push","kind":"push","target":"","config":{},"intervalSec":60,"timeoutSec":10,"retries":0,"retryIntervalSec":30,"remindAfterMin":0,"probePolicy":"any","channelIds":[],"probeIds":["local"],"tags":[],"enabled":true}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("push draft: status %d body %s, want 400", rec.Code, rec.Body.String())
	}

	rec = do(t, s.handleTestMonitor, http.MethodPost, "/api/v1/monitors/test",
		`{"name":"bad interval","kind":"http","target":"https://example.com","config":{},"intervalSec":5,"timeoutSec":10,"retries":2,"retryIntervalSec":30,"remindAfterMin":0,"probePolicy":"any","channelIds":[],"probeIds":["local"],"tags":[],"enabled":true}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid draft: status %d body %s, want 400", rec.Code, rec.Body.String())
	}
}
