package notify

import (
	"context"
	"encoding/json"
	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/store"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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

// A mistyped URL or a rejected token will never succeed, so retrying it only
// hides the misconfiguration longer.
func TestWebhookClassifiesARejectedRequest(t *testing.T) {
	cases := []struct {
		status    int
		permanent bool
	}{
		{http.StatusBadRequest, true},
		{http.StatusNotFound, true},
		{http.StatusRequestEntityTooLarge, true},
		{http.StatusRequestTimeout, false},
		{http.StatusTooManyRequests, false},
		{http.StatusInternalServerError, false},
		{http.StatusServiceUnavailable, false},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
		}))
		err := SendWebhook(context.Background(), srv.Client(), json.RawMessage(`{"url":"`+srv.URL+`"}`), sampleEvent())
		srv.Close()
		if err == nil {
			t.Fatalf("%d: expected an error", tc.status)
		}
		if got := isPermanent(err); got != tc.permanent {
			t.Errorf("%d: permanent = %v, want %v (%v)", tc.status, got, tc.permanent, err)
		}
	}
}

func TestWebhookTreatsAnUnreachableHostAsRetryable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close() // nothing listens there any more

	err := SendWebhook(context.Background(), &http.Client{Timeout: time.Second}, json.RawMessage(`{"url":"`+url+`"}`), sampleEvent())
	if err == nil {
		t.Fatal("expected a transport error")
	}
	if isPermanent(err) {
		t.Errorf("a transport error must stay retryable: %v", err)
	}
}

func TestParseRetryAfter(t *testing.T) {
	cases := []struct {
		header string
		want   time.Duration
		ok     bool
	}{
		{"120", 120 * time.Second, true},
		{" 5 ", 5 * time.Second, true},
		{"0", 0, true},
		{"", 0, false},
		{"soon", 0, false},
		{"-3", 0, false},
		{"999999", maxRetryAfter, true},
	}
	for _, tc := range cases {
		got, ok := parseRetryAfter(tc.header)
		if got != tc.want || ok != tc.ok {
			t.Errorf("parseRetryAfter(%q) = %v,%v, want %v,%v", tc.header, got, ok, tc.want, tc.ok)
		}
	}

	date := time.Now().Add(90 * time.Second).UTC().Format(http.TimeFormat)
	if got, ok := parseRetryAfter(date); !ok || got < 85*time.Second || got > 95*time.Second {
		t.Errorf("an HTTP date should be read as a pause, got %v,%v", got, ok)
	}
}

func TestDispatcherDoesNotRetryAPermanentFailure(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		w.WriteHeader(http.StatusBadRequest)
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

	time.Sleep(400 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Fatalf("a 400 must be attempted once, saw %d", calls)
	}
}

// A body template that names a placeholder which does not exist is a mistake
// in the configuration, not a provider having a bad day.
func TestDispatcherDoesNotRetryARenderFailure(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	d := New(nil, nil, slog.New(slog.DiscardHandler), Options{RetryAfter: 10 * time.Millisecond})
	d.Start(context.Background())
	defer d.Stop()

	d.enqueue(job{
		channel: model.NotificationChannel{
			ID: 1, Name: "hook", Type: model.ChannelWebhook, Enabled: true,
			Config: json.RawMessage(`{"url":"` + srv.URL + `","bodyTemplate":"{{monitor.nmae}}}"}`),
		},
		event: sampleEvent(),
	})

	time.Sleep(400 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if calls != 0 {
		t.Fatalf("a template that cannot render must not reach the provider, saw %d calls", calls)
	}
}

// A provider that says when to come back is obeyed instead of the computed
// backoff; with an hour-long default, only the header can explain a retry.
func TestDispatcherHonoursRetryAfter(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		attempt := calls
		mu.Unlock()
		if attempt == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	d := New(nil, nil, slog.New(slog.DiscardHandler), Options{RetryAfter: time.Hour})
	d.Start(context.Background())
	defer d.Stop()

	d.enqueue(job{
		channel: model.NotificationChannel{
			ID: 1, Name: "hook", Type: model.ChannelWebhook, Enabled: true,
			Config: json.RawMessage(`{"url":"` + srv.URL + `"}`),
		},
		event: sampleEvent(),
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		got := calls
		mu.Unlock()
		if got >= 2 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Fatalf("Retry-After: 0 should have produced a second attempt at once, saw %d", calls)
}

// Delivery history is what an operator reads after an incident; the console
// needs it to say whether the alert went out.
func newDeliveryStore(t *testing.T) (*store.Store, int64) {
	t.Helper()
	handle, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })
	st := store.New(handle)
	id, err := st.CreateChannel(context.Background(), model.NotificationChannel{
		Name: "hook", Type: model.ChannelWebhook, Enabled: true,
		Config: json.RawMessage(`{"url":"https://example.invalid/hook"}`),
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	return st, id
}

func finalDeliveries(t *testing.T, st *store.Store, channelID int64) []model.NotificationDelivery {
	t.Helper()
	rows, err := st.ListNotificationDeliveries(context.Background(), channelID, 20)
	if err != nil {
		t.Fatalf("ListNotificationDeliveries: %v", err)
	}
	return rows
}

func TestDeliveryFailureIsRecordedOnce(t *testing.T) {
	st, channelID := newDeliveryStore(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("provider is unhappy"))
	}))
	defer srv.Close()

	d := New(st, nil, slog.New(slog.DiscardHandler), Options{RetryAfter: 10 * time.Millisecond, MaxAttempts: 3})
	// The channel config points at this server instead of the .invalid URL.
	d.enqueue(job{
		channel: model.NotificationChannel{
			ID: channelID, Name: "hook", Type: model.ChannelWebhook, Enabled: true,
			Config: json.RawMessage(`{"url":"` + srv.URL + `"}`),
		},
		event: sampleEvent(),
	})
	d.Start(context.Background())
	defer d.Stop()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(finalDeliveries(t, st, channelID)) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	rows := finalDeliveries(t, st, channelID)
	if len(rows) != 1 {
		t.Fatalf("expected exactly one final outcome, got %d: %+v", len(rows), rows)
	}
	row := rows[0]
	if row.OK {
		t.Error("the delivery failed, so the row must say so")
	}
	if row.Attempts != 3 {
		t.Errorf("attempts = %d, want 3", row.Attempts)
	}
	if row.MonitorID != sampleEvent().Monitor.ID {
		t.Errorf("monitor = %d, want %d", row.MonitorID, sampleEvent().Monitor.ID)
	}
	if row.EventType != string(model.EventDown) {
		t.Errorf("event = %q, want down", row.EventType)
	}
	if !strings.Contains(row.Error, "500") || !strings.Contains(row.Error, "provider is unhappy") {
		t.Errorf("row should carry the provider's answer, got %q", row.Error)
	}
}

func TestDeliverySuccessIsRecorded(t *testing.T) {
	st, channelID := newDeliveryStore(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	d := New(st, nil, slog.New(slog.DiscardHandler), Options{})
	d.enqueue(job{
		channel: model.NotificationChannel{
			ID: channelID, Name: "hook", Type: model.ChannelWebhook, Enabled: true,
			Config: json.RawMessage(`{"url":"` + srv.URL + `"}`),
		},
		event: sampleEvent(),
	})
	d.Start(context.Background())
	defer d.Stop()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		rows := finalDeliveries(t, st, channelID)
		if len(rows) == 1 {
			if !rows[0].OK || rows[0].Attempts != 1 || rows[0].Error != "" {
				t.Fatalf("unexpected row %+v", rows[0])
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no delivery row was written")
}
