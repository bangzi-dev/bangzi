package checker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func httpCheck(t *testing.T, url string, opts map[string]any, timeout time.Duration) Result {
	t.Helper()
	var raw json.RawMessage
	if opts != nil {
		b, err := json.Marshal(opts)
		if err != nil {
			t.Fatalf("marshal options: %v", err)
		}
		raw = b
	}
	return httpChecker{}.Check(context.Background(), Request{
		MonitorID: 1,
		Kind:      "http",
		Address:   url,
		Options:   raw,
		Timeout:   timeout,
	})
}

func TestHTTPSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
	}))
	defer srv.Close()

	res := httpCheck(t, srv.URL, nil, 2*time.Second)
	if !res.OK || res.Message != "" {
		t.Fatalf("got OK=%v msg=%q, want success", res.OK, res.Message)
	}
	if res.StatusCode == nil || *res.StatusCode != 200 {
		t.Fatalf("StatusCode = %v, want 200", res.StatusCode)
	}
}

func TestHTTPExpectedStatusList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	res := httpCheck(t, srv.URL, map[string]any{"expectedStatus": []int{200, 204}}, 2*time.Second)
	if !res.OK {
		t.Fatalf("got msg %q, want success", res.Message)
	}
}

func TestHTTPUnexpectedStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	res := httpCheck(t, srv.URL, nil, 2*time.Second)
	if res.OK {
		t.Fatal("want failure for 500 response")
	}
	if !strings.Contains(res.Message, "500") {
		t.Fatalf("message %q should mention the status", res.Message)
	}
	if res.StatusCode == nil || *res.StatusCode != 500 {
		t.Fatalf("StatusCode = %v, want 500", res.StatusCode)
	}
}

// A plain status check (no keyword/JSON assertions) over a body larger than
// the read cap must still succeed: the body is drained up to the cap and
// discarded, never held whole.
func TestHTTPPlainCheckWithOversizedBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := strings.Repeat("x", 64<<10)
		for i := 0; i < 40; i++ { // ~2.5 MiB, past the 1 MiB read cap
			if _, err := w.Write([]byte(chunk)); err != nil {
				return // client stopped reading at the cap; that is fine
			}
		}
	}))
	defer srv.Close()

	res := httpCheck(t, srv.URL, nil, 10*time.Second)
	if !res.OK {
		t.Fatalf("got msg %q, want success for a plain check over an oversized body", res.Message)
	}
}

func TestHTTPKeywordPresent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello bangzi"))
	}))
	defer srv.Close()

	res := httpCheck(t, srv.URL, map[string]any{"keyword": "bangzi"}, 2*time.Second)
	if !res.OK {
		t.Fatalf("got msg %q, want success", res.Message)
	}

	res = httpCheck(t, srv.URL, map[string]any{"keyword": "BANGZI"}, 2*time.Second)
	if res.OK {
		t.Fatal("keyword check must be case-sensitive")
	}
}

func TestHTTPKeywordAbsent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("service degraded"))
	}))
	defer srv.Close()

	res := httpCheck(t, srv.URL, map[string]any{"keywordAbsent": "degraded"}, 2*time.Second)
	if res.OK {
		t.Fatal("want failure when the forbidden keyword is present")
	}
	if !strings.Contains(res.Message, "degraded") {
		t.Fatalf("message %q should name the keyword", res.Message)
	}

	res = httpCheck(t, srv.URL, map[string]any{"keywordAbsent": "healthy"}, 2*time.Second)
	if !res.OK {
		t.Fatalf("got msg %q, want success", res.Message)
	}
}

func TestHTTPJSONPath(t *testing.T) {
	body := `{"data":{"items":[{"status":"down"},{"status":"ok"}]},"ok":true,"n":1.50}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	cases := []struct {
		name     string
		path     string
		expected string
		wantOK   bool
	}{
		{"nested array index", "data.items.1.status", "ok", true},
		{"nested array index mismatch", "data.items.0.status", "ok", false},
		{"dollar prefix", "$.data.items.0.status", "down", true},
		{"root scalar bool", "$.ok", "true", true},
		{"number keeps json text", "n", "1.50", true},
		{"unresolved path", "data.items.9.status", "ok", false},
		{"missing key", "data.missing", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := httpCheck(t, srv.URL, map[string]any{"jsonPath": tc.path, "jsonPathExpected": tc.expected}, 2*time.Second)
			if res.OK != tc.wantOK {
				t.Fatalf("OK = %v, want %v (msg %q)", res.OK, tc.wantOK, res.Message)
			}
			if !tc.wantOK && !strings.Contains(res.Message, tc.path) {
				t.Fatalf("message %q should name the path", res.Message)
			}
		})
	}
}

func TestHTTPNoRedirectFollow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/next", http.StatusFound)
	}))
	defer srv.Close()

	res := httpCheck(t, srv.URL, map[string]any{"followRedirects": false, "expectedStatus": []int{302}}, 2*time.Second)
	if !res.OK {
		t.Fatalf("got msg %q, want the 302 to be reported as-is", res.Message)
	}

	res = httpCheck(t, srv.URL, map[string]any{"followRedirects": false}, 2*time.Second)
	if res.OK || res.StatusCode == nil || *res.StatusCode != 302 {
		t.Fatalf("got OK=%v code=%v, want a failed 302", res.OK, res.StatusCode)
	}
}

// An expiring certificate is a warning: the target answered, so the check stays
// up and only the message says there is work to do.
func TestHTTPCertExpiryIsAWarning(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	res := httpCheck(t, srv.URL, map[string]any{"insecureSkipVerify": true, "certExpiryDays": 36500}, 2*time.Second)
	if !res.OK {
		t.Fatalf("got msg %q, want the check to stay up", res.Message)
	}
	if !strings.Contains(res.Warning, "certificate") || !strings.Contains(res.Warning, "day") {
		t.Fatalf("warning %q should state the remaining days", res.Warning)
	}
	if res.CertNotAfter == nil || res.WarningExpiresAt == nil {
		t.Fatal("the warning should carry the expiry it is about")
	}
	if res.WarningKind != model.WarningCert {
		t.Errorf("warning kind = %q, want %q", res.WarningKind, model.WarningCert)
	}
	if res.WarningBand == 0 {
		t.Error("an announcement band should be chosen for a certificate inside the threshold")
	}

	res = httpCheck(t, srv.URL, map[string]any{"insecureSkipVerify": true, "certExpiryDays": 1}, 2*time.Second)
	if !res.OK {
		t.Fatalf("got msg %q, want success with a generous threshold", res.Message)
	}
	if res.Warning != "" {
		t.Fatalf("a certificate outside the threshold must not warn, got %q", res.Warning)
	}
	if res.WarningBand != 0 || res.WarningExpiresAt != nil {
		t.Errorf("nothing should be announced outside the threshold, got band %d expiry %v", res.WarningBand, res.WarningExpiresAt)
	}
}

func TestHTTPTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	res := httpCheck(t, srv.URL, nil, 200*time.Millisecond)
	if res.OK {
		t.Fatal("want failure on timeout")
	}
	if !strings.Contains(res.Message, "timed out") {
		t.Fatalf("message %q should say it timed out", res.Message)
	}
}

func TestHTTPInvalidOptions(t *testing.T) {
	res := httpChecker{}.Check(context.Background(), Request{
		Kind:    "http",
		Address: "http://127.0.0.1:1",
		Options: json.RawMessage(`{"expectedStatus":"not-a-code"}`),
		Timeout: time.Second,
	})
	if res.OK || !strings.Contains(res.Message, "invalid options") {
		t.Fatalf("got OK=%v msg=%q, want an invalid-options failure", res.OK, res.Message)
	}
}

func TestExpectedStatusAcceptsSeveralShapes(t *testing.T) {
	cases := []struct {
		raw  string
		code int
		want bool
	}{
		{`"200"`, 200, true},
		{`"200"`, 201, false},
		{`"200-299"`, 204, true},
		{`"200-299"`, 301, false},
		{`"200,204"`, 204, true},
		{`"200, 204"`, 500, false},
		{`[200,204]`, 204, true},
		{`[200,204]`, 404, false},
		{`200`, 200, true},
		{`null`, 250, true},
	}
	for _, tc := range cases {
		var opts httpOptions
		if err := json.Unmarshal([]byte(`{"expectedStatus":`+tc.raw+`}`), &opts); err != nil {
			t.Fatalf("unmarshal %s: %v", tc.raw, err)
		}
		if got := opts.ExpectedStatus.matches(tc.code); got != tc.want {
			t.Errorf("expectedStatus %s against %d = %v, want %v", tc.raw, tc.code, got, tc.want)
		}
	}
}

func TestExpectedStatusRejectsInvertedRange(t *testing.T) {
	var opts httpOptions
	if err := json.Unmarshal([]byte(`{"expectedStatus":"299-200"}`), &opts); err == nil {
		t.Fatal("expected an inverted range to be rejected")
	}
}

// The status page shows when a certificate expires, so the checker has to hand
// the instant back even when nothing about the check depends on it.
func TestHTTPReportsCertificateExpiry(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	res := httpCheck(t, srv.URL, map[string]any{"insecureSkipVerify": true}, 2*time.Second)
	if !res.OK {
		t.Fatalf("check failed: %s", res.Message)
	}
	if res.CertNotAfter == nil {
		t.Fatal("the certificate expiry was not reported")
	}
	if !res.CertNotAfter.After(time.Now()) {
		t.Errorf("expiry = %s, want a future instant", res.CertNotAfter)
	}
}
