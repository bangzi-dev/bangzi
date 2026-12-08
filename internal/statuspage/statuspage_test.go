package statuspage

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

func newRenderer(t *testing.T) (*Renderer, *store.Store, string, http.Handler) {
	t.Helper()
	ctx := context.Background()

	dataDir := t.TempDir()
	themesDir := filepath.Join(dataDir, "themes")
	if err := os.MkdirAll(themesDir, 0o750); err != nil {
		t.Fatalf("create themes dir: %v", err)
	}

	handle, err := db.Open(ctx, filepath.Join(dataDir, "bangzi.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })
	st := store.New(handle)

	monitorID, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "api", Kind: model.KindHTTP, Target: "https://api.example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{model.LocalProbeID}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	now := time.Now().UTC()
	if err := st.UpsertMonitorState(ctx, model.MonitorState{
		MonitorID: monitorID, ProbeID: model.LocalProbeID,
		Status: model.StatusUp, LastCheckAt: &now,
	}); err != nil {
		t.Fatalf("seed state: %v", err)
	}

	renderer := New(st, themesDir, nil)
	return renderer, st, themesDir, renderer.Handler()
}

func writeTheme(t *testing.T, themesDir, id, css, template, logo string) {
	t.Helper()
	dir := filepath.Join(themesDir, id)
	if err := os.MkdirAll(filepath.Join(dir, "templates"), 0o750); err != nil {
		t.Fatalf("create theme dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "theme.css"), []byte(css), 0o640); err != nil {
		t.Fatalf("write css: %v", err)
	}
	if template != "" {
		if err := os.WriteFile(filepath.Join(dir, "templates", "status.html"), []byte(template), 0o640); err != nil {
			t.Fatalf("write template: %v", err)
		}
	}
	if logo != "" {
		if err := os.WriteFile(filepath.Join(dir, "logo.svg"), []byte(logo), 0o640); err != nil {
			t.Fatalf("write logo: %v", err)
		}
	}
}

func get(t *testing.T, handler http.Handler, path string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, string(body)
}

func TestDefaultPageRendersAndIsNotIndexed(t *testing.T) {
	_, _, _, handler := newRenderer(t)

	req := httptest.NewRequest(http.MethodGet, "/status", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Header().Get("X-Robots-Tag") != "noindex" {
		t.Error("the status page must default to noindex")
	}
	body := rec.Body.String()
	if !strings.Contains(body, "All systems operational") {
		t.Errorf("default page did not render the banner: %s", body[:min(len(body), 400)])
	}
	if !strings.Contains(body, `<meta name="robots" content="noindex, nofollow">`) {
		t.Error("the noindex meta tag is missing")
	}
}

func TestStatusPageCanBeDisabled(t *testing.T) {
	_, st, _, handler := newRenderer(t)
	if err := st.SetSetting(context.Background(), "status_page_enabled", "false"); err != nil {
		t.Fatalf("disable status page: %v", err)
	}
	if code, _ := get(t, handler, "/status"); code != http.StatusNotFound {
		t.Errorf("a disabled status page must 404, got %d", code)
	}
}

func TestStatusPagePasswordIsEnforced(t *testing.T) {
	_, st, _, handler := newRenderer(t)
	if err := st.SetSetting(context.Background(), "status_page_password", "letmein"); err != nil {
		t.Fatalf("set password: %v", err)
	}

	if code, _ := get(t, handler, "/status"); code != http.StatusUnauthorized {
		t.Errorf("expected 401 without credentials, got %d", code)
	}

	req := httptest.NewRequest(http.MethodGet, "/status", nil)
	req.SetBasicAuth("anyone", "letmein")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 with the right password, got %d", rec.Code)
	}
}

func TestThemeChangesThePageWithoutRestarting(t *testing.T) {
	_, st, themesDir, handler := newRenderer(t)
	ctx := context.Background()

	writeTheme(t, themesDir, "theme-terminal", ":root{--bg:#000}", `<html><body>TERMINAL THEME {{ .Title }}</body></html>`, "<svg/>")
	writeTheme(t, themesDir, "theme-paper", ":root{--bg:#fff}", "", "")

	if err := st.SetSetting(ctx, "active_theme", "theme-terminal"); err != nil {
		t.Fatalf("activate theme: %v", err)
	}

	code, body := get(t, handler, "/status")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "TERMINAL THEME") {
		t.Errorf("the theme template override was not used: %s", body)
	}

	code, css := get(t, handler, "/status/theme.css")
	if code != http.StatusOK || !strings.Contains(css, "--bg:#000") {
		t.Errorf("theme css = %d %q", code, css)
	}
	if code, _ := get(t, handler, "/status/logo"); code != http.StatusOK {
		t.Errorf("theme logo status = %d", code)
	}

	// Swapping the active theme must take effect on the same running host.
	if err := st.SetSetting(ctx, "active_theme", "theme-paper"); err != nil {
		t.Fatalf("swap theme: %v", err)
	}
	code, body = get(t, handler, "/status")
	if code != http.StatusOK {
		t.Fatalf("status after swap = %d", code)
	}
	if strings.Contains(body, "TERMINAL THEME") {
		t.Error("the previous theme is still being used")
	}
	if !strings.Contains(body, "All systems operational") {
		t.Error("a theme without a template override must fall back to the built-in page")
	}

	code, css = get(t, handler, "/status/theme.css")
	if code != http.StatusOK || !strings.Contains(css, "--bg:#fff") {
		t.Errorf("swapped theme css = %d %q", code, css)
	}
}

func TestUnknownThemeFallsBackToTheDefaultPage(t *testing.T) {
	_, st, _, handler := newRenderer(t)
	if err := st.SetSetting(context.Background(), "active_theme", "not-installed"); err != nil {
		t.Fatalf("set theme: %v", err)
	}
	code, body := get(t, handler, "/status")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "All systems operational") {
		t.Error("a missing theme must not break the page")
	}
}

func TestThemeIDCannotEscapeTheThemesDirectory(t *testing.T) {
	if ValidThemeID("../etc") || ValidThemeID("a/b") || ValidThemeID("") {
		t.Error("a traversal id must be rejected")
	}
	if !ValidThemeID("theme-terminal") {
		t.Error("a normal theme id must be accepted")
	}
	if _, err := LoadThemeCSS("/tmp/themes", "../../etc"); err == nil {
		t.Error("loading a traversal id must fail")
	}
}

func TestBadgeEscapesTheMonitorName(t *testing.T) {
	svg := string(UptimeBadge(`<script>alert(1)</script>`, 0.9999, true))
	if strings.Contains(svg, "<script>") {
		t.Errorf("the badge must escape its label: %s", svg)
	}
	if !strings.Contains(svg, "99.99%") {
		t.Errorf("badge = %s", svg)
	}

	unknown := string(UptimeBadge("api", 0, false))
	if !strings.Contains(unknown, "unknown") {
		t.Errorf("a monitor with no data must render as unknown: %s", unknown)
	}
}

func TestDataEndpointMatchesThePage(t *testing.T) {
	_, _, _, handler := newRenderer(t)
	code, body := get(t, handler, "/status/data.json")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	var payload pageData
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.Monitors) != 1 || payload.Monitors[0].Name != "api" {
		t.Errorf("unexpected payload: %+v", payload.Monitors)
	}
	if payload.Monitors[0].Status != string(model.StatusUp) {
		t.Errorf("status = %s", payload.Monitors[0].Status)
	}
	if len(payload.Monitors[0].Days) != historyDays {
		t.Errorf("expected %d day bars, got %d", historyDays, len(payload.Monitors[0].Days))
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// /status/logo hands out bytes a plugin chose to whoever asks, so an SVG that
// carries a script must not be able to run in the site's origin. The <img> on the
// page is harmless by itself; this covers opening the URL directly.
func TestThemeLogoBlocksScriptExecution(t *testing.T) {
	_, st, themesDir, handler := newRenderer(t)
	writeTheme(t, themesDir, "theme-script", ":root{--bg:#000}", "", "<svg><script>alert(1)</script></svg>")
	if err := st.SetSetting(context.Background(), "active_theme", "theme-script"); err != nil {
		t.Fatalf("set theme: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/status/logo", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") {
		t.Errorf("content security policy = %q, want script execution blocked", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("nosniff = %q", got)
	}
}

// A theme that names its icon in the manifest keeps its own layout; the root
// logo.<ext> convention is the fallback for the ones written before the field.
func TestLoadThemeLogoPrefersTheDeclaredIcon(t *testing.T) {
	themes := t.TempDir()
	dir := filepath.Join(themes, "midnight")
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for name, content := range map[string]string{
		"manifest.json":   `{"id":"midnight","name":"Midnight","version":"1.0.0","hostApiVersion":"^1.0.0","kind":"theme","icon":"assets/icon.svg"}`,
		"theme.css":       ":root{--bg:#000}",
		"logo.svg":        "<svg>root</svg>",
		"assets/icon.svg": "<svg>declared</svg>",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o640); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	payload, contentType, err := LoadThemeLogo(themes, "midnight")
	if err != nil {
		t.Fatalf("LoadThemeLogo: %v", err)
	}
	if string(payload) != "<svg>declared</svg>" {
		t.Errorf("payload = %q, want the declared icon ahead of the root logo", payload)
	}
	if contentType != "image/svg+xml" {
		t.Errorf("content type = %q", contentType)
	}
}
