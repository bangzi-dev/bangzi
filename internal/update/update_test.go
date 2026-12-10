package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// newChecker points a checker at a stand-in API and lets a test move the clock,
// so "20 minutes have passed" costs nothing.
func newChecker(t *testing.T, handler http.HandlerFunc) (*Checker, *atomic.Int64) {
	t.Helper()
	c, calls, _ := newCheckerWithClock(t, handler)
	return c, calls
}

// newCheckerWithClock also hands back a way to move the checker's clock, so a
// cache lifetime can pass without a test sleeping through it.
func newCheckerWithClock(t *testing.T, handler http.HandlerFunc) (*Checker, *atomic.Int64, func(time.Duration)) {
	t.Helper()
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		handler(w, r)
	}))
	t.Cleanup(srv.Close)

	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	c := New(srv.Client())
	c.endpoint = srv.URL
	c.now = func() time.Time { return now }
	return c, &calls, func(d time.Duration) { now = now.Add(d) }
}

func releaseJSON(tag, url string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"` + tag + `","html_url":"` + url + `"}`))
	}
}

func TestLatestReadsTheUpstreamRelease(t *testing.T) {
	c, calls := newChecker(t, releaseJSON("v0.2.0", "https://example.invalid/releases/v0.2.0"))

	got, ok := c.Latest(context.Background())
	if !ok {
		t.Fatal("Latest reported no answer")
	}
	if got.Tag != "v0.2.0" || got.Version != "0.2.0" {
		t.Errorf("release = %+v, want tag v0.2.0 and version 0.2.0", got)
	}
	if got.URL != "https://example.invalid/releases/v0.2.0" {
		t.Errorf("url = %q", got.URL)
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", calls.Load())
	}
}

// The console is rendered on every page load; asking GitHub each time would be
// both slow and rude. The answer is reused for a while.
func TestLatestIsCachedForTheTTL(t *testing.T) {
	c, calls, advance := newCheckerWithClock(t, releaseJSON("v0.2.0", "https://example.invalid/r"))

	if _, ok := c.Latest(context.Background()); !ok {
		t.Fatal("first call: no answer")
	}
	// Four more renders over the next 16 minutes, all inside the lifetime.
	for i := 0; i < 4; i++ {
		advance(4 * time.Minute)
		if _, ok := c.Latest(context.Background()); !ok {
			t.Fatalf("call %d: no answer", i)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d after 16 minutes of reuse, want 1", calls.Load())
	}

	// Past the TTL the next caller refreshes it.
	advance(21 * time.Minute)
	if _, ok := c.Latest(context.Background()); !ok {
		t.Fatal("no answer after the TTL")
	}
	if calls.Load() != 2 {
		t.Errorf("calls = %d after the TTL, want 2", calls.Load())
	}
}

// An unreachable GitHub must not turn into a broken console: the last answer
// keeps being served, and a failure before any answer simply reports nothing.
func TestLatestFallsBackToTheCachedAnswer(t *testing.T) {
	var fail atomic.Bool
	var calls atomic.Int64
	c, _, advance := newCheckerWithClock(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if fail.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		releaseJSON("v0.2.0", "https://example.invalid/r")(w, r)
	})

	if _, ok := c.Latest(context.Background()); !ok {
		t.Fatal("first call failed")
	}

	fail.Store(true)
	advance(21 * time.Minute) // force a refresh that will fail
	got, ok := c.Latest(context.Background())
	if !ok {
		t.Fatal("a failed refresh dropped the cached answer")
	}
	if got.Tag != "v0.2.0" {
		t.Errorf("tag = %q, want the cached v0.2.0", got.Tag)
	}
	if calls.Load() != 2 {
		t.Errorf("calls = %d, want 2", calls.Load())
	}

	// A fresh checker that has never succeeded reports nothing rather than
	// inventing a release.
	empty, _ := newChecker(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	})
	if _, ok := empty.Latest(context.Background()); ok {
		t.Error("a checker with no successful call reported an answer")
	}
}

// Anything that is not a release tag is not an update: "nightly" or a 404 body
// must not become "v" + garbage in the console.
func TestLatestIgnoresAnswersItCannotUse(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"no tag":    func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) },
		"not a tag": releaseJSON("nightly", "https://example.invalid/r"),
		"not json":  func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`not json`)) },
		"500":       func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			c, _ := newChecker(t, handler)
			if got, ok := c.Latest(context.Background()); ok {
				t.Errorf("reported %+v, want nothing", got)
			}
		})
	}
}

// The whole endpoint is a page render: a hanging GitHub has to cost a few
// seconds, not the request. The client carries the deadline.
func TestNewSetsAShortTimeout(t *testing.T) {
	c := New(nil)
	if c.client.Timeout != 5*time.Second {
		t.Errorf("timeout = %v, want 5s", c.client.Timeout)
	}
	if c.ttl != 20*time.Minute {
		t.Errorf("ttl = %v, want 20m", c.ttl)
	}
}

func TestLatestHonoursTheRequestContext(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	c, _ := newChecker(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := c.Latest(ctx); ok {
		t.Error("a cancelled request reported an answer")
	}
}
