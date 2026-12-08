package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/plugin/market"
)

// fakeMarket returns a canned failure from whichever operation is exercised.
type fakeMarket struct {
	browseErr    error
	browseView   MarketView
	operationErr error
}

func (f fakeMarket) Browse(context.Context) (MarketView, error) {
	return f.browseView, f.browseErr
}
func (f fakeMarket) Install(context.Context, string, string) (InstallResult, error) {
	return InstallResult{}, f.operationErr
}
func (f fakeMarket) Upgrade(context.Context, string) (InstallResult, error) {
	return InstallResult{}, f.operationErr
}
func (f fakeMarket) Rollback(context.Context, string) (InstallResult, error) {
	return InstallResult{}, f.operationErr
}

func marketErrorBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("the error body must be JSON: %v (%s)", err, rec.Body.String())
	}
	return body
}

// TestMarketErrorKeepsTheIndexClassification is what lets the UI say "the
// index address returned 404" instead of pasting two URLs at the operator.
func TestMarketErrorKeepsTheIndexClassification(t *testing.T) {
	failure := &market.IndexError{
		Code: market.ReasonNotFound,
		Attempts: []market.IndexAttempt{
			{URL: "https://cdn.example.test/registry.json", Reason: market.ReasonNotFound, Status: http.StatusNotFound},
			{URL: "https://raw.example.test/registry.json", Reason: market.ReasonServerError, Status: http.StatusBadGateway},
		},
	}

	s := New(Dependencies{Market: fakeMarket{browseErr: failure}})
	rec := do(t, s.handleBrowseMarket, http.MethodGet, "/api/v1/market", "")

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	body := marketErrorBody(t, rec)
	if body["code"] != string(market.ReasonNotFound) {
		t.Errorf("code = %v, want %q", body["code"], market.ReasonNotFound)
	}
	if _, ok := body["error"].(string); !ok {
		t.Error("the plain error message must survive for older clients")
	}
	raw, _ := json.Marshal(body["attempts"])
	var attempts []market.IndexAttempt
	if err := json.Unmarshal(raw, &attempts); err != nil {
		t.Fatalf("attempts = %v", body["attempts"])
	}
	if len(attempts) != 2 {
		t.Fatalf("attempts = %d, want 2", len(attempts))
	}
	if attempts[0].Reason != market.ReasonNotFound || attempts[0].Status != http.StatusNotFound {
		t.Errorf("first attempt = %+v", attempts[0])
	}
}

func TestMarketInstallReportsTheSameClassification(t *testing.T) {
	failure := &market.IndexError{
		Code:     market.ReasonDNS,
		Attempts: []market.IndexAttempt{{URL: "https://index.example.test/registry.json", Reason: market.ReasonDNS}},
	}

	s := New(Dependencies{Market: fakeMarket{operationErr: failure}})
	rec := do(t, s.handleInstallPlugin, http.MethodPost, "/api/v1/market/install", `{"id":"dingtalk"}`)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	if got := marketErrorBody(t, rec)["code"]; got != string(market.ReasonDNS) {
		t.Errorf("code = %v, want %q", got, market.ReasonDNS)
	}
}

// TestMarketPlainErrorKeepsTheBareEnvelope makes sure the richer envelope is
// additive: a failure with no classification must not invent a code.
func TestMarketPlainErrorKeepsTheBareEnvelope(t *testing.T) {
	s := New(Dependencies{Market: fakeMarket{browseErr: errors.New("database is closed")}})
	rec := do(t, s.handleBrowseMarket, http.MethodGet, "/api/v1/market", "")

	body := marketErrorBody(t, rec)
	if len(body) != 1 {
		t.Fatalf("body = %v, want only the error message", body)
	}
	if body["error"] != "database is closed" {
		t.Errorf("error = %v", body["error"])
	}
}

func TestMarketUnavailableWithoutService(t *testing.T) {
	s := New(Dependencies{})
	rec := do(t, s.handleBrowseMarket, http.MethodGet, "/api/v1/market", "")
	if rec.Code != http.StatusNotImplemented {
		t.Errorf("status = %d, want 501", rec.Code)
	}
}
