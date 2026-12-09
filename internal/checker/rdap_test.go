package checker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// rdapStub serves RDAP answers for the domains it is given, one request each
// way, and counts what it was asked.
func rdapStub(t *testing.T, answers map[string]string) (*httptest.Server, *int64) {
	t.Helper()
	var calls int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&calls, 1)
		name := strings.TrimPrefix(r.URL.Path, "/domain/")
		body, ok := answers[name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/rdap+json")
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

const rdapExampleBody = `{
  "objectClassName": "domain",
  "events": [
    {"eventAction": "registration", "eventDate": "2020-01-01T00:00:00Z"},
    {"eventAction": "expiration", "eventDate": "2026-05-01T00:00:00Z"}
  ]
}`

func TestRDAPClientReadsTheEarliestExpiration(t *testing.T) {
	srv, _ := rdapStub(t, map[string]string{"example.com": rdapExampleBody})
	client := newRDAPClient(srv.URL)

	got, err := client.lookup(context.Background(), "example.com")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if got.Domain != "example.com" {
		t.Errorf("domain = %q, want example.com", got.Domain)
	}
	if want := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC); !got.Expires.Equal(want) {
		t.Errorf("expires = %s, want %s", got.Expires, want)
	}
}

// A monitor with a ten-second interval must not call the registry eight
// thousand times a day.
func TestRDAPClientCachesAnswers(t *testing.T) {
	srv, calls := rdapStub(t, map[string]string{"example.com": rdapExampleBody})
	client := newRDAPClient(srv.URL)

	for i := 0; i < 3; i++ {
		if _, err := client.lookup(context.Background(), "example.com"); err != nil {
			t.Fatalf("lookup: %v", err)
		}
	}
	if got := atomic.LoadInt64(calls); got != 1 {
		t.Errorf("expected one request for three lookups, saw %d", got)
	}
}

// A target is usually a host in a zone, and the registry only knows the
// registrable domain behind it.
func TestRDAPClientStripsLabelsUntilTheRegistryAnswers(t *testing.T) {
	srv, calls := rdapStub(t, map[string]string{"example.com": rdapExampleBody})
	client := newRDAPClient(srv.URL)

	got, err := client.lookup(context.Background(), "api.eu.example.com")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if got.Domain != "example.com" {
		t.Errorf("domain = %q, want example.com", got.Domain)
	}
	if _, err := client.lookup(context.Background(), "api.eu.example.com"); err != nil {
		t.Fatalf("lookup: %v", err)
	}
	// The two failing probes and the hit are remembered for the host.
	if got := atomic.LoadInt64(calls); got != 3 {
		t.Errorf("expected the mapping to be cached, saw %d requests", got)
	}
}

func TestRDAPClientReportsAFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := newRDAPClient(srv.URL)
	if _, err := client.lookup(context.Background(), "example.com"); err == nil {
		t.Fatal("expected a failure for a registry error")
	}
}

func TestRDAPClientSkipsAddresses(t *testing.T) {
	srv, calls := rdapStub(t, nil)
	client := newRDAPClient(srv.URL)

	if _, err := client.lookup(context.Background(), "127.0.0.1"); err == nil {
		t.Fatal("an IP address has no registration to look up")
	}
	if got := atomic.LoadInt64(calls); got != 0 {
		t.Errorf("an address must not reach the registry, saw %d requests", got)
	}
}

// The domain warning takes the same shape as the certificate one, so the host
// announces it through the same path.
func TestDomainExpiryBecomesAWarning(t *testing.T) {
	srv, _ := rdapStub(t, map[string]string{"example.com": `{"events":[{"eventAction":"expiration","eventDate":"` +
		time.Now().UTC().AddDate(0, 0, 20).Format(time.RFC3339) + `"}]}`})
	client := newRDAPClient(srv.URL)

	target, err := url.Parse("https://api.example.com/health")
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	result := Result{OK: true}
	applyDomainWarning(context.Background(), &result, target, 30, client)

	if result.Warning == "" {
		t.Fatal("a domain expiring inside the threshold should warn")
	}
	if result.WarningKind != "domain" {
		t.Errorf("warning kind = %q, want domain", result.WarningKind)
	}
	if result.WarningBand != 30 {
		t.Errorf("warning band = %d, want 30", result.WarningBand)
	}
	if result.WarningExpiresAt == nil {
		t.Error("the warning should carry the expiry it is about")
	}
	if !strings.Contains(result.Warning, "example.com") || !strings.Contains(result.Warning, "day") {
		t.Errorf("warning %q should name the domain and the days left", result.Warning)
	}
}

// A registry that cannot be reached must not change the verdict.
func TestDomainExpiryFailureLeavesTheCheckAlone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	target, err := url.Parse("https://api.example.com/health")
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	result := Result{OK: true}
	applyDomainWarning(context.Background(), &result, target, 30, newRDAPClient(srv.URL))

	if result.Warning != "" {
		t.Errorf("an unreachable registry must stay quiet, got %q", result.Warning)
	}
}

// A target whose certificate and registration both expire soon reports the
// one that runs out first.
func TestDomainExpiryKeepsTheSoonestWarning(t *testing.T) {
	srv, _ := rdapStub(t, map[string]string{"example.com": `{"events":[{"eventAction":"expiration","eventDate":"` +
		time.Now().UTC().AddDate(0, 0, 20).Format(time.RFC3339) + `"}]}`})
	target, err := url.Parse("https://example.com/")
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}

	sooner := time.Now().UTC().AddDate(0, 0, 5)
	result := Result{OK: true, Warning: "http: TLS certificate expires in 5 day(s)", WarningKind: "cert", WarningExpiresAt: &sooner}
	applyDomainWarning(context.Background(), &result, target, 30, newRDAPClient(srv.URL))
	if result.WarningKind != "cert" {
		t.Errorf("the certificate expires first, so it stays the warning; got %q", result.WarningKind)
	}

	result = Result{OK: true}
	applyDomainWarning(context.Background(), &result, target, 30, newRDAPClient(srv.URL))
	if result.WarningKind != "domain" {
		t.Errorf("without a certificate warning the domain should surface, got %q", result.WarningKind)
	}
}

// RDAP answers carry more than one event; the earliest expiration is the one
// that matters.
func TestRDAPClientUsesTheEarliestExpiration(t *testing.T) {
	body := `{"events":[
	  {"eventAction":"expiration","eventDate":"2027-01-01T00:00:00Z"},
	  {"eventAction":"expiration","eventDate":"2026-06-01T00:00:00Z"}
	]}`
	srv, _ := rdapStub(t, map[string]string{"example.com": body})
	got, err := newRDAPClient(srv.URL).lookup(context.Background(), "example.com")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if want := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC); !got.Expires.Equal(want) {
		t.Errorf("expires = %s, want the earlier %s", got.Expires, want)
	}
}

func TestRDAPClientRejectsAMalformedAnswer(t *testing.T) {
	srv, _ := rdapStub(t, map[string]string{"example.com": `{"events":"nope"}`})
	if _, err := newRDAPClient(srv.URL).lookup(context.Background(), "example.com"); err == nil {
		t.Fatal("a malformed answer must be an error")
	}
}
