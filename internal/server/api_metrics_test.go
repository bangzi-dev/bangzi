package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/settings"
)

func enableMetrics(t *testing.T, s *Server) {
	t.Helper()
	cfg, err := settings.Load(context.Background(), s.deps.Store)
	if err != nil {
		t.Fatalf("load settings: %v", err)
	}
	cfg.MetricsEnabled = true
	if err := cfg.Save(context.Background(), s.deps.Store); err != nil {
		t.Fatalf("save settings: %v", err)
	}
}

func scrape(t *testing.T, s *Server, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	s.handleMetrics(rec, req)
	return rec
}

func TestMetricsAreOffUntilEnabled(t *testing.T) {
	s, _ := newTokenTestServer(t)
	created := createToken(t, s, `{"name":"prometheus"}`)

	if rec := scrape(t, s, created.Token); rec.Code != http.StatusNotFound {
		t.Fatalf("a disabled endpoint must 404, got %d", rec.Code)
	}
}

func TestMetricsNeedAToken(t *testing.T) {
	s, _ := newTokenTestServer(t)
	enableMetrics(t, s)
	created := createToken(t, s, `{"name":"prometheus"}`)

	if rec := scrape(t, s, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token must 401, got %d", rec.Code)
	}
	if rec := scrape(t, s, "wrong"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("an unknown token must 401, got %d", rec.Code)
	}

	rec := scrape(t, s, created.Token)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain; version=0.0.4") {
		t.Errorf("content type = %q, want the exposition format", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"# HELP bangzi_monitor_up ",
		"# TYPE bangzi_monitors_total gauge",
		"bangzi_incidents_open ",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in\n%s", want, body)
		}
	}
}

func TestMetricsCountMonitorsWithoutLabelsForDisabledOnes(t *testing.T) {
	s, st := newTokenTestServer(t)
	enableMetrics(t, s)
	created := createToken(t, s, `{"name":"prometheus"}`)

	ctx := context.Background()
	if _, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "api", Kind: model.KindHTTP, Target: "https://example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5, Enabled: true,
	}); err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}

	rec := scrape(t, s, created.Token)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `bangzi_monitors_total{enabled="true"} 1`) {
		t.Errorf("the monitor count is missing:\n%s", rec.Body.String())
	}
}
