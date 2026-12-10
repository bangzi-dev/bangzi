package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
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

	rec := httptest.NewRecorder()
	s.handleVersion(rec, httptest.NewRequest(http.MethodGet, "/api/v1/version", nil))
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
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

// A Dependencies built without main has no version at all, and an empty field
// is the one answer a client cannot do anything with.
func TestVersionDefaultsToDev(t *testing.T) {
	s := newDevAuthServer(t, false, false)

	if _, body := get(t, s, "/api/v1/version"); body["version"] != "dev" {
		t.Errorf("version = %v, want dev", body["version"])
	}
}

// The route is registered for GET only. The unhandled method falls through to
// the catch-all serve-the-console pattern, which is the same 404 any other API
// path gets on the wrong method; what matters is that it does not answer with
// the version.
func TestVersionIsGetOnly(t *testing.T) {
	s := newDevAuthServer(t, false, false)

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/version", nil))
	if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), "version") {
		t.Errorf("status = %d body %s, want no answer", rec.Code, rec.Body.String())
	}
}

// The version contract, decided once so no client has to guess: `version` is the
// bare form the CLI prints ("bangzi 0.0.1"), because that is what main links in
// from the tag GoReleaser stripped. `tag` is the same release in the spelling
// operators use ("v0.0.1"), and it is absent when the build is not a release, so
// "vdev" can never appear.
func TestVersionReportsTheBareFormAndTheTag(t *testing.T) {
	s := newDevAuthServer(t, false, false)
	s.deps.Version = "1.2.3"

	_, body := get(t, s, "/api/v1/version")
	if got, want := body["version"], "1.2.3"; got != want {
		t.Errorf("version = %v, want %q", got, want)
	}
	if got, want := body["tag"], "v1.2.3"; got != want {
		t.Errorf("tag = %v, want %q", got, want)
	}
}

// A prerelease keeps its suffix in the tag: v1.2.3-rc.1 is a real tag shape.
func TestVersionTagKeepsAPrereleaseSuffix(t *testing.T) {
	s := newDevAuthServer(t, false, false)
	s.deps.Version = "1.2.3-rc.1"

	_, body := get(t, s, "/api/v1/version")
	if got, want := body["tag"], "v1.2.3-rc.1"; got != want {
		t.Errorf("tag = %v, want %q", got, want)
	}
}

// No tag for anything that is not a release: "vdev" or "v2026-01-02-gitabc"
// would invent a tag that no image exists under.
func TestVersionOmitsTheTagForNonReleaseBuilds(t *testing.T) {
	for _, version := range []string{"dev", "2026-01-02-gitabc", "1.2"} {
		s := newDevAuthServer(t, false, false)
		s.deps.Version = version

		if _, body := get(t, s, "/api/v1/version"); body["tag"] != nil {
			t.Errorf("%q: tag = %v, want absent", version, body["tag"])
		}
	}
}

// The answer changes exactly when the binary does, and an operator behind a CDN
// must not be served a version from before their upgrade. no-store keeps every
// cache on the path out of the decision.
func TestVersionIsNotCacheable(t *testing.T) {
	s := newDevAuthServer(t, false, false)

	rec := httptest.NewRecorder()
	s.handleVersion(rec, httptest.NewRequest(http.MethodGet, "/api/v1/version", nil))
	if got, want := rec.Header().Get("Cache-Control"), "no-store"; got != want {
		t.Errorf("Cache-Control = %q, want %q", got, want)
	}
}
