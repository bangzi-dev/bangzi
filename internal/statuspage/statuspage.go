// Package statuspage renders the public status page on the server.
//
// The page is deliberately not part of the single-page app: it is opened by
// people who are already worried, often on a phone, often while the network is
// misbehaving. Server-rendered HTML with no JavaScript dependency still loads
// in that situation.
package statuspage

import (
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/settings"
	"github.com/bangzi-dev/bangzi/internal/store"
)

//go:embed templates/status.html
var defaultTemplate string

// refreshSeconds is how often the page reloads itself.
const refreshSeconds = 60

// historyDays is how many days of daily availability bars are shown.
const historyDays = 30

// Renderer builds and serves the status page.
type Renderer struct {
	store     *store.Store
	themesDir string
	logger    *slog.Logger
	templates map[string]*template.Template
}

// New builds a Renderer. themesDir holds one directory per installed theme.
func New(st *store.Store, themesDir string, logger *slog.Logger) *Renderer {
	if logger == nil {
		logger = slog.Default()
	}
	return &Renderer{
		store:     st,
		themesDir: themesDir,
		logger:    logger,
		templates: map[string]*template.Template{"": mustParse(defaultTemplate)},
	}
}

// Handler routes the status page endpoints.
func (r *Renderer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", r.handlePage)
	mux.HandleFunc("GET /status/data.json", r.handleData)
	mux.HandleFunc("GET /status/theme.css", r.handleThemeCSS)
	mux.HandleFunc("GET /status/logo", r.handleThemeLogo)
	mux.HandleFunc("GET /status/badge/{id}", r.handleBadge)
	return mux
}

func (r *Renderer) handlePage(w http.ResponseWriter, req *http.Request) {
	cfg, err := settings.Load(req.Context(), r.store)
	if err != nil {
		r.fail(w, req, err)
		return
	}
	if !cfg.StatusPageEnabled {
		http.NotFound(w, req)
		return
	}
	if !r.authorized(w, req, cfg) {
		return
	}

	data, err := r.build(req.Context(), cfg)
	if err != nil {
		r.fail(w, req, err)
		return
	}

	tmpl := r.templateFor(cfg.ActiveTheme)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if !cfg.AllowIndexing {
		w.Header().Set("X-Robots-Tag", "noindex")
	}
	if err := tmpl.Execute(w, data); err != nil {
		r.logger.Error("render status page", "error", err)
	}
}

func (r *Renderer) handleData(w http.ResponseWriter, req *http.Request) {
	cfg, err := settings.Load(req.Context(), r.store)
	if err != nil {
		r.fail(w, req, err)
		return
	}
	if !cfg.StatusPageEnabled {
		http.NotFound(w, req)
		return
	}
	if !r.authorized(w, req, cfg) {
		return
	}
	data, err := r.build(req.Context(), cfg)
	if err != nil {
		r.fail(w, req, err)
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (r *Renderer) handleThemeCSS(w http.ResponseWriter, req *http.Request) {
	cfg, err := settings.Load(req.Context(), r.store)
	if err != nil {
		r.fail(w, req, err)
		return
	}
	if !cfg.StatusPageEnabled || !r.authorized(w, req, cfg) {
		return
	}
	css, err := LoadThemeCSS(r.themesDir, cfg.ActiveTheme)
	if err != nil {
		http.NotFound(w, req)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(css)
}

func (r *Renderer) handleThemeLogo(w http.ResponseWriter, req *http.Request) {
	cfg, err := settings.Load(req.Context(), r.store)
	if err != nil {
		r.fail(w, req, err)
		return
	}
	if !cfg.StatusPageEnabled || !r.authorized(w, req, cfg) {
		return
	}
	payload, contentType, err := LoadThemeLogo(r.themesDir, cfg.ActiveTheme)
	if err != nil {
		http.NotFound(w, req)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// The logo is bytes a plugin chose. Served as an SVG this route is reachable
	// without a session, and a browser that opens it directly treats it as an
	// active document, so script execution has to be blocked here rather than in
	// the page that embeds it.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(payload)
}

func (r *Renderer) handleBadge(w http.ResponseWriter, req *http.Request) {
	cfg, err := settings.Load(req.Context(), r.store)
	if err != nil {
		r.fail(w, req, err)
		return
	}
	if !cfg.StatusPageEnabled {
		http.NotFound(w, req)
		return
	}
	monitorID, err := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, req)
		return
	}
	monitor, err := r.store.GetMonitor(req.Context(), monitorID)
	if err != nil {
		http.NotFound(w, req)
		return
	}

	to := time.Now().UTC()
	point, err := r.store.UptimeSummaryForMonitor(req.Context(), monitor.ID, model.LocalProbeID, to.Add(-24*time.Hour), to)
	if err != nil {
		r.fail(w, req, err)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(UptimeBadge(monitor.Name, point.Ratio(), point.Total > 0))
}

// authorized enforces the optional status page password.
func (r *Renderer) authorized(w http.ResponseWriter, req *http.Request, cfg settings.Settings) bool {
	if cfg.StatusPagePassword == "" {
		return true
	}
	_, password, ok := req.BasicAuth()
	if !ok || subtle.ConstantTimeCompare([]byte(password), []byte(cfg.StatusPagePassword)) != 1 {
		w.Header().Set("WWW-Authenticate", `Basic realm="status"`)
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return false
	}
	return true
}

func (r *Renderer) fail(w http.ResponseWriter, req *http.Request, err error) {
	r.logger.Error("status page request failed", "path", req.URL.Path, "error", err)
	http.Error(w, "status page is unavailable", http.StatusInternalServerError)
}

func (r *Renderer) build(ctx context.Context, cfg settings.Settings) (pageData, error) {
	now := time.Now().UTC()
	from := now.Add(-24 * time.Hour)

	monitors, err := r.store.ListMonitors(ctx)
	if err != nil {
		return pageData{}, fmt.Errorf("list monitors: %w", err)
	}
	states, err := r.store.ListMonitorStates(ctx)
	if err != nil {
		return pageData{}, fmt.Errorf("list monitor states: %w", err)
	}
	points, err := r.store.UptimeSummary(ctx, from, now)
	if err != nil {
		return pageData{}, fmt.Errorf("uptime summary: %w", err)
	}
	incidents, err := r.store.ListRecentIncidents(ctx, 20)
	if err != nil {
		return pageData{}, fmt.Errorf("list incidents: %w", err)
	}

	stateByMonitor := make(map[int64][]model.MonitorState, len(monitors))
	for _, st := range states {
		stateByMonitor[st.MonitorID] = append(stateByMonitor[st.MonitorID], st)
	}
	uptime := make(map[int64]store.UptimePoint, len(points))
	for _, p := range points {
		if p.ProbeID == model.LocalProbeID {
			uptime[p.MonitorID] = p
		}
	}
	names := make(map[int64]string, len(monitors))
	for _, m := range monitors {
		names[m.ID] = m.Name
	}

	data := pageData{
		Title:         "Status",
		GeneratedAt:   now.Format(time.RFC3339),
		AllowIndexing: cfg.AllowIndexing,
		RefreshSec:    refreshSeconds,
		Timezone:      cfg.Timezone,
	}
	if cfg.ActiveTheme != "" {
		data.ThemeURL = "/status/theme.css"
		if _, _, err := LoadThemeLogo(r.themesDir, cfg.ActiveTheme); err == nil {
			data.LogoURL = "/status/logo"
		}
	}

	worst := model.StatusUp
	for _, m := range monitors {
		if !m.Enabled {
			continue
		}
		view := monitorView{
			ID:     m.ID,
			Name:   m.Name,
			Target: m.Target,
			Status: string(model.StatusPending),
		}
		for _, st := range stateByMonitor[m.ID] {
			if st.Status == model.StatusDown {
				view.Status = string(model.StatusDown)
				view.LastMessage = st.LastMessage
				break
			}
			if st.Status == model.StatusUp {
				view.Status = string(model.StatusUp)
				view.LastMessage = st.LastMessage
			}
		}
		if point, ok := uptime[m.ID]; ok && point.Total > 0 {
			view.Uptime = point.Ratio()
			view.HasUptime = true
		}
		days, err := r.dailyBars(ctx, m.ID, now)
		if err != nil {
			return pageData{}, err
		}
		view.Days = days

		if view.Status == string(model.StatusDown) {
			worst = model.StatusDown
		} else if view.Status == string(model.StatusPending) && worst == model.StatusUp {
			worst = model.StatusPending
		}
		data.Monitors = append(data.Monitors, view)
	}

	data.Overall = string(worst)
	for _, inc := range incidents {
		if inc.ResolvedAt != nil {
			continue
		}
		data.Incidents = append(data.Incidents, incidentView{
			MonitorName: names[inc.MonitorID],
			ProbeID:     inc.ProbeID,
			StartedAt:   inc.StartedAt.Format(time.RFC3339),
			Since:       humanDuration(now.Sub(inc.StartedAt)),
			Error:       inc.LastError,
		})
	}
	return data, nil
}

func (r *Renderer) dailyBars(ctx context.Context, monitorID int64, now time.Time) ([]dayBar, error) {
	from := now.AddDate(0, 0, -historyDays).Truncate(24 * time.Hour)
	buckets, err := r.store.DailyUptime(ctx, monitorID, model.LocalProbeID, from, now)
	if err != nil {
		return nil, fmt.Errorf("daily uptime: %w", err)
	}
	byDay := make(map[string]store.UptimePoint, len(buckets))
	for _, b := range buckets {
		byDay[b.Start.Format("2006-01-02")] = store.UptimePoint{Total: b.Total, OK: b.OK}
	}

	bars := make([]dayBar, 0, historyDays)
	for i := historyDays - 1; i >= 0; i-- {
		day := now.AddDate(0, 0, -i).Format("2006-01-02")
		point, ok := byDay[day]
		bar := dayBar{Date: day, Class: "none"}
		if ok && point.Total > 0 {
			bar.Ratio = point.Ratio()
			bar.Total = point.Total
			switch {
			case bar.Ratio >= 0.999:
				bar.Class = "up"
			case bar.Ratio >= 0.9:
				bar.Class = "degraded"
			default:
				bar.Class = "down"
			}
		}
		bars = append(bars, bar)
	}
	return bars, nil
}

// templateFor returns the template for a theme, falling back to the built-in
// one when the theme does not override it.
func (r *Renderer) templateFor(themeID string) *template.Template {
	if themeID == "" {
		return r.templates[""]
	}
	if tmpl, ok := r.templates[themeID]; ok {
		return tmpl
	}
	source, err := LoadThemeTemplate(r.themesDir, themeID)
	if err != nil {
		return r.templates[""]
	}
	tmpl, err := template.New("status").Funcs(templateFuncs).Parse(source)
	if err != nil {
		r.logger.Error("theme status template is invalid", "theme", themeID, "error", err)
		return r.templates[""]
	}
	r.templates[themeID] = tmpl
	return tmpl
}

// InvalidateTheme drops a cached theme template so a reinstall takes effect
// without restarting the host.
func (r *Renderer) InvalidateTheme(themeID string) {
	delete(r.templates, themeID)
}

func mustParse(source string) *template.Template {
	return template.Must(template.New("status").Funcs(templateFuncs).Parse(source))
}

var templateFuncs = template.FuncMap{
	"percent": func(ratio float64) string {
		return fmt.Sprintf("%.2f%%", ratio*100)
	},
	"lower": strings.ToLower,
}

func humanDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd %dh", int(d.Hours())/24, int(d.Hours())%24)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		return
	}
}
