package notify

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func sampleEvent() model.Event {
	latency := int64(123)
	code := 503
	return model.Event{
		Type: model.EventDown,
		Monitor: model.EventMonitor{
			ID: 7, Name: `prod "api"`, URL: "https://api.example.com", Kind: model.KindHTTP,
		},
		Check: model.EventCheck{
			Status: "down", LatencyMs: &latency, StatusCode: &code, Error: "connection refused",
		},
		Incident:   &model.EventIncident{StartedAt: time.Unix(1700000000, 0).UTC(), ConsecutiveFailures: 3},
		OccurredAt: time.Unix(1700000100, 0).UTC(),
	}
}

func TestRenderBodySubstitutesPlaceholders(t *testing.T) {
	out, err := RenderBody(`{"text":"{{monitor.name}} is {{type}} ({{check.latencyMs}}ms)"}`, sampleEvent())
	if err != nil {
		t.Fatalf("RenderBody: %v", err)
	}
	want := `{"text":"prod \"api\" is down (123ms)"}`
	if out != want {
		t.Errorf("got %s want %s", out, want)
	}
	if !json.Valid([]byte(out)) {
		t.Errorf("rendered body is not valid JSON: %s", out)
	}
}

func TestRenderBodyRawPlaceholder(t *testing.T) {
	out, err := RenderBody(`name={{monitor.name:raw}}`, sampleEvent())
	if err != nil {
		t.Fatalf("RenderBody: %v", err)
	}
	if out != `name=prod "api"` {
		t.Errorf("unexpected raw output: %s", out)
	}
}

func TestRenderBodyRejectsUnknownPlaceholder(t *testing.T) {
	if _, err := RenderBody(`{{monitor.nmae}}`, sampleEvent()); err == nil {
		t.Fatal("expected an error for an unknown placeholder")
	}
}

func TestRenderBodyRejectsUnterminatedPlaceholder(t *testing.T) {
	if _, err := RenderBody(`{{monitor.name`, sampleEvent()); err == nil {
		t.Fatal("expected an error for an unterminated placeholder")
	}
}

func TestRenderBodyEmptyOptionalFields(t *testing.T) {
	ev := model.Event{Type: model.EventUp, OccurredAt: time.Unix(0, 0).UTC()}
	out, err := RenderBody(`{{check.latencyMs}}|{{incident.consecutiveFailures}}`, ev)
	if err != nil {
		t.Fatalf("RenderBody: %v", err)
	}
	if out != "|" {
		t.Errorf("expected empty substitutions, got %q", out)
	}
}

func TestSendWebhookPostsRenderedBody(t *testing.T) {
	var gotBody, gotMethod, gotHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotHeader = r.Header.Get("X-Token")
		payload, _ := io.ReadAll(r.Body)
		gotBody = string(payload)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := json.RawMessage(`{
		"url": "` + srv.URL + `",
		"method": "post",
		"headers": {"X-Token": "secret"},
		"bodyTemplate": "{\"msgtype\":\"text\",\"text\":{\"content\":\"{{monitor.name}} {{type}}\"}}"
	}`)

	if err := SendWebhook(context.Background(), srv.Client(), cfg, sampleEvent()); err != nil {
		t.Fatalf("SendWebhook: %v", err)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method = %s", gotMethod)
	}
	if gotHeader != "secret" {
		t.Errorf("header = %q", gotHeader)
	}
	if !strings.Contains(gotBody, `prod \"api\" down`) {
		t.Errorf("body = %s", gotBody)
	}
}

func TestSendWebhookReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"errcode":310000,"errmsg":"keywords not found"}`)
	}))
	defer srv.Close()

	cfg := json.RawMessage(`{"url":"` + srv.URL + `","bodyTemplate":"{}"}`)
	err := SendWebhook(context.Background(), srv.Client(), cfg, sampleEvent())
	if err == nil {
		t.Fatal("expected an error for a 400 response")
	}
	if !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "keywords not found") {
		t.Errorf("error should carry status and body, got %v", err)
	}
}

func TestParseWebhookConfigRejectsBadURL(t *testing.T) {
	for _, raw := range []string{
		`{"url":""}`,
		`{"url":"ftp://example.com"}`,
		`{"url":"not a url"}`,
		`{}`,
	} {
		if _, err := ParseWebhookConfig(json.RawMessage(raw)); err == nil {
			t.Errorf("expected an error for %s", raw)
		}
	}
}

func TestSendWebhookDefaultsToEventJSON(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	cfg := json.RawMessage(`{"url":"` + srv.URL + `"}`)
	if err := SendWebhook(context.Background(), srv.Client(), cfg, sampleEvent()); err != nil {
		t.Fatalf("SendWebhook: %v", err)
	}
	var decoded model.Event
	if err := json.Unmarshal(gotBody, &decoded); err != nil {
		t.Fatalf("default body is not an event: %v", err)
	}
	if decoded.Monitor.Name != `prod "api"` {
		t.Errorf("unexpected monitor name %q", decoded.Monitor.Name)
	}
}

func TestLimiterEnforcesRate(t *testing.T) {
	limiter := NewLimiter(2, time.Minute)
	now := time.Unix(1000, 0)

	if !limiter.Allow(1, now) {
		t.Fatal("first delivery must be allowed")
	}
	if !limiter.Allow(1, now) {
		t.Fatal("second delivery must be allowed")
	}
	if limiter.Allow(1, now) {
		t.Fatal("third delivery within the window must be blocked")
	}
	if !limiter.Allow(2, now) {
		t.Fatal("rate limiting must be per channel")
	}
	if !limiter.Allow(1, now.Add(61*time.Second)) {
		t.Fatal("window must slide")
	}
}

func TestLimiterCoalescesPerMonitor(t *testing.T) {
	limiter := NewLimiter(2, time.Minute)
	now := time.Unix(1000, 0)

	limiter.Defer(1, job{event: model.Event{Monitor: model.EventMonitor{ID: 5}, Type: model.EventDown}})
	limiter.Defer(1, job{event: model.Event{Monitor: model.EventMonitor{ID: 5}, Type: model.EventUp}})
	limiter.Defer(1, job{event: model.Event{Monitor: model.EventMonitor{ID: 6}, Type: model.EventDown}})

	if got := limiter.PendingCount(1); got != 2 {
		t.Fatalf("expected 2 parked events after coalescing, got %d", got)
	}

	ready := limiter.TakeReady(now.Add(2 * time.Minute))
	if len(ready) != 2 {
		t.Fatalf("expected 2 ready events, got %d", len(ready))
	}
	for _, j := range ready {
		if j.event.Monitor.ID == 5 && j.event.Type != model.EventUp {
			t.Errorf("coalescing must keep the newest event, got %s", j.event.Type)
		}
	}
	if limiter.PendingCount(1) != 0 {
		t.Error("taken events must be removed from the pending set")
	}
}

func TestLimiterTakeReadyStopsAtCapacity(t *testing.T) {
	limiter := NewLimiter(1, time.Minute)
	now := time.Unix(1000, 0)

	for i := int64(1); i <= 3; i++ {
		limiter.Defer(1, job{event: model.Event{Monitor: model.EventMonitor{ID: i}}})
	}
	ready := limiter.TakeReady(now)
	if len(ready) != 1 {
		t.Fatalf("expected 1 delivery within capacity, got %d", len(ready))
	}
	if limiter.PendingCount(1) != 2 {
		t.Errorf("remaining events must stay parked, got %d", limiter.PendingCount(1))
	}
}

// A webhook that is briefly unreachable must not swallow the alert it was
// meant to carry.
func TestDispatcherRetriesAFailedDelivery(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		attempt := calls
		mu.Unlock()
		if attempt < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	d := New(nil, nil, slog.New(slog.DiscardHandler), Options{RetryAfter: 10 * time.Millisecond})
	d.Start(context.Background())
	defer d.Stop()

	d.enqueue(job{
		channel: model.NotificationChannel{
			ID: 1, Name: "hook", Type: model.ChannelWebhook, Enabled: true,
			Config: json.RawMessage(`{"url":"` + srv.URL + `"}`),
		},
		event: sampleEvent(),
	})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		got := calls
		mu.Unlock()
		if got >= 3 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Fatalf("expected a third attempt, saw %d", calls)
}

func TestDispatcherGivesUpAfterMaxAttempts(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	d := New(nil, nil, slog.New(slog.DiscardHandler), Options{
		RetryAfter: 10 * time.Millisecond, MaxAttempts: 2,
	})
	d.Start(context.Background())
	defer d.Stop()

	d.enqueue(job{
		channel: model.NotificationChannel{
			ID: 1, Name: "hook", Type: model.ChannelWebhook, Enabled: true,
			Config: json.RawMessage(`{"url":"` + srv.URL + `"}`),
		},
		event: sampleEvent(),
	})

	time.Sleep(400 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if calls != 2 {
		t.Fatalf("expected exactly 2 attempts, saw %d", calls)
	}
}

// The retry list is not left behind when the dispatcher shuts down.
func TestStopDropsPendingRetries(t *testing.T) {
	d := New(nil, nil, slog.New(slog.DiscardHandler), Options{RetryAfter: time.Hour})
	d.scheduleRetry(job{channel: model.NotificationChannel{ID: 1}}, time.Hour)
	d.Start(context.Background())
	d.Stop()

	d.retryMu.Lock()
	defer d.retryMu.Unlock()
	if len(d.retries) != 0 {
		t.Fatalf("expected the retry list to be cleared, %d left", len(d.retries))
	}
}

// A certificate warning is only useful if a body template can print it; the
// event carries it, the placeholder table has to as well.
func TestRenderBodyExpiryWarning(t *testing.T) {
	expires := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	event := sampleEvent()
	event.Type = model.EventCertExpiring
	event.Check = model.EventCheck{
		Status:       "up",
		Warning:      "http: TLS certificate expires in 12 day(s), below the 30 day threshold",
		CertNotAfter: &expires,
	}

	out, err := RenderBody(`{"text":"{{monitor.name}}: {{check.warning}} ({{check.certNotAfter}})"}`, event)
	if err != nil {
		t.Fatalf("RenderBody: %v", err)
	}
	want := `{"text":"prod \"api\": http: TLS certificate expires in 12 day(s), below the 30 day threshold (2026-02-03T04:05:06Z)"}`
	if out != want {
		t.Errorf("got %s\nwant %s", out, want)
	}
	if !json.Valid([]byte(out)) {
		t.Errorf("rendered body is not valid JSON: %s", out)
	}
}

func TestRenderBodyExpiryPlaceholdersAreEmptyWhenUnset(t *testing.T) {
	out, err := RenderBody(`{"warning":"{{check.warning}}","expires":"{{check.certNotAfter}}"}`, sampleEvent())
	if err != nil {
		t.Fatalf("RenderBody: %v", err)
	}
	if want := `{"warning":"","expires":""}`; out != want {
		t.Errorf("got %s want %s", out, want)
	}
}
