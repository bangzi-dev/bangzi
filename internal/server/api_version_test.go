package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/settings"
	"github.com/bangzi-dev/bangzi/internal/update"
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

// stubUpdates is the update checker the version handler consults. It records
// whether it was asked, which is half the contract: a source build or a
// disabled switch must not even make the call.
type stubUpdates struct {
	release update.Release
	ok      bool
	calls   int
}

func (s *stubUpdates) Latest(context.Context) (update.Release, bool) {
	s.calls++
	return s.release, s.ok
}

// updateEnabled flips the operator switch in the test database.
func updateEnabled(t *testing.T, s *Server, enabled bool) {
	t.Helper()
	current, err := settings.Load(context.Background(), s.deps.Store)
	if err != nil {
		t.Fatalf("load settings: %v", err)
	}
	current.UpdateCheckEnabled = enabled
	if err := current.Save(context.Background(), s.deps.Store); err != nil {
		t.Fatalf("save settings: %v", err)
	}
}

// Opted in, a newer release turns into the four fields the console needs. The
// endpoint is a notice, so the values are the tag, the notes URL and a verdict.
func TestVersionReportsANewerRelease(t *testing.T) {
	s := newDevAuthServer(t, false, false)
	s.deps.Version = "0.0.1"
	checker := &stubUpdates{
		release: update.Release{Version: "0.2.0", Tag: "v0.2.0", URL: "https://example.invalid/v0.2.0"},
		ok:      true,
	}
	s.deps.Updates = checker
	updateEnabled(t, s, true)

	code, body := get(t, s, "/api/v1/version")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if got, want := body["latest"], "0.2.0"; got != want {
		t.Errorf("latest = %v, want %q", got, want)
	}
	if got, want := body["latestTag"], "v0.2.0"; got != want {
		t.Errorf("latestTag = %v, want %q", got, want)
	}
	if got, want := body["updateURL"], "https://example.invalid/v0.2.0"; got != want {
		t.Errorf("updateURL = %v, want %q", got, want)
	}
	if got := body["hasUpdate"]; got != true {
		t.Errorf("hasUpdate = %v, want true", got)
	}
	if checker.calls != 1 {
		t.Errorf("checker calls = %d, want 1", checker.calls)
	}
}

// Running the newest release is not an update, and the console should not be
// told to upgrade to what it already runs.
func TestVersionDoesNotReportTheCurrentRelease(t *testing.T) {
	s := newDevAuthServer(t, false, false)
	s.deps.Version = "0.2.0"
	s.deps.Updates = &stubUpdates{release: update.Release{Version: "0.2.0", Tag: "v0.2.0"}, ok: true}
	updateEnabled(t, s, true)

	_, body := get(t, s, "/api/v1/version")
	if got := body["hasUpdate"]; got != false && got != nil {
		t.Errorf("hasUpdate = %v, want false or absent", got)
	}
}

// Opt-in is the honest default for a self-hosted instance: nothing may start
// talking to GitHub because of an upgrade.
func TestVersionDoesNotCheckUpdatesUnlessEnabled(t *testing.T) {
	s := newDevAuthServer(t, false, false)
	s.deps.Version = "0.0.1"
	checker := &stubUpdates{release: update.Release{Version: "9.9.9", Tag: "v9.9.9"}, ok: true}
	s.deps.Updates = checker

	_, body := get(t, s, "/api/v1/version")
	for _, key := range []string{"latest", "latestTag", "updateURL", "hasUpdate"} {
		if value, ok := body[key]; ok {
			t.Errorf("%s = %v, want absent while the switch is off", key, value)
		}
	}
	if checker.calls != 0 {
		t.Errorf("checker calls = %d, want 0", checker.calls)
	}
}

// A source build has nothing to compare against, so even an opted-in instance
// must not start nagging its developer about releases.
func TestVersionDoesNotReportUpdatesForSourceBuilds(t *testing.T) {
	s := newDevAuthServer(t, false, false) // no Version: "dev"
	checker := &stubUpdates{release: update.Release{Version: "9.9.9", Tag: "v9.9.9"}, ok: true}
	s.deps.Updates = checker
	updateEnabled(t, s, true)

	_, body := get(t, s, "/api/v1/version")
	if value, ok := body["hasUpdate"]; ok {
		t.Errorf("hasUpdate = %v, want absent for a source build", value)
	}
	if checker.calls != 0 {
		t.Errorf("checker calls = %d, want 0", checker.calls)
	}
}

// GitHub being unreachable (the checker has no answer) must change nothing but
// the absence of the notice: the version itself is still the point.
func TestVersionSurvivesAnUnavailableUpstream(t *testing.T) {
	s := newDevAuthServer(t, false, false)
	s.deps.Version = "0.0.1"
	s.deps.Updates = &stubUpdates{ok: false}
	updateEnabled(t, s, true)

	code, body := get(t, s, "/api/v1/version")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if got, want := body["version"], "0.0.1"; got != want {
		t.Errorf("version = %v, want %q", got, want)
	}
	if value, ok := body["hasUpdate"]; ok {
		t.Errorf("hasUpdate = %v, want absent", value)
	}
}
