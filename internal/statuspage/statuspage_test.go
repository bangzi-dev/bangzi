package statuspage

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/auth"
	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

type fixture struct {
	renderer  *Renderer
	store     *store.Store
	themesDir string
	handler   http.Handler
	monitorID int64
}

func newFixture(t *testing.T, admin bool) *fixture {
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
		ProbeIDs: []string{model.LocalProbeID}, Tags: []string{"prod"}, Enabled: true,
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

	renderer := New(st, themesDir, Options{
		IsAdmin: func(context.Context) bool { return admin },
	})
	return &fixture{renderer: renderer, store: st, themesDir: themesDir, handler: renderer.Handler(), monitorID: monitorID}
}

// page creates a page with the default shape and lets the caller adjust it.
func (f *fixture) page(t *testing.T, slug string, mutate func(*model.StatusPage)) model.StatusPage {
	t.Helper()
	page := model.StatusPage{
		Slug:           slug,
		Title:          "Status",
		ColorScheme:    model.ColorSchemeAuto,
		BarMode:        model.BarModeDaily,
		BarDays:        30,
		ProbeScope:     model.ProbeScopeLocal,
		AutoRefreshSec: 60,
		Published:      true,
		ShowPoweredBy:  true,
		Groups: []model.StatusPageGroup{{
			Name:     "Core",
			Visible:  true,
			Monitors: []model.StatusPageMonitor{{MonitorID: f.monitorID}},
		}},
	}
	if mutate != nil {
		mutate(&page)
	}
	created, err := f.store.CreateStatusPage(context.Background(), page)
	if err != nil {
		t.Fatalf("create page: %v", err)
	}
	return created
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

func getWithPassword(t *testing.T, handler http.Handler, path, password string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.SetBasicAuth("visitor", password)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, string(body)
}

func TestPageRendersAndIsNotIndexed(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "public", nil)

	req := httptest.NewRequest(http.MethodGet, "/status/public", nil)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Header().Get("X-Robots-Tag") != "noindex" {
		t.Error("a page must default to noindex")
	}
	body := rec.Body.String()
	if !strings.Contains(body, "All systems operational") {
		t.Errorf("page did not render the banner: %s", body[:min(len(body), 400)])
	}
	if !strings.Contains(body, `<meta name="robots" content="noindex, nofollow">`) {
		t.Error("the noindex meta tag is missing")
	}
	if got := rec.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") {
		t.Errorf("content security policy = %q", got)
	}
}

func TestIndexingCanBeAllowedPerPage(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "public", func(p *model.StatusPage) { p.SearchEngineIndex = true })

	req := httptest.NewRequest(http.MethodGet, "/status/public", nil)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Header().Get("X-Robots-Tag") != "" {
		t.Error("a page that allows indexing must not send noindex")
	}
}

func TestRootOpensTheEntryPage(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "first", nil)
	f.page(t, "second", nil)

	req := httptest.NewRequest(http.MethodGet, "/status", nil)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/status/first" {
		t.Fatalf("root = %d %q, want a redirect to the first page", rec.Code, rec.Header().Get("Location"))
	}

	if err := f.store.SetSetting(context.Background(), "entry_page_slug", "second"); err != nil {
		t.Fatalf("set entry page: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/status", nil)
	rec = httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Header().Get("Location") != "/status/second" {
		t.Errorf("location = %q, want the configured entry page", rec.Header().Get("Location"))
	}
}

func TestRootIsNotFoundWithoutPages(t *testing.T) {
	f := newFixture(t, false)
	if code, _ := get(t, f.handler, "/status"); code != http.StatusNotFound {
		t.Errorf("root without pages = %d, want 404", code)
	}
}

func TestUnpublishedPageIsHiddenFromVisitors(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "draft", func(p *model.StatusPage) { p.Published = false })

	if code, _ := get(t, f.handler, "/status/draft"); code != http.StatusNotFound {
		t.Errorf("unpublished page = %d, want 404", code)
	}

	admin := newFixture(t, true)
	admin.page(t, "draft", func(p *model.StatusPage) { p.Published = false })
	if code, _ := get(t, admin.handler, "/status/draft"); code != http.StatusOK {
		t.Errorf("an administrator must be able to preview an unpublished page, got %d", code)
	}
}

func TestPasswordIsEnforcedPerPage(t *testing.T) {
	f := newFixture(t, false)
	hash, err := auth.HashPassword("letmein")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	f.page(t, "private", func(p *model.StatusPage) { p.PasswordHash = hash })
	f.page(t, "open", nil)

	if code, _ := get(t, f.handler, "/status/private"); code != http.StatusUnauthorized {
		t.Errorf("expected 401 without credentials, got %d", code)
	}
	if code, _ := getWithPassword(t, f.handler, "/status/private", "wrong"); code != http.StatusUnauthorized {
		t.Errorf("expected 401 with the wrong password, got %d", code)
	}
	if code, _ := getWithPassword(t, f.handler, "/status/private", "letmein"); code != http.StatusOK {
		t.Errorf("expected 200 with the right password, got %d", code)
	}
	if code, _ := get(t, f.handler, "/status/open"); code != http.StatusOK {
		t.Errorf("a page without a password must stay open, got %d", code)
	}
}

// A badge is embedded in a README, where a browser cannot answer a challenge,
// so it stays public even on a locked page.
func TestBadgesStayPublicAndOnlyCoverThePage(t *testing.T) {
	f := newFixture(t, false)
	hash, err := auth.HashPassword("letmein")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	f.page(t, "private", func(p *model.StatusPage) { p.PasswordHash = hash })

	if code, body := get(t, f.handler, "/status/private/badge"); code != http.StatusOK || !strings.Contains(body, "<svg") {
		t.Errorf("page badge = %d %q", code, body[:min(len(body), 120)])
	}
	if code, _ := get(t, f.handler, "/status/private/badge/"+strconv.FormatInt(f.monitorID, 10)); code != http.StatusOK {
		t.Errorf("monitor badge = %d, want 200", code)
	}
	if code, _ := get(t, f.handler, "/status/private/badge/9999"); code != http.StatusNotFound {
		t.Errorf("a monitor that is not on the page must 404, got %d", code)
	}
	if code, _ := get(t, f.handler, "/status/missing/badge"); code != http.StatusNotFound {
		t.Errorf("a badge for an unknown page must 404, got %d", code)
	}
}

func TestGroupsRenderInOrderAndHideHiddenOnes(t *testing.T) {
	f := newFixture(t, false)
	second, err := f.store.CreateMonitor(context.Background(), model.Monitor{
		Name: "web", Kind: model.KindHTTP, Target: "https://web.example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{model.LocalProbeID}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create second monitor: %v", err)
	}

	f.page(t, "public", func(p *model.StatusPage) {
		p.Groups = []model.StatusPageGroup{
			{Name: "Core", Visible: true, Monitors: []model.StatusPageMonitor{
				{MonitorID: second, CustomName: "Website", LinkURL: "https://web.example.com"},
				{MonitorID: f.monitorID},
			}},
			{Name: "Hidden", Visible: false, Monitors: []model.StatusPageMonitor{{MonitorID: f.monitorID}}},
		}
	})

	code, body := get(t, f.handler, "/status/public")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "Website") {
		t.Error("the per-page name must be used")
	}
	if strings.Contains(body, "Hidden") {
		t.Error("a hidden group must not render")
	}
	if strings.Index(body, "Website") > strings.Index(body, "api") {
		t.Error("monitors must render in the order they were saved")
	}
	if !strings.Contains(body, `href="https://web.example.com"`) {
		t.Error("the per-page link must render")
	}
}

func TestThemeChangesThePageWithoutRestarting(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	writeTheme(t, f.themesDir, "theme-terminal", ":root{--bg:#000}", `<html><body>TERMINAL THEME {{ .Title }}</body></html>`, "<svg/>")
	writeTheme(t, f.themesDir, "theme-paper", ":root{--bg:#fff}", "", "")

	page := f.page(t, "public", func(p *model.StatusPage) { p.ThemeID = "theme-terminal" })

	code, body := get(t, f.handler, "/status/public")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "TERMINAL THEME") {
		t.Errorf("the theme template override was not used: %s", body)
	}

	code, css := get(t, f.handler, "/status/public/theme.css")
	if code != http.StatusOK || !strings.Contains(css, "--bg:#000") {
		t.Errorf("theme css = %d %q", code, css)
	}
	if code, _ := get(t, f.handler, "/status/public/logo"); code != http.StatusOK {
		t.Errorf("theme logo status = %d", code)
	}

	// Swapping the theme of the page must take effect on the same running host.
	page.ThemeID = "theme-paper"
	if _, err := f.store.UpdateStatusPage(ctx, page); err != nil {
		t.Fatalf("update page: %v", err)
	}
	code, body = get(t, f.handler, "/status/public")
	if code != http.StatusOK {
		t.Fatalf("status after swap = %d", code)
	}
	if strings.Contains(body, "TERMINAL THEME") {
		t.Error("the previous theme is still being used")
	}
	if !strings.Contains(body, "All systems operational") {
		t.Error("a theme without a template override must fall back to the built-in page")
	}
}

func TestUnknownThemeFallsBackToTheDefaultPage(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "public", func(p *model.StatusPage) { p.ThemeID = "not-installed" })

	code, body := get(t, f.handler, "/status/public")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "All systems operational") {
		t.Error("a missing theme must not break the page")
	}
}

func TestCustomCSSIsServedWithTheTheme(t *testing.T) {
	f := newFixture(t, false)
	writeTheme(t, f.themesDir, "theme-paper", ":root{--bg:#fff}", "", "")
	f.page(t, "public", func(p *model.StatusPage) {
		p.ThemeID = "theme-paper"
		p.CustomCSS = ".monitor { border-radius: 0 }"
	})

	code, css := get(t, f.handler, "/status/public/theme.css")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(css, "--bg:#fff") || !strings.Contains(css, "border-radius: 0") {
		t.Errorf("css = %q, want the theme and the custom rules", css)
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

func TestSlugRules(t *testing.T) {
	for _, slug := range []string{"", "Default", "-lead", "trail-", "with space", "a/b", strings.Repeat("x", 64)} {
		if ValidSlug(slug) {
			t.Errorf("%q must be rejected", slug)
		}
	}
	for _, slug := range []string{"default", "a", "prod-eu", "s1"} {
		if !ValidSlug(slug) {
			t.Errorf("%q must be accepted", slug)
		}
	}
	for _, slug := range []string{"badge", "logo", "theme.css", "data.json", "rss.xml", "manifest.json"} {
		if ValidSlug(slug) {
			t.Errorf("the reserved path %q must be rejected", slug)
		}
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
	f := newFixture(t, false)
	f.page(t, "public", nil)

	code, body := get(t, f.handler, "/status/public/data.json")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	var payload pageData
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.Groups) != 1 || len(payload.Groups[0].Monitors) != 1 {
		t.Fatalf("unexpected payload: %+v", payload.Groups)
	}
	monitor := payload.Groups[0].Monitors[0]
	if monitor.Name != "api" || monitor.Status != string(model.StatusUp) {
		t.Errorf("monitor = %+v", monitor)
	}
	if len(monitor.Days) != 30 {
		t.Errorf("expected 30 day bars, got %d", len(monitor.Days))
	}
	if len(monitor.Tags) != 1 || monitor.Tags[0] != "prod" {
		t.Errorf("tags must be carried, got %v", monitor.Tags)
	}
}

// The check address is the operator's own business: the monitor may probe
// an internal endpoint or a LAN host, so neither the rendered page nor the
// data document may carry it. A link the operator sets for the placement
// is a different thing — it is chosen to be public — and still renders.
func TestCheckAddressStaysOffThePublicPage(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "public", nil)

	if _, body := get(t, f.handler, "/status/public"); strings.Contains(body, "api.example.com") {
		t.Error("the rendered page must not show the check address")
	}
	code, body := get(t, f.handler, "/status/public/data.json")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if strings.Contains(body, "api.example.com") || strings.Contains(body, `"target"`) {
		t.Errorf("the data document must not carry the check address: %s", body)
	}

	f.page(t, "linked", func(p *model.StatusPage) {
		p.Groups = []model.StatusPageGroup{{
			Name: "Core", Visible: true,
			Monitors: []model.StatusPageMonitor{{MonitorID: f.monitorID, LinkURL: "https://www.example.com/portal"}},
		}}
	})
	if _, body := get(t, f.handler, "/status/linked"); !strings.Contains(body, `href="https://www.example.com/portal"`) || strings.Contains(body, "api.example.com") {
		t.Error("an explicit per-page link must render without leaking the check address")
	}
}

func TestTagsAreOnlyShownWhenAskedFor(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "public", nil)
	if _, body := get(t, f.handler, "/status/public"); strings.Contains(body, `class="tag"`) {
		t.Error("tags must stay hidden by default")
	}

	page := f.page(t, "tagged", func(p *model.StatusPage) { p.ShowTags = true })
	_ = page
	if _, body := get(t, f.handler, "/status/tagged"); !strings.Contains(body, `class="tag"`) {
		t.Error("tags must render when the page asks for them")
	}
}

func TestDailyBarsFollowTheConfiguredWindow(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	now := time.Now().UTC()
	latency := int64(12)
	for i := 0; i < 3; i++ {
		if err := f.store.InsertCheckResult(ctx, model.CheckResult{
			MonitorID: f.monitorID, ProbeID: model.LocalProbeID,
			At: now.Add(-time.Duration(i) * time.Hour), OK: i != 0, LatencyMs: &latency,
		}); err != nil {
			t.Fatalf("insert result: %v", err)
		}
	}

	f.page(t, "weekly", func(p *model.StatusPage) { p.BarDays = 7 })
	code, body := get(t, f.handler, "/status/weekly/data.json")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	var payload pageData
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	days := payload.Groups[0].Monitors[0].Days
	if len(days) != 7 {
		t.Fatalf("expected 7 day bars, got %d", len(days))
	}
	if days[len(days)-1].Class == "none" {
		t.Error("today has results, so its bar must be classified")
	}
	if !payload.Groups[0].Monitors[0].HasUptime {
		t.Error("a monitor with results must report uptime")
	}
}

func TestBeatStripShowsTheLatestChecks(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	now := time.Now().UTC()
	latency := int64(9)
	for i := 0; i < 5; i++ {
		if err := f.store.InsertCheckResult(ctx, model.CheckResult{
			MonitorID: f.monitorID, ProbeID: model.LocalProbeID,
			At: now.Add(-time.Duration(i) * time.Minute), OK: i != 1, LatencyMs: &latency,
		}); err != nil {
			t.Fatalf("insert result: %v", err)
		}
	}

	f.page(t, "beats", func(p *model.StatusPage) { p.BarMode = model.BarModeBeats })
	code, body := get(t, f.handler, "/status/beats/data.json")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	var payload pageData
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	monitor := payload.Groups[0].Monitors[0]
	if len(monitor.Beats) != 5 || len(monitor.Days) != 0 {
		t.Fatalf("expected five beats and no day bars, got %d and %d", len(monitor.Beats), len(monitor.Days))
	}
	down := 0
	for _, beat := range monitor.Beats {
		if !beat.OK {
			down++
		}
	}
	if down != 1 {
		t.Errorf("expected exactly one failing beat, got %d", down)
	}
	if !monitor.Beats[len(monitor.Beats)-1].OK {
		t.Error("the newest check succeeded, so the last bar must be up")
	}
}

// A page that shows every location must not average a broken one away.
func TestEveryProbeScopeReportsTheWorstLocation(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	// The remote location belongs to the monitor; the page scope then decides
	// whether its reading is shown.
	seeded, err := f.store.GetMonitor(ctx, f.monitorID)
	if err != nil {
		t.Fatalf("load monitor: %v", err)
	}
	seeded.ProbeIDs = []string{model.LocalProbeID, "berlin"}
	if err := f.store.UpdateMonitor(ctx, seeded); err != nil {
		t.Fatalf("attach remote probe: %v", err)
	}
	now := time.Now().UTC()
	latency := int64(5)
	if err := f.store.UpsertMonitorState(ctx, model.MonitorState{
		MonitorID: f.monitorID, ProbeID: "berlin", Status: model.StatusDown,
		LastCheckAt: &now, LastMessage: "connection refused",
	}); err != nil {
		t.Fatalf("seed remote state: %v", err)
	}
	for i := 0; i < 2; i++ {
		if err := f.store.InsertCheckResult(ctx, model.CheckResult{
			MonitorID: f.monitorID, ProbeID: "berlin",
			At: now.Add(-time.Duration(i) * time.Minute), OK: false, LatencyMs: &latency,
		}); err != nil {
			t.Fatalf("insert remote result: %v", err)
		}
	}

	f.page(t, "local-only", nil)
	f.page(t, "everywhere", func(p *model.StatusPage) { p.ProbeScope = model.ProbeScopeAll })

	code, body := get(t, f.handler, "/status/everywhere/data.json")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	var payload pageData
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	monitor := payload.Groups[0].Monitors[0]
	if monitor.Status != string(model.StatusDown) || payload.Overall != string(model.StatusDown) {
		t.Errorf("a failing location must show: %+v overall %s", monitor, payload.Overall)
	}

	code, body = get(t, f.handler, "/status/local-only/data.json")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if payload.Groups[0].Monitors[0].Status != string(model.StatusUp) {
		t.Error("the local-only page must not see the remote failure")
	}
}

func TestPausedMonitorIsNotCountedAsDown(t *testing.T) {
	f := newFixture(t, false)
	if err := f.store.SetMonitorEnabled(context.Background(), f.monitorID, false); err != nil {
		t.Fatalf("pause monitor: %v", err)
	}
	f.page(t, "public", nil)

	code, body := get(t, f.handler, "/status/public")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "monitor-status paused") {
		t.Error("a paused monitor must say so")
	}
	if strings.Contains(body, "Some systems are down") {
		t.Error("a paused monitor must not drag the page down")
	}
}

func TestPageLogoIsServedWithoutScripts(t *testing.T) {
	f := newFixture(t, false)
	page := f.page(t, "public", nil)
	if err := f.store.UpdateStatusPageLogo(context.Background(), page.ID, []byte("<svg><script>alert(1)</script></svg>"), "image/svg+xml"); err != nil {
		t.Fatalf("set logo: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/status/public/logo", nil)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") {
		t.Errorf("content security policy = %q, want script execution blocked", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("nosniff = %q", got)
	}
	if code, body := get(t, f.handler, "/status/public"); !strings.Contains(body, `src="/status/public/logo"`) {
		t.Errorf("the page must embed its logo, got %d", code)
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

func TestEnsureDefaultPageAttachesEveryMonitorOnce(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()

	if err := EnsureDefaultPage(ctx, f.store); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := EnsureDefaultPage(ctx, f.store); err != nil {
		t.Fatalf("seed again: %v", err)
	}

	pages, err := f.store.ListStatusPages(ctx)
	if err != nil {
		t.Fatalf("list pages: %v", err)
	}
	if len(pages) != 1 || pages[0].Slug != DefaultSlug {
		t.Fatalf("pages = %+v", pages)
	}
	page, err := f.store.GetStatusPage(ctx, pages[0].ID)
	if err != nil {
		t.Fatalf("get page: %v", err)
	}
	if len(page.Groups) != 1 || len(page.Groups[0].Monitors) != 1 {
		t.Errorf("the default page must carry every monitor, got %+v", page.Groups)
	}
	if code, _ := get(t, f.handler, "/status/"+DefaultSlug); code != http.StatusOK {
		t.Errorf("the seeded page must render, got %d", code)
	}
}

func TestMarkdownIsRenderedWithoutTrustingTheAuthor(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "public", func(p *model.StatusPage) {
		p.Description = "We are **up**.\n\n<script>alert(1)</script>\n\n[click](javascript:alert(1))"
		p.FooterText = "© Example"
	})

	code, body := get(t, f.handler, "/status/public")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "<strong>up</strong>") {
		t.Error("markdown must render")
	}
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Error("raw HTML in markdown must be escaped")
	}
	if strings.Contains(body, "javascript:") {
		t.Error("a dangerous link must not survive")
	}
	if !strings.Contains(body, "© Example") {
		t.Error("the footer must render")
	}
}

func TestFeedListsTheIncidentsOfThePage(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	f.page(t, "public", func(p *model.StatusPage) { p.RSSTitle = "Example status feed" })

	incidentID, err := f.store.CreateIncident(ctx, model.Incident{
		MonitorID: f.monitorID, ProbeID: model.LocalProbeID,
		StartedAt: time.Now().UTC().Add(-time.Hour), LastError: "connection refused",
	})
	if err != nil {
		t.Fatalf("create incident: %v", err)
	}
	resolved := time.Now().UTC()
	if err := f.store.ResolveIncident(ctx, incidentID, resolved); err != nil {
		t.Fatalf("resolve incident: %v", err)
	}

	code, body := get(t, f.handler, "/status/public/rss.xml")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "<rss") || !strings.Contains(body, "Example status feed") {
		t.Errorf("feed = %s", body[:min(len(body), 300)])
	}
	if !strings.Contains(body, "api is down") || !strings.Contains(body, "connection refused") {
		t.Error("the incident must appear in the feed")
	}
	if !strings.Contains(body, "Resolved after") {
		t.Error("a resolved incident must say so")
	}
}

func TestManifestDescribesThePage(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "public", nil)

	code, body := get(t, f.handler, "/status/public/manifest.json")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	var manifest webManifest
	if err := json.Unmarshal([]byte(body), &manifest); err != nil {
		t.Fatalf("decode: %v (%s)", err, body)
	}
	if manifest.StartURL != "/status/public" || manifest.Name != "Status" {
		t.Errorf("manifest = %+v", manifest)
	}
	if len(manifest.Icons) != 0 {
		t.Error("a page without a logo must not advertise an icon")
	}
}

func TestOnlyLastHeartbeatCollapsesTheStrip(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	now := time.Now().UTC()
	latency := int64(7)
	for i := 0; i < 4; i++ {
		if err := f.store.InsertCheckResult(ctx, model.CheckResult{
			MonitorID: f.monitorID, ProbeID: model.LocalProbeID,
			At: now.Add(-time.Duration(i) * time.Minute), OK: true, LatencyMs: &latency,
		}); err != nil {
			t.Fatalf("insert result: %v", err)
		}
	}

	f.page(t, "compact", func(p *model.StatusPage) {
		p.BarMode = model.BarModeBeats
		p.ShowOnlyLastHeartbeat = true
	})

	code, body := get(t, f.handler, "/status/compact/data.json")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	var payload pageData
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if beats := payload.Groups[0].Monitors[0].Beats; len(beats) != 1 {
		t.Errorf("expected a single beat, got %d", len(beats))
	}
}

func TestAnnouncementsRenderPinnedFirst(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	page := f.page(t, "public", nil)

	for _, announcement := range []model.PageAnnouncement{
		{StatusPageID: page.ID, Title: "Older notice", Style: model.AnnouncementInfo, Active: true, StartedAt: time.Now().UTC().Add(-2 * time.Hour)},
		{StatusPageID: page.ID, Title: "Pinned notice", Style: model.AnnouncementDanger, Pinned: true, Active: true, StartedAt: time.Now().UTC().Add(-time.Hour), Content: "**bold**"},
		{StatusPageID: page.ID, Title: "Draft notice", Active: false},
	} {
		if _, err := f.store.CreatePageAnnouncement(ctx, announcement); err != nil {
			t.Fatalf("create announcement: %v", err)
		}
	}

	code, body := get(t, f.handler, "/status/public")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "Pinned notice") || !strings.Contains(body, "Older notice") {
		t.Error("active announcements must render")
	}
	if strings.Contains(body, "Draft notice") {
		t.Error("an inactive announcement must not render")
	}
	if strings.Index(body, "Pinned notice") > strings.Index(body, "Older notice") {
		t.Error("a pinned announcement must come first")
	}
	if !strings.Contains(body, "<strong>bold</strong>") {
		t.Error("announcement markdown must render")
	}
}

func TestMaintenanceMarksMonitorsAndTheBanner(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	page := f.page(t, "public", nil)

	if _, err := f.store.CreateMaintenance(ctx, model.Maintenance{
		Title: "Database upgrade", Strategy: model.MaintenanceManual, Active: true,
		Timezone: "UTC", MonitorIDs: []int64{f.monitorID}, StatusPageIDs: []int64{page.ID},
	}); err != nil {
		t.Fatalf("create maintenance: %v", err)
	}

	code, body := get(t, f.handler, "/status/public")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "Maintenance in progress") {
		t.Error("the banner must mention maintenance")
	}
	if !strings.Contains(body, "Database upgrade") {
		t.Error("the maintenance card must render")
	}
	if !strings.Contains(body, "monitor-status maintenance") {
		t.Error("a monitor inside a window must say so")
	}
}

func TestHistoryPagesBackwards(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	f.page(t, "public", nil)
	now := time.Now().UTC()

	for i := 0; i < 12; i++ {
		started := now.Add(-time.Duration(i+1) * time.Hour)
		id, err := f.store.CreateIncident(ctx, model.Incident{
			MonitorID: f.monitorID, ProbeID: model.LocalProbeID, StartedAt: started, LastError: "timeout",
		})
		if err != nil {
			t.Fatalf("create incident: %v", err)
		}
		resolved := started.Add(time.Minute)
		if err := f.store.ResolveIncident(ctx, id, resolved); err != nil {
			t.Fatalf("resolve incident: %v", err)
		}
	}

	code, body := get(t, f.handler, "/status/public/data.json")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	var payload pageData
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	shown := 0
	for _, day := range payload.History {
		shown += len(day.Entries)
	}
	if shown != historyPageSize {
		t.Errorf("history shows %d entries, want %d", shown, historyPageSize)
	}
	if payload.OlderURL == "" {
		t.Fatal("a longer history must offer the next page")
	}

	cursor := payload.OlderURL[strings.Index(payload.OlderURL, "?"):]
	code, body = get(t, f.handler, "/status/public/data.json"+cursor)
	if code != http.StatusOK {
		t.Fatalf("older page = %d", code)
	}
	var older pageData
	if err := json.Unmarshal([]byte(body), &older); err != nil {
		t.Fatalf("decode older: %v", err)
	}
	rest := 0
	for _, day := range older.History {
		rest += len(day.Entries)
	}
	if rest != 2 {
		t.Errorf("the second page shows %d entries, want the remaining 2", rest)
	}
	if older.OlderURL != "" {
		t.Error("the last page must not offer another one")
	}
}

func TestCertificateExpiryIsShownWhenAskedFor(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	notAfter := time.Now().UTC().Add(9 * 24 * time.Hour)
	latency := int64(3)
	if err := f.store.InsertCheckResult(ctx, model.CheckResult{
		MonitorID: f.monitorID, ProbeID: model.LocalProbeID,
		At: time.Now().UTC(), OK: true, LatencyMs: &latency, CertNotAfter: &notAfter,
	}); err != nil {
		t.Fatalf("insert result: %v", err)
	}

	f.page(t, "plain", nil)
	f.page(t, "certs", func(p *model.StatusPage) { p.ShowCertificateExpiry = true })

	if _, body := get(t, f.handler, "/status/plain"); strings.Contains(body, "Certificate expires") {
		t.Error("a page that does not ask for it must not show certificate expiry")
	}
	code, body := get(t, f.handler, "/status/certs")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "Certificate expires in 8 day(s)") && !strings.Contains(body, "Certificate expires in 9 day(s)") {
		t.Errorf("the remaining days must render: %s", body[:min(len(body), 600)])
	}
}

func TestDomainExpiryIsShownAndWinsWhenEarlier(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	latency := int64(3)
	now := time.Now().UTC()
	cert := now.AddDate(0, 1, 0)
	domain := now.AddDate(0, 0, 4)
	if err := f.store.InsertCheckResult(ctx, model.CheckResult{
		MonitorID: f.monitorID, ProbeID: model.LocalProbeID,
		At: now, OK: true, LatencyMs: &latency, CertNotAfter: &cert, DomainNotAfter: &domain,
	}); err != nil {
		t.Fatalf("insert result: %v", err)
	}

	f.page(t, "certs", func(p *model.StatusPage) { p.ShowCertificateExpiry = true })

	code, body := get(t, f.handler, "/status/certs")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "Domain expires in 3 day(s)") && !strings.Contains(body, "Domain expires in 4 day(s)") {
		t.Errorf("the registration, which expires first, should be shown: %s", body[:min(len(body), 800)])
	}
	if strings.Contains(body, "Certificate expires") {
		t.Error("one expiry line is enough; the later certificate should not also appear")
	}
}

func TestDomainSlugResolvesConfiguredHosts(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "public", func(p *model.StatusPage) { p.Domains = []string{"status.example.com"} })
	f.page(t, "other", func(p *model.StatusPage) { p.Domains = []string{"status.other.test"} })

	if slug, ok := f.renderer.DomainSlug(context.Background(), "status.example.com"); !ok || slug != "public" {
		t.Errorf("domain lookup = %q %v", slug, ok)
	}
	if slug, ok := f.renderer.DomainSlug(context.Background(), "STATUS.EXAMPLE.COM"); !ok || slug != "public" {
		t.Errorf("a host must match regardless of case: %q %v", slug, ok)
	}
	if _, ok := f.renderer.DomainSlug(context.Background(), "unknown.example.com"); ok {
		t.Error("an unknown host must not resolve")
	}
}

func TestAnalyticsSnippetAndPolicy(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "google", func(p *model.StatusPage) {
		p.AnalyticsType = "google"
		p.AnalyticsID = "G-ABC123"
	})
	f.page(t, "umami", func(p *model.StatusPage) {
		p.AnalyticsType = "umami"
		p.AnalyticsID = "site-1"
		p.AnalyticsScriptURL = "https://analytics.example.com/script.js"
	})
	f.page(t, "broken", func(p *model.StatusPage) {
		p.AnalyticsType = "umami"
		p.AnalyticsID = "site-1"
		p.AnalyticsScriptURL = "http://insecure.example.com/script.js"
	})

	code, body := get(t, f.handler, "/status/google")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "googletagmanager.com/gtag/js?id=G-ABC123") {
		t.Error("the Google snippet must render")
	}

	req := httptest.NewRequest(http.MethodGet, "/status/umami", nil)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "data-website-id=\"site-1\"") {
		t.Error("the Umami snippet must render")
	}
	policy := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(policy, "https://analytics.example.com") {
		t.Errorf("the policy must allow the analytics origin: %q", policy)
	}
	for _, directive := range strings.Split(policy, ";") {
		if strings.HasPrefix(strings.TrimSpace(directive), "script-src") && strings.Contains(directive, "'unsafe-inline'") {
			t.Errorf("a provider that needs no inline script must not be granted one: %q", policy)
		}
	}

	if _, body := get(t, f.handler, "/status/broken"); strings.Contains(body, "insecure.example.com") {
		t.Error("an insecure analytics script must not be emitted")
	}
}

// A page refreshes itself, so a burst of visitors must not each pay for a
// render, and a browser that already has the page must not receive it again.
func TestRenderedPageIsCachedAndRevalidated(t *testing.T) {
	f := newFixture(t, false)
	f.page(t, "public", nil)

	req := httptest.NewRequest(http.MethodGet, "/status/public", nil)
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("a rendered page must carry a validator")
	}

	second := httptest.NewRequest(http.MethodGet, "/status/public", nil)
	secondRec := httptest.NewRecorder()
	f.handler.ServeHTTP(secondRec, second)
	if secondRec.Header().Get("ETag") != etag {
		t.Error("the second render must come from the cache")
	}

	revalidate := httptest.NewRequest(http.MethodGet, "/status/public", nil)
	revalidate.Header.Set("If-None-Match", etag)
	revalidateRec := httptest.NewRecorder()
	f.handler.ServeHTTP(revalidateRec, revalidate)
	if revalidateRec.Code != http.StatusNotModified {
		t.Errorf("a matching validator = %d, want 304", revalidateRec.Code)
	}
	if revalidateRec.Body.Len() != 0 {
		t.Error("a 304 must not carry a body")
	}
}

// A reading from a location the monitor is not attached to must not count
// anywhere on the page — even when the page scope includes every location:
// not in the row status, not in the uptime, and not in the history bars.
func TestPageIgnoresDetachedProbeReadings(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()

	now := time.Now().UTC()
	if err := f.store.UpsertMonitorState(ctx, model.MonitorState{
		MonitorID: f.monitorID, ProbeID: "probe-detached",
		Status: model.StatusDown, LastCheckAt: &now,
	}); err != nil {
		t.Fatalf("seed detached state: %v", err)
	}
	latency := int64(5)
	for i := 0; i < 2; i++ {
		at := now.Add(-time.Duration(i) * time.Minute)
		if err := f.store.InsertCheckResult(ctx, model.CheckResult{
			MonitorID: f.monitorID, ProbeID: model.LocalProbeID,
			At: at, OK: true, LatencyMs: &latency,
		}); err != nil {
			t.Fatalf("insert local result: %v", err)
		}
		if err := f.store.InsertCheckResult(ctx, model.CheckResult{
			MonitorID: f.monitorID, ProbeID: "probe-detached",
			At: at, OK: false, LatencyMs: &latency,
		}); err != nil {
			t.Fatalf("insert detached result: %v", err)
		}
	}

	f.page(t, "all", func(page *model.StatusPage) {
		page.ProbeScope = model.ProbeScopeAll
	})

	code, body := get(t, f.handler, "/status/all")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "All systems operational") {
		t.Errorf("page must ignore the detached location's down reading: %s", body[:min(len(body), 400)])
	}

	// The same readings through the data document: the detached failures must
	// not drag the uptime or today's bar below the local successes.
	code, body = get(t, f.handler, "/status/all/data.json")
	if code != http.StatusOK {
		t.Fatalf("data status = %d", code)
	}
	var payload pageData
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	monitor := payload.Groups[0].Monitors[0]
	if monitor.Status != string(model.StatusUp) {
		t.Errorf("status = %q, want up", monitor.Status)
	}
	if !monitor.HasUptime || monitor.Uptime != 1 {
		t.Errorf("uptime = %v (known %v), want 1 from the local successes only", monitor.Uptime, monitor.HasUptime)
	}
	today := monitor.Days[len(monitor.Days)-1]
	if today.Total == 0 || today.Ratio != 1 || today.Class != "up" {
		t.Errorf("today's bar = %+v, want all local successes", today)
	}

	// Beats mode draws the same readings one by one; the detached failures
	// must not appear there either.
	f.page(t, "all-beats", func(page *model.StatusPage) {
		page.ProbeScope = model.ProbeScopeAll
		page.BarMode = model.BarModeBeats
	})
	code, body = get(t, f.handler, "/status/all-beats/data.json")
	if code != http.StatusOK {
		t.Fatalf("beats data status = %d", code)
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode beats: %v", err)
	}
	beats := payload.Groups[0].Monitors[0].Beats
	if len(beats) == 0 {
		t.Fatal("beats must carry the local successes")
	}
	for _, beat := range beats {
		if beat.Class != "up" {
			t.Errorf("beat = %+v, want only up beats from the attached location", beat)
		}
	}
}

// Both badges aggregate readings; a detached location's failures must not
// drag them below the attached location's successes.
func TestBadgesIgnoreDetachedProbeReadings(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	now := time.Now().UTC()
	latency := int64(5)
	for i := 0; i < 2; i++ {
		at := now.Add(-time.Duration(i) * time.Minute)
		if err := f.store.InsertCheckResult(ctx, model.CheckResult{
			MonitorID: f.monitorID, ProbeID: model.LocalProbeID,
			At: at, OK: true, LatencyMs: &latency,
		}); err != nil {
			t.Fatalf("insert local result: %v", err)
		}
		if err := f.store.InsertCheckResult(ctx, model.CheckResult{
			MonitorID: f.monitorID, ProbeID: "probe-detached",
			At: at, OK: false, LatencyMs: &latency,
		}); err != nil {
			t.Fatalf("insert detached result: %v", err)
		}
	}

	f.page(t, "all", func(page *model.StatusPage) {
		page.ProbeScope = model.ProbeScopeAll
	})

	// Unfiltered, two successes against two failures would read 50.00%.
	for _, path := range []string{
		"/status/all/badge",
		"/status/all/badge/" + strconv.FormatInt(f.monitorID, 10),
	} {
		code, body := get(t, f.handler, path)
		if code != http.StatusOK {
			t.Fatalf("%s status = %d", path, code)
		}
		if !strings.Contains(body, "100.00%") {
			t.Errorf("%s must ignore the detached failures: %s", path, body[:min(len(body), 300)])
		}
	}
}

// The feed tells the monitor's story; incidents from a detached location are
// not part of it.
func TestFeedIgnoresDetachedProbeIncidents(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	f.page(t, "public", func(p *model.StatusPage) { p.RSSTitle = "Example status feed" })

	for _, incident := range []model.Incident{
		{MonitorID: f.monitorID, ProbeID: model.LocalProbeID,
			StartedAt: time.Now().UTC().Add(-time.Hour), LastError: "bound location refused"},
		{MonitorID: f.monitorID, ProbeID: "probe-detached",
			StartedAt: time.Now().UTC().Add(-time.Hour), LastError: "detached location refused"},
	} {
		id, err := f.store.CreateIncident(ctx, incident)
		if err != nil {
			t.Fatalf("create incident %s: %v", incident.ProbeID, err)
		}
		if err := f.store.ResolveIncident(ctx, id, time.Now().UTC()); err != nil {
			t.Fatalf("resolve incident %s: %v", incident.ProbeID, err)
		}
	}

	code, body := get(t, f.handler, "/status/public/rss.xml")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if !strings.Contains(body, "bound location refused") {
		t.Error("the attached location's incident must appear in the feed")
	}
	if strings.Contains(body, "detached location refused") {
		t.Error("the detached location's incident must not appear in the feed")
	}
}

// A down monitor's error message is where a check address most easily
// slips onto a public page: the stored message is kept verbatim for the
// operator, but every public rendering of it — the monitor row, the data
// document, ongoing and past incidents, and the RSS feed — must scrub
// the address (here, a *url.Error spelling out the URL and the dialled
// IP) while staying readable.
func TestPublicErrorMessagesAreScrubbed(t *testing.T) {
	f := newFixture(t, false)
	ctx := context.Background()
	leaky := `Get "https://api.example.com/health?token=s3cr3t": dial tcp 192.0.2.40:443: connect: connection refused`

	now := time.Now().UTC()
	if err := f.store.UpsertMonitorState(ctx, model.MonitorState{
		MonitorID: f.monitorID, ProbeID: model.LocalProbeID,
		Status: model.StatusDown, LastCheckAt: &now, LastMessage: leaky,
	}); err != nil {
		t.Fatalf("seed down state: %v", err)
	}
	if _, err := f.store.CreateIncident(ctx, model.Incident{
		MonitorID: f.monitorID, ProbeID: model.LocalProbeID,
		StartedAt: now.Add(-time.Hour), LastError: leaky,
	}); err != nil {
		t.Fatalf("seed open incident: %v", err)
	}
	resolvedID, err := f.store.CreateIncident(ctx, model.Incident{
		MonitorID: f.monitorID, ProbeID: model.LocalProbeID,
		StartedAt: now.Add(-48 * time.Hour), LastError: leaky,
	})
	if err != nil {
		t.Fatalf("seed resolved incident: %v", err)
	}
	if err := f.store.ResolveIncident(ctx, resolvedID, now.Add(-47*time.Hour)); err != nil {
		t.Fatalf("resolve incident: %v", err)
	}
	f.page(t, "public", nil)

	absent := []string{"api.example.com", "192.0.2.40", "s3cr3t"}
	for _, path := range []string{"/status/public", "/status/public/data.json", "/status/public/rss.xml"} {
		code, body := get(t, f.handler, path)
		if code != http.StatusOK {
			t.Fatalf("%s = %d", path, code)
		}
		for _, leaked := range absent {
			if strings.Contains(body, leaked) {
				t.Errorf("%s leaks %q", path, leaked)
			}
		}
		if !strings.Contains(body, "connection refused") {
			t.Errorf("%s must keep the readable part of the error", path)
		}
	}
}
