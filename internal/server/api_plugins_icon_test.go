package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexedwards/scs/v2"

	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/store"
)

func newIconTestServer(t *testing.T, plugins PluginService) *Server {
	t.Helper()
	handle, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })
	return New(Dependencies{
		Store:    store.New(handle),
		Plugins:  plugins,
		Sessions: scs.New(),
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

func TestPluginIconServesTheImageWithSafeHeaders(t *testing.T) {
	s := newIconTestServer(t, fakePlugins{icon: []byte("<svg/>")})
	rec := do(t, s.handlePluginIcon, http.MethodGet, "/api/v1/plugins/dingtalk/icon", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Body.String() != "<svg/>" {
		t.Errorf("body = %q", rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "image/svg+xml" {
		t.Errorf("content type = %q, want image/svg+xml", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("nosniff = %q", got)
	}
	// Without this, a plugin SVG that carries a script runs in the admin's
	// origin for anyone who opens the URL directly instead of through an <img>.
	if got := rec.Header().Get("Content-Security-Policy"); got == "" {
		t.Error("an icon served from the host origin needs a script-blocking policy")
	}
	if got := rec.Header().Get("Cache-Control"); got == "" {
		t.Error("an icon should state its cache lifetime")
	}
}

func TestPluginIconIsAFourOhFourWithoutAnIcon(t *testing.T) {
	s := newIconTestServer(t, fakePlugins{})
	rec := do(t, s.handlePluginIcon, http.MethodGet, "/api/v1/plugins/dingtalk/icon", "")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	// A cached 404 would outlive the install that supplies the icon, leaving the
	// placeholder on screen until a hard reload.
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("cache control on a missing icon = %q, want no-store", got)
	}
}

func TestPluginIconNeverRevealsWhyItFailed(t *testing.T) {
	s := newIconTestServer(t, fakePlugins{iconErr: errors.New(`declared icon "../shadow.png" is outside the plugin directory`)})
	rec := do(t, s.handlePluginIcon, http.MethodGet, "/api/v1/plugins/dingtalk/icon", "")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "shadow") {
		t.Errorf("the failure detail must not reach the client: %s", rec.Body.String())
	}
}

func TestPluginIconRouteRequiresASession(t *testing.T) {
	s := newIconTestServer(t, fakePlugins{icon: []byte("<svg/>")})
	// Through the routing table, so the authentication wrapper is exercised.
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/plugins/dingtalk/icon", nil))

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status without a session = %d, want 401", rec.Code)
	}
}
