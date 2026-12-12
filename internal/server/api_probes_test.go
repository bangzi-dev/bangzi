package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// fakeProbes is a ProbeService double that records the update it was handed,
// so handler tests can pin the partial-edit contract (absent field stays nil)
// without a database.
type fakeProbes struct {
	updatedID       string
	updatedName     *string
	updatedLocation *string
	updatedEnabled  *bool
	updateCalls     int
	listWindow      string
}

func (f *fakeProbes) List(_ context.Context, window string) ([]model.ProbeSummary, error) {
	f.listWindow = window
	return []model.ProbeSummary{{Probe: model.Probe{ID: "probe-1", Name: "A", Enabled: true}, Window: "24h"}}, nil
}

func (f *fakeProbes) Trend(_ context.Context, id string, window string) (model.ProbeTrend, error) {
	if id != "probe-1" {
		return model.ProbeTrend{}, store.ErrNotFound
	}
	return model.ProbeTrend{ProbeID: id, Window: window, Bucket: "hour", Points: []model.ProbeTrendPoint{{Total: 2, OK: 1}}}, nil
}

func (f *fakeProbes) Register(context.Context, string, string) (model.Probe, string, error) {
	return model.Probe{}, "", nil
}

func (f *fakeProbes) Update(_ context.Context, id string, name, location *string, enabled *bool) (model.Probe, error) {
	f.updateCalls++
	f.updatedID, f.updatedName, f.updatedLocation, f.updatedEnabled = id, name, location, enabled
	if id != "probe-1" {
		return model.Probe{}, store.ErrNotFound
	}
	probe := model.Probe{ID: id, Name: "A", Location: "loc-a", Enabled: true}
	if name != nil {
		probe.Name = *name
	}
	if location != nil {
		probe.Location = *location
	}
	if enabled != nil {
		probe.Enabled = *enabled
	}
	return probe, nil
}

func (f *fakeProbes) Detail(_ context.Context, id string, window string) (model.ProbeDetail, error) {
	if id != "probe-1" {
		return model.ProbeDetail{}, store.ErrNotFound
	}
	return model.ProbeDetail{
		ProbeSummary: model.ProbeSummary{Probe: model.Probe{ID: id, Name: "A", Enabled: true}, AssignedMonitors: 2},
		Monitors:     []model.ProbeMonitor{{MonitorID: 7, Name: "api", Status: model.StatusUp}},
	}, nil
}

func (f *fakeProbes) Remove(context.Context, string) error { return nil }

func probeServer(t *testing.T, service ProbeService) *Server {
	t.Helper()
	return New(Dependencies{Probes: service})
}

func probeRequest(t *testing.T, handler http.HandlerFunc, method, id, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1/probes/"+id, strings.NewReader(body))
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func TestUpdateProbeTrimsAndPreservesAbsentFields(t *testing.T) {
	fake := &fakeProbes{}
	s := probeServer(t, fake)

	rec := probeRequest(t, s.handleUpdateProbe, http.MethodPut, "probe-1", `{"name":"  Renamed  "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: status %d body %s", rec.Code, rec.Body.String())
	}
	if fake.updateCalls != 1 || fake.updatedName == nil || *fake.updatedName != "Renamed" {
		t.Fatalf("service saw name=%v calls=%d, want trimmed Renamed once", fake.updatedName, fake.updateCalls)
	}
	if fake.updatedLocation != nil || fake.updatedEnabled != nil {
		t.Fatalf("absent location/enabled must stay nil, got %v/%v", fake.updatedLocation, fake.updatedEnabled)
	}
	var probe model.Probe
	if err := json.Unmarshal(rec.Body.Bytes(), &probe); err != nil || probe.Name != "Renamed" || !probe.Enabled {
		t.Fatalf("response = %+v err=%v", probe, err)
	}
}

func TestUpdateProbeRejectsBlankNameWithoutCallingService(t *testing.T) {
	fake := &fakeProbes{}
	s := probeServer(t, fake)

	rec := probeRequest(t, s.handleUpdateProbe, http.MethodPut, "probe-1", `{"name":"   "}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("blank name: status %d, want 400", rec.Code)
	}
	if fake.updateCalls != 0 {
		t.Fatal("a blank name must be rejected before the service is called")
	}
}

func TestUpdateProbeNotFound(t *testing.T) {
	s := probeServer(t, &fakeProbes{})
	rec := probeRequest(t, s.handleUpdateProbe, http.MethodPut, "probe-missing", `{"enabled":false}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing probe: status %d, want 404", rec.Code)
	}
}

func TestProbeDetailHandler(t *testing.T) {
	s := probeServer(t, &fakeProbes{})

	rec := probeRequest(t, s.handleProbeDetail, http.MethodGet, "probe-1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("detail: status %d body %s", rec.Code, rec.Body.String())
	}
	var detail model.ProbeDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if detail.ID != "probe-1" || detail.AssignedMonitors != 2 || len(detail.Monitors) != 1 || detail.Monitors[0].Name != "api" {
		t.Fatalf("detail = %+v", detail)
	}

	rec = probeRequest(t, s.handleProbeDetail, http.MethodGet, "probe-missing", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing detail: status %d, want 404", rec.Code)
	}
}

func TestProbeWindowParamValidated(t *testing.T) {
	fake := &fakeProbes{}
	s := probeServer(t, fake)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/probes?window=7d", nil)
	rec := httptest.NewRecorder()
	s.handleListProbes(rec, req)
	if rec.Code != http.StatusOK || fake.listWindow != "7d" {
		t.Fatalf("7d list: status %d window %q", rec.Code, fake.listWindow)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/probes?window=90d", nil)
	rec = httptest.NewRecorder()
	s.handleListProbes(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("90d list: status %d, want 400", rec.Code)
	}
}

func TestProbeTrendHandler(t *testing.T) {
	s := probeServer(t, &fakeProbes{})

	rec := probeRequest(t, s.handleProbeTrend, http.MethodGet, "probe-1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("trend: status %d body %s", rec.Code, rec.Body.String())
	}
	var trend model.ProbeTrend
	if err := json.Unmarshal(rec.Body.Bytes(), &trend); err != nil {
		t.Fatalf("decode trend: %v", err)
	}
	if trend.ProbeID != "probe-1" || trend.Bucket != "hour" || len(trend.Points) != 1 || trend.Points[0].Total != 2 {
		t.Fatalf("trend = %+v", trend)
	}

	rec = probeRequest(t, s.handleProbeTrend, http.MethodGet, "probe-missing", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing trend: status %d, want 404", rec.Code)
	}
}
