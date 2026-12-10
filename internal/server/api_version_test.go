package server

import (
	"net/http"
	"testing"
)

// The point of this endpoint is that an operator can identify a deployment
// before signing in, so the test spends its assertions on exactly that: no
// account exists in the database, no cookie is sent, and the answer still comes
// back complete.
func TestVersionIsPublic(t *testing.T) {
	s := newDevAuthServer(t, false, false)
	s.deps.Version = "0.0.1"
	s.deps.Commit = "1a2b3c4"
	s.deps.Date = "2026-12-10T00:00:00Z"

	code, body := get(t, s, "/api/v1/version")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if got, want := body["version"], "0.0.1"; got != want {
		t.Errorf("version = %v, want %q", got, want)
	}
	if got, want := body["commit"], "1a2b3c4"; got != want {
		t.Errorf("commit = %v, want %q", got, want)
	}
	if got, want := body["date"], "2026-12-10T00:00:00Z"; got != want {
		t.Errorf("date = %v, want %q", got, want)
	}
}

// A source build has no commit or date to report. Sending them as empty strings
// would put "commit: " in every client's footer, so they are left out entirely.
func TestVersionOmitsUnknownBuildMetadata(t *testing.T) {
	s := newDevAuthServer(t, false, false)
	s.deps.Version = "dev"

	code, body := get(t, s, "/api/v1/version")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if got, want := body["version"], "dev"; got != want {
		t.Errorf("version = %v, want %q", got, want)
	}
	for _, key := range []string{"commit", "date"} {
		if value, ok := body[key]; ok {
			t.Errorf("%s should be absent, got %v", key, value)
		}
	}
}
