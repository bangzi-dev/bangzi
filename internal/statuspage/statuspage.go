// Package statuspage renders the public status pages on the server.
//
// The pages are deliberately not part of the single-page app: they are opened
// by people who are already worried, often on a phone, often while the network
// is misbehaving. Server-rendered HTML with no JavaScript dependency still
// loads in that situation.
package statuspage

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bangzi-dev/bangzi/internal/auth"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/settings"
	"github.com/bangzi-dev/bangzi/internal/store"
)

//go:embed templates/status.html
var defaultTemplate string

const (
	// beatsShown is how many recent checks the beat strip draws per monitor.
	beatsShown = 100
	// beatsWindowDays bounds how far back the beat strip looks, so a monitor
	// that checks once a day still fills the strip without scanning forever.
	beatsWindowDays = 365
	// defaultBarDays is the daily strip length when a page does not set one.
	defaultBarDays = 30
	// maxBarDays bounds the daily strip.
	maxBarDays = 365
	// openIncidentWindowDays is how far back the ongoing incident list looks.
	openIncidentWindowDays = 30
	// historyPageSize is how many past incidents one page of history shows.
	historyPageSize = 10
	// pageCacheTTL is how long a rendered page is reused. A page refreshes
	// itself, so a burst of visitors arriving together must not each pay for a
	// full render.
	pageCacheTTL = 5 * time.Second
	// pageCacheEntries bounds the cache; keys include the history cursor, so an
	// unbounded map would grow with every page of history somebody walks.
	pageCacheEntries = 64
	// pageCSP keeps a page to its own assets. Nothing on a status page needs
	// to run code or submit a form — the language switcher is plain links —
	// so scripts and forms stay blocked unless analytics asks for scripts.
	pageCSP = "default-src 'none'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; form-action 'none'; base-uri 'none'"
	// languageCookie remembers a visitor's explicit language choice across
	// visits, so the switcher does not have to be used again every time.
	languageCookie = "bangzi_status_lang"
	// languageCookieMaxAge keeps the choice for a year. It is a preference,
	// not a session, so there is nothing to rotate or revoke.
	languageCookieMaxAge = 365 * 24 * time.Hour
)

// analyticsCSP returns the policy additions a configured provider needs.
func analyticsCSP(page model.StatusPage) string {
	_, extra := analytics(page)
	return extra
}

// pagePolicy merges the analytics additions into the base policy. Where
// both carry a directive of the same kind the later one would shadow the
// earlier (the first directive of a kind wins), so same-kind directives
// are combined instead of appended.
func pagePolicy(page model.StatusPage) string {
	extra := analyticsCSP(page)
	if extra == "" {
		return pageCSP
	}
	base := pageCSP
	for _, directive := range strings.Split(extra, ";") {
		directive = strings.TrimSpace(directive)
		if directive == "" {
			continue
		}
		name := strings.Fields(directive)[0]
		base = mergeCSPDirective(base, directive, name)
	}
	return base
}

// mergeCSPDirective appends a directive's sources to the same-named
// directive in policy, or adds the directive when policy has none. Sources
// the policy already carries are not repeated.
func mergeCSPDirective(policy, directive, name string) string {
	parts := strings.Split(policy, "; ")
	for i, part := range parts {
		fields := strings.Fields(part)
		if len(fields) == 0 || fields[0] != name {
			continue
		}
		seen := make(map[string]bool, len(fields))
		for _, field := range fields {
			seen[field] = true
		}
		merged := []string{part}
		for _, source := range strings.Fields(directive)[1:] {
			if !seen[source] {
				merged = append(merged, source)
				seen[source] = true
			}
		}
		parts[i] = strings.Join(merged, " ")
		return strings.Join(parts, "; ")
	}
	return policy + "; " + directive
}

// Options configures a Renderer.
type Options struct {
	Logger *slog.Logger
	// IsAdmin reports whether a request carries an administrator session. An
	// administrator can open an unpublished page and skips its password, which
	// is what makes the editor preview work.
	IsAdmin func(ctx context.Context) bool
}

// Renderer builds and serves the status pages.
type Renderer struct {
	store     *store.Store
	themesDir string
	logger    *slog.Logger
	isAdmin   func(ctx context.Context) bool

	mu        sync.RWMutex
	templates map[string]*template.Template
	domains   domainCache
	cache     pageCache
}

// cachedPage is one rendered response, kept with the validator that lets a
// browser skip the transfer entirely.
type cachedPage struct {
	at   time.Time
	etag string
	body []byte
}

type pageCache struct {
	mu      sync.Mutex
	entries map[string]cachedPage
}

func (c *pageCache) get(key string, now time.Time) (cachedPage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok || now.Sub(entry.at) > pageCacheTTL {
		return cachedPage{}, false
	}
	return entry, true
}

func (c *pageCache) put(key string, entry cachedPage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= pageCacheEntries {
		c.entries = make(map[string]cachedPage, pageCacheEntries)
	}
	c.entries[key] = entry
}

// New builds a Renderer. themesDir holds one directory per installed theme.
func New(st *store.Store, themesDir string, opts Options) *Renderer {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	isAdmin := opts.IsAdmin
	if isAdmin == nil {
		isAdmin = func(context.Context) bool { return false }
	}
	return &Renderer{
		store:     st,
		themesDir: themesDir,
		logger:    logger,
		isAdmin:   isAdmin,
		templates: map[string]*template.Template{"": mustParse(defaultTemplate)},
	}
}

// handler is the routed status page endpoints plus the custom domain lookup,
// so the server can hand a request on a configured host straight to it.
type handler struct {
	renderer *Renderer
	mux      *http.ServeMux
}

func (h *handler) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	h.mux.ServeHTTP(w, req)
}

// DomainSlug returns the slug of the page served on a host.
func (h *handler) DomainSlug(ctx context.Context, host string) (string, bool) {
	return h.renderer.DomainSlug(ctx, host)
}

// Handler routes the status page endpoints.
func (r *Renderer) Handler() *handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", r.handleRoot)
	mux.HandleFunc("GET /status/{slug}", r.handlePage)
	mux.HandleFunc("GET /status/{slug}/data.json", r.handleData)
	mux.HandleFunc("GET /status/{slug}/theme.css", r.handleThemeCSS)
	mux.HandleFunc("GET /status/{slug}/logo", r.handleLogo)
	mux.HandleFunc("GET /status/{slug}/badge", r.handlePageBadge)
	mux.HandleFunc("GET /status/{slug}/badge/{monitorID}", r.handleMonitorBadge)
	mux.HandleFunc("GET /status/{slug}/rss.xml", r.handleFeed)
	mux.HandleFunc("GET /status/{slug}/manifest.json", r.handleManifest)
	return &handler{renderer: r, mux: mux}
}

// handleRoot sends a visitor to the page the installation opens on.
func (r *Renderer) handleRoot(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	pages, err := r.store.ListStatusPages(ctx)
	if err != nil {
		r.fail(w, req, err)
		return
	}
	slug := ""
	if cfg, err := settings.Load(ctx, r.store); err == nil && cfg.EntryPageSlug != "" {
		for _, page := range pages {
			if page.Slug == cfg.EntryPageSlug {
				slug = page.Slug
			}
		}
	}
	if slug == "" && len(pages) > 0 {
		slug = pages[0].Slug
	}
	if slug == "" {
		http.NotFound(w, req)
		return
	}
	// An explicit choice on the entry address belongs to the page it lands
	// on: carry it through the redirect instead of dropping it.
	target := "/status/" + slug
	if choice, ok := explicitLanguage(req); ok {
		rememberLanguage(w, req)
		target += "?lang=" + string(choice)
	}
	http.Redirect(w, req, target, http.StatusFound)
}

func (r *Renderer) handlePage(w http.ResponseWriter, req *http.Request) {
	page, ok := r.pageForRequest(w, req)
	if !ok {
		return
	}
	now := time.Now().UTC()
	cursor := historyCursor(req, now)
	language := effectiveLanguage(page.Language, req)
	explicit, _ := explicitLanguage(req)
	// The explicit choice is part of the key beside the resolved language:
	// build stamps it into the history links, so a ?lang= render and a
	// cookie-only render of the same language are different documents and
	// must not share a cache entry.
	key := strconv.FormatInt(page.ID, 10) + "|" + cursor.Format(time.RFC3339Nano) + "|" + string(language) + "|" + string(explicit)

	entry, cached := r.cache.get(key, now)
	if !cached {
		data, err := r.build(req.Context(), page, now, cursor, language, historyCursorParam(req), string(explicit))
		if err != nil {
			r.fail(w, req, err)
			return
		}
		var rendered bytes.Buffer
		if err := r.templateFor(page.ThemeID).Execute(&rendered, data); err != nil {
			r.fail(w, req, err)
			return
		}
		sum := sha256.Sum256(rendered.Bytes())
		entry = cachedPage{at: now, etag: `"` + hex.EncodeToString(sum[:16]) + `"`, body: rendered.Bytes()}
		r.cache.put(key, entry)
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	// The rendered language depends on two request inputs, so a downstream
	// cache must key on them rather than serve one visitor's language to all.
	w.Header().Set("Vary", "Accept-Language, Cookie")
	rememberLanguage(w, req)
	w.Header().Set("ETag", entry.etag)
	w.Header().Set("Content-Security-Policy", pagePolicy(page))
	if !page.SearchEngineIndex {
		w.Header().Set("X-Robots-Tag", "noindex")
	}
	if req.Header.Get("If-None-Match") == entry.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if _, err := w.Write(entry.body); err != nil {
		r.logger.Error("write status page", "slug", page.Slug, "error", err)
	}
}

func (r *Renderer) handleData(w http.ResponseWriter, req *http.Request) {
	page, ok := r.pageForRequest(w, req)
	if !ok {
		return
	}
	now := time.Now().UTC()
	explicit, _ := explicitLanguage(req)
	data, err := r.build(req.Context(), page, now, historyCursor(req, now), effectiveLanguage(page.Language, req), historyCursorParam(req), string(explicit))
	if err != nil {
		r.fail(w, req, err)
		return
	}
	// The JSON document varies with the same inputs as the HTML one, so it
	// declares them the same way and remembers an explicit choice too;
	// without this a shared cache could serve one visitor's language to all.
	w.Header().Set("Vary", "Accept-Language, Cookie")
	w.Header().Set("Cache-Control", "no-cache")
	rememberLanguage(w, req)
	writeJSON(w, http.StatusOK, data)
}

func (r *Renderer) handleThemeCSS(w http.ResponseWriter, req *http.Request) {
	page, ok := r.pageForRequest(w, req)
	if !ok {
		return
	}
	css := page.CustomCSS
	if page.ThemeID != "" {
		theme, err := LoadThemeCSS(r.themesDir, page.ThemeID)
		if err == nil {
			css = string(theme) + "\n" + css
		}
	}
	if strings.TrimSpace(css) == "" {
		http.NotFound(w, req)
		return
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if _, err := w.Write([]byte(css)); err != nil {
		r.logger.Error("write theme css", "error", err)
	}
}

func (r *Renderer) handleLogo(w http.ResponseWriter, req *http.Request) {
	page, ok := r.pageForRequest(w, req)
	if !ok {
		return
	}
	payload, contentType := page.Logo, page.LogoMIME
	if len(payload) == 0 {
		if page.ThemeID == "" {
			http.NotFound(w, req)
			return
		}
		theme, mime, err := LoadThemeLogo(r.themesDir, page.ThemeID)
		if err != nil {
			http.NotFound(w, req)
			return
		}
		payload, contentType = theme, mime
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// The logo is bytes somebody chose. Served as an SVG this route is reachable
	// without a session, and a browser that opens it directly treats it as an
	// active document, so script execution has to be blocked here rather than in
	// the page that embeds it.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.Header().Set("Cache-Control", "no-cache")
	if _, err := w.Write(payload); err != nil {
		r.logger.Error("write logo", "error", err)
	}
}

// handlePageBadge renders the availability of every monitor on the page.
func (r *Renderer) handlePageBadge(w http.ResponseWriter, req *http.Request) {
	page, ok := r.publicPage(w, req)
	if !ok {
		return
	}
	now := time.Now().UTC()
	ids := monitorIDs(visibleGroups(page))
	points, err := r.store.UptimeSummaryForMonitors(req.Context(), ids, now.Add(-24*time.Hour), now)
	if err != nil {
		r.fail(w, req, err)
		return
	}
	monitors, err := r.store.ListMonitorsForIDs(req.Context(), ids)
	if err != nil {
		r.fail(w, req, err)
		return
	}
	bound := boundByMonitor(monitors)
	allowed := probeFilter(page.ProbeScope)
	total, ok2 := 0, 0
	for _, point := range points {
		if _, ok := bound[point.MonitorID][point.ProbeID]; !ok {
			continue
		}
		if !allowed(point.ProbeID) {
			continue
		}
		total += point.Total
		ok2 += point.OK
	}
	ratio := 0.0
	if total > 0 {
		ratio = float64(ok2) / float64(total)
	}
	r.writeBadge(w, page.Title, ratio, total > 0)
}

// handleMonitorBadge renders the availability of one monitor of the page.
//
// Badges stay public even when the page itself is password protected: they are
// meant to be embedded in a README, where a browser cannot answer a challenge.
// They only ever say how available a named thing was.
func (r *Renderer) handleMonitorBadge(w http.ResponseWriter, req *http.Request) {
	page, ok := r.publicPage(w, req)
	if !ok {
		return
	}
	monitorID, err := strconv.ParseInt(req.PathValue("monitorID"), 10, 64)
	if err != nil || !pageHasMonitor(page, monitorID) {
		http.NotFound(w, req)
		return
	}
	monitor, err := r.store.GetMonitor(req.Context(), monitorID)
	if err != nil {
		http.NotFound(w, req)
		return
	}
	now := time.Now().UTC()
	points, err := r.store.UptimeSummaryForMonitors(req.Context(), []int64{monitorID}, now.Add(-24*time.Hour), now)
	if err != nil {
		r.fail(w, req, err)
		return
	}
	ratio, known := monitorUptime(points, scopedProbes(probeFilter(page.ProbeScope), monitor.ProbeIDs))
	r.writeBadge(w, monitor.Name, ratio, known)
}

func (r *Renderer) writeBadge(w http.ResponseWriter, label string, ratio float64, known bool) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-cache")
	if _, err := w.Write(UptimeBadge(label, ratio, known)); err != nil {
		r.logger.Error("write badge", "error", err)
	}
}

// effectiveLanguage resolves the language one request renders in: an
// explicit choice (?lang=, then the remembered cookie) wins over the page's
// own setting, which in turn wins over negotiation.
func effectiveLanguage(setting string, req *http.Request) Language {
	requested := req.URL.Query().Get("lang")
	if requested == "" {
		if cookie, err := req.Cookie(languageCookie); err == nil {
			requested = cookie.Value
		}
	}
	return resolveLanguageForRequest(setting, requested, req.Header.Get("Accept-Language"))
}

// explicitLanguage reads and validates the visitor's explicit ?lang= choice.
func explicitLanguage(req *http.Request) (Language, bool) {
	choice, err := ParseLanguage(req.URL.Query().Get("lang"))
	if err != nil || choice == LanguageAuto {
		return "", false
	}
	return choice, true
}

// rememberLanguage stores an explicit ?lang= choice so later visits without
// the parameter keep it, and clears that cookie again on ?lang=auto, which
// is the visitor handing the choice back to the browser language. Cookie-
// sourced choices are not rewritten: the cookie already carries them, and
// refreshing its age on every page view would keep a choice alive that the
// visitor may have long abandoned.
func rememberLanguage(w http.ResponseWriter, req *http.Request) {
	if requestedAuto(req) {
		clearLanguageCookie(w)
		return
	}
	choice, ok := explicitLanguage(req)
	if !ok {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     languageCookie,
		Value:    string(choice),
		Path:     "/",
		MaxAge:   int(languageCookieMaxAge / time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		// No Secure: instances are commonly served over plain HTTP on a
		// LAN, where browsers would drop a Secure cookie, and the value is
		// only a display preference.
	})
}

// requestedAuto reports a visitor explicitly asking for automatic language
// selection. An absent parameter also parses to auto, so it must be ruled
// out first: only a submitted ?lang=auto clears a remembered choice.
func requestedAuto(req *http.Request) bool {
	if strings.TrimSpace(req.URL.Query().Get("lang")) == "" {
		return false
	}
	choice, err := ParseLanguage(req.URL.Query().Get("lang"))
	return err == nil && choice == LanguageAuto
}

func clearLanguageCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     languageCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// languageOptions lists every language the switcher offers, marking the one
// this response renders in. Each option links to the same page in that
// language, carrying the history cursor along so switching does not jump
// back to the newest page. The href is query-only, so it resolves against
// whatever path served the page, custom domains included. The auto entry
// comes first and is never the marked one: a response always renders in a
// concrete language, so the current marker stays on that language while
// auto remains the way back to following the browser.
func languageOptions(current Language, before string) []LanguageOption {
	options := make([]LanguageOption, 0, len(Languages()))
	for _, language := range Languages() {
		query := "lang=" + string(language)
		if before != "" {
			query = "before=" + url.QueryEscape(before) + "&" + query
		}
		name := languageNames[language]
		if language == LanguageAuto {
			// Auto has no endonym; its label is written in the language this
			// response renders in, from that language's catalog.
			name = current.text("languageAuto")
		}
		options = append(options, LanguageOption{
			Code:    string(language),
			Name:    name,
			Current: language == current,
			Href:    "?" + query,
		})
	}
	return options
}

// historyCursor reads where in the incident history a request wants to start.
// An unparsable cursor is ignored rather than rejected, so a stale link still
// shows the newest page.
func historyCursor(req *http.Request, now time.Time) time.Time {
	raw := req.URL.Query().Get("before")
	if raw == "" {
		return now
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return now
	}
	return parsed.UTC()
}

// historyCursorParam is the canonical form of the request's history cursor
// for carrying into the switcher links: the parsed instant, normalised,
// or empty when the parameter is absent or unreadable (in which case the
// cursor resolves to the newest page anyway). Normalising keeps one cached
// render from echoing whichever spelling of the instant arrived first.
func historyCursorParam(req *http.Request) string {
	raw := req.URL.Query().Get("before")
	if raw == "" {
		return ""
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return ""
	}
	return parsed.UTC().Format(time.RFC3339Nano)
}

// handleFeed serves the incidents of a page as RSS. A feed reader follows the
// page's own access rules, so a locked page keeps its feed locked.
func (r *Renderer) handleFeed(w http.ResponseWriter, req *http.Request) {
	page, ok := r.pageForRequest(w, req)
	if !ok {
		return
	}
	ctx := req.Context()
	now := time.Now().UTC()

	ids := monitorIDs(visibleGroups(page))
	monitors, err := r.store.ListMonitorsForIDs(ctx, ids)
	if err != nil {
		r.fail(w, req, err)
		return
	}
	incidents, err := r.store.ListIncidentsForMonitors(ctx, ids, now.AddDate(0, 0, -90), now, rssItemLimit)
	if err != nil {
		r.fail(w, req, err)
		return
	}
	// A detached location's incidents are not the monitor's story any more.
	bound := boundByMonitor(monitors)
	attached := incidents[:0]
	for _, incident := range incidents {
		if _, ok := bound[incident.MonitorID][incident.ProbeID]; ok {
			attached = append(attached, incident)
		}
	}
	incidents = attached

	feed := buildFeed(page, absoluteURL(req, "/status/"+page.Slug), pageMonitorNames(page, monitors), pageMonitorTargets(monitors), incidents, now)
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if _, err := io.WriteString(w, xml.Header); err != nil {
		return
	}
	if err := xml.NewEncoder(w).Encode(feed); err != nil {
		r.logger.Error("encode status feed", "slug", page.Slug, "error", err)
	}
}

// webManifest is the subset of a web app manifest a status page needs.
type webManifest struct {
	Name            string         `json:"name"`
	ShortName       string         `json:"short_name"`
	StartURL        string         `json:"start_url"`
	Display         string         `json:"display"`
	BackgroundColor string         `json:"background_color"`
	ThemeColor      string         `json:"theme_color"`
	Icons           []manifestIcon `json:"icons,omitempty"`
}

type manifestIcon struct {
	Src   string `json:"src"`
	Sizes string `json:"sizes"`
	Type  string `json:"type,omitempty"`
}

func (r *Renderer) handleManifest(w http.ResponseWriter, req *http.Request) {
	page, ok := r.publicPage(w, req)
	if !ok {
		return
	}
	manifest := webManifest{
		Name:            page.Title,
		ShortName:       page.Title,
		StartURL:        "/status/" + page.Slug,
		Display:         "standalone",
		BackgroundColor: "#f7f8fa",
		ThemeColor:      "#2f9e6b",
	}
	contentType := page.LogoMIME
	if len(page.Logo) == 0 && page.ThemeID != "" {
		if _, mime, err := LoadThemeLogo(r.themesDir, page.ThemeID); err == nil {
			contentType = mime
		}
	}
	if contentType != "" {
		manifest.Icons = []manifestIcon{{Src: "/status/" + page.Slug + "/logo", Sizes: "any", Type: contentType}}
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(manifest)
}

// pageForRequest resolves the page a request addresses and applies its access
// rules. It writes the response itself when the request must not continue.
func (r *Renderer) pageForRequest(w http.ResponseWriter, req *http.Request) (model.StatusPage, bool) {
	page, ok := r.resolve(w, req)
	if !ok {
		return model.StatusPage{}, false
	}
	if !page.Published && !r.isAdmin(req.Context()) {
		http.NotFound(w, req)
		return model.StatusPage{}, false
	}
	if page.HasPassword() && !r.isAdmin(req.Context()) && !r.authorized(w, req, page) {
		return model.StatusPage{}, false
	}
	return page, true
}

// publicPage resolves a page for the routes that must stay reachable without a
// password: an unpublished page is still hidden, because that is a deliberate
// "not yet" rather than a secret.
func (r *Renderer) publicPage(w http.ResponseWriter, req *http.Request) (model.StatusPage, bool) {
	page, ok := r.resolve(w, req)
	if !ok {
		return model.StatusPage{}, false
	}
	if !page.Published && !r.isAdmin(req.Context()) {
		http.NotFound(w, req)
		return model.StatusPage{}, false
	}
	return page, true
}

func (r *Renderer) resolve(w http.ResponseWriter, req *http.Request) (model.StatusPage, bool) {
	slug := req.PathValue("slug")
	if !ValidSlug(slug) {
		http.NotFound(w, req)
		return model.StatusPage{}, false
	}
	page, err := r.store.GetStatusPageBySlug(req.Context(), slug)
	if err != nil {
		if !isNotFound(err) {
			r.fail(w, req, err)
		} else {
			http.NotFound(w, req)
		}
		return model.StatusPage{}, false
	}
	return page, true
}

// authorized enforces the optional page password.
func (r *Renderer) authorized(w http.ResponseWriter, req *http.Request, page model.StatusPage) bool {
	_, password, ok := req.BasicAuth()
	if ok {
		if valid, err := auth.VerifyPassword(password, page.PasswordHash); err == nil && valid {
			return true
		}
	}
	w.Header().Set("WWW-Authenticate", `Basic realm="status"`)
	http.Error(w, "authentication required", http.StatusUnauthorized)
	return false
}

func (r *Renderer) fail(w http.ResponseWriter, req *http.Request, err error) {
	r.logger.Error("status page request failed", "path", req.URL.Path, "error", err)
	http.Error(w, "status page is unavailable", http.StatusInternalServerError)
}

func isNotFound(err error) bool { return errors.Is(err, store.ErrNotFound) }

// build assembles everything one page shows, in a fixed number of queries
// however many monitors the page carries.
func (r *Renderer) build(ctx context.Context, page model.StatusPage, now, before time.Time, language Language, beforeParam, langParam string) (pageData, error) {
	cfg, err := settings.Load(ctx, r.store)
	if err != nil {
		return pageData{}, err
	}

	groups := visibleGroups(page)
	ids := monitorIDs(groups)

	monitors, err := r.store.ListMonitorsForIDs(ctx, ids)
	if err != nil {
		return pageData{}, fmt.Errorf("list monitors: %w", err)
	}
	monitorByID := make(map[int64]model.Monitor, len(monitors))
	for _, m := range monitors {
		monitorByID[m.ID] = m
	}

	states, err := r.store.ListMonitorStatesForMonitors(ctx, ids)
	if err != nil {
		return pageData{}, fmt.Errorf("list monitor states: %w", err)
	}
	statesByMonitor := make(map[int64][]model.MonitorState, len(ids))
	for _, st := range states {
		statesByMonitor[st.MonitorID] = append(statesByMonitor[st.MonitorID], st)
	}

	points, err := r.store.UptimeSummaryForMonitors(ctx, ids, now.Add(-24*time.Hour), now)
	if err != nil {
		return pageData{}, err
	}
	pointsByMonitor := make(map[int64][]store.UptimePoint, len(ids))
	for _, point := range points {
		pointsByMonitor[point.MonitorID] = append(pointsByMonitor[point.MonitorID], point)
	}

	allowed := probeFilter(page.ProbeScope)
	barDays := clampInt(page.BarDays, 1, maxBarDays, defaultBarDays)

	var (
		certExpiry   map[int64]time.Time
		domainExpiry map[int64]time.Time
	)
	if page.ShowCertificateExpiry {
		certExpiry, err = r.store.LatestCertExpiryForMonitors(ctx, ids)
		if err != nil {
			return pageData{}, err
		}
		domainExpiry, err = r.store.LatestDomainExpiryForMonitors(ctx, ids)
		if err != nil {
			return pageData{}, err
		}
	}

	onPage := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		onPage[id] = struct{}{}
	}
	activeWindows, err := r.store.ListActiveMaintenances(ctx, now)
	if err != nil {
		return pageData{}, err
	}
	underMaintenance := make(map[int64]struct{})
	maintenanceViews := make([]maintenanceView, 0, len(activeWindows))
	for _, window := range activeWindows {
		linked := false
		for _, id := range window.StatusPageIDs {
			if id == page.ID {
				linked = true
			}
		}
		covers := false
		for _, id := range window.MonitorIDs {
			if _, ok := onPage[id]; ok {
				covers = true
				underMaintenance[id] = struct{}{}
			}
		}
		if linked || covers {
			maintenanceViews = append(maintenanceViews, maintenanceView{
				Title:       window.Title,
				Description: RenderMarkdown(window.Description),
				Schedule:    maintenanceSchedule(window),
			})
		}
	}

	var (
		dailyByMonitor map[int64][]store.DailyPoint
		beatsByMonitor map[int64][]model.CheckResult
	)
	if page.BarMode == model.BarModeBeats {
		beats, err := r.store.RecentBeatsForMonitors(ctx, ids, now.AddDate(0, 0, -beatsWindowDays), now, beatsShown)
		if err != nil {
			return pageData{}, err
		}
		beatsByMonitor = make(map[int64][]model.CheckResult, len(ids))
		for _, beat := range beats {
			beatsByMonitor[beat.MonitorID] = append(beatsByMonitor[beat.MonitorID], beat)
		}
	} else {
		daily, err := r.store.DailyUptimeForMonitors(ctx, ids, now.AddDate(0, 0, -barDays).Truncate(24*time.Hour), now)
		if err != nil {
			return pageData{}, err
		}
		dailyByMonitor = make(map[int64][]store.DailyPoint, len(ids))
		for _, point := range daily {
			dailyByMonitor[point.MonitorID] = append(dailyByMonitor[point.MonitorID], point)
		}
	}

	snippet, _ := analytics(page)
	data := pageData{
		Lang:              string(language),
		Languages:         languageOptions(language, beforeParam),
		Before:            beforeParam,
		translations:      translations{language: language},
		Title:             page.Title,
		Analytics:         snippet,
		Description:       RenderMarkdown(page.Description),
		Footer:            RenderMarkdown(page.FooterText),
		OnlyLastHeartbeat: page.ShowOnlyLastHeartbeat,
		RSSURL:            "/status/" + page.Slug + "/rss.xml",
		GeneratedAt:       now.Format(time.RFC3339),
		AllowIndexing:     page.SearchEngineIndex,
		RefreshSec:        page.AutoRefreshSec,
		Timezone:          cfg.Timezone,
		ColorScheme:       colorScheme(page.ColorScheme),
		ShowPoweredBy:     page.ShowPoweredBy,
		ShowTags:          page.ShowTags,
		Maintenances:      maintenanceViews,
	}
	if page.ThemeID != "" || strings.TrimSpace(page.CustomCSS) != "" {
		data.ThemeURL = "/status/" + page.Slug + "/theme.css"
	}
	if len(page.Logo) > 0 {
		data.LogoURL = "/status/" + page.Slug + "/logo"
	} else if page.ThemeID != "" {
		if _, _, err := LoadThemeLogo(r.themesDir, page.ThemeID); err == nil {
			data.LogoURL = "/status/" + page.Slug + "/logo"
		}
	}

	worst := model.StatusUp
	rendered := 0
	names := make(map[int64]string, len(ids))
	targets := make(map[int64]string, len(ids))
	for _, group := range groups {
		view := groupView{Name: group.Name}
		for _, entry := range group.Monitors {
			monitor, ok := monitorByID[entry.MonitorID]
			if !ok {
				// The monitor was deleted; the cascade removed the entry, so this
				// only happens if the page was read inside a transaction.
				continue
			}
			name := entry.CustomName
			if name == "" {
				name = monitor.Name
			}
			names[monitor.ID] = name
			targets[monitor.ID] = monitor.Target

			row := monitorView{
				ID:      monitor.ID,
				Name:    name,
				LinkURL: entry.LinkURL,
				Status:  string(model.StatusPending),
			}
			// The data document always carries the tags; whether the page draws
			// them is the page's own decision.
			row.Tags = monitor.Tags
			scoped := scopedProbes(allowed, monitor.ProbeIDs)
			if _, ok := underMaintenance[monitor.ID]; ok {
				row.Maintenance = true
				row.Status = "maintenance"
			} else if !monitor.Enabled {
				row.Status = "paused"
			} else {
				status, message := monitorStatus(statesByMonitor[monitor.ID], scoped)
				row.Status = string(status)
				row.LastMessage = publicMessage(message, monitor.Target)
				switch status {
				case model.StatusDown:
					worst = model.StatusDown
				case model.StatusPending:
					if worst == model.StatusUp {
						worst = model.StatusPending
					}
				}
			}
			// A certificate and a registration are the same question to a
			// visitor, so the one that runs out first is the one shown.
			if notAfter, subject, ok := soonestExpiry(certExpiry[monitor.ID], domainExpiry[monitor.ID]); ok {
				row.CertDays = int(now.Sub(notAfter).Hours() / -24)
				row.CertSubject = subject
				row.HasCert = true
			}
			row.Uptime, row.HasUptime = monitorUptime(pointsByMonitor[monitor.ID], scoped)
			if beatsByMonitor != nil {
				row.Beats = beatBars(beatsByMonitor[monitor.ID], scoped, beatsShown)
			} else {
				row.Days = dayBars(dailyByMonitor[monitor.ID], scoped, now, barDays)
			}
			if page.ShowOnlyLastHeartbeat {
				row.Beats = newestOnly(row.Beats)
				row.Days = newestOnly(row.Days)
			}
			view.Monitors = append(view.Monitors, row)
			rendered++
		}
		data.Groups = append(data.Groups, view)
	}

	data.Overall = string(worst)
	if rendered == 0 {
		data.Overall = "empty"
	} else if len(data.Maintenances) > 0 && worst != model.StatusDown {
		data.Overall = "maintenance"
	}

	announcements, err := r.store.ListPageAnnouncements(ctx, page.ID)
	if err != nil {
		return pageData{}, err
	}
	for _, announcement := range announcements {
		if !announcement.Active {
			continue
		}
		if announcement.EndedAt != nil && !announcement.EndedAt.After(now) {
			continue
		}
		view := announcementView{
			Title:     announcement.Title,
			Content:   RenderMarkdown(announcement.Content),
			Style:     announcement.Style,
			Pinned:    announcement.Pinned,
			StartedAt: announcement.StartedAt.Format(time.RFC3339),
		}
		if announcement.EndedAt != nil {
			view.EndedAt = announcement.EndedAt.Format(time.RFC3339)
		}
		data.Announcements = append(data.Announcements, view)
	}

	history, older, err := r.history(ctx, page, ids, names, targets, before, cfg.Timezone)
	if err != nil {
		return pageData{}, err
	}
	data.History = history
	data.OlderURL = older
	// A history link keeps an explicit ?lang= choice; a cookie-sourced one
	// needs no help, because the cookie rides along on its own.
	if data.OlderURL != "" && langParam != "" {
		data.OlderURL += "&lang=" + langParam
	}

	incidents, err := r.store.ListIncidentsForMonitors(ctx, ids, now.AddDate(0, 0, -openIncidentWindowDays), now, 20)
	if err != nil {
		return pageData{}, err
	}
	for _, incident := range incidents {
		if incident.ResolvedAt != nil {
			continue
		}
		data.Incidents = append(data.Incidents, incidentView{
			MonitorName: names[incident.MonitorID],
			ProbeID:     incident.ProbeID,
			StartedAt:   incident.StartedAt.Format(time.RFC3339),
			Since:       humanDuration(now.Sub(incident.StartedAt)),
			Error:       publicMessage(incident.LastError, monitorByID[incident.MonitorID].Target),
		})
	}
	return data, nil
}

// history returns one page of past incidents, newest first, grouped by day in
// the page's timezone, and the address of the next page when there is one.
func (r *Renderer) history(
	ctx context.Context,
	page model.StatusPage,
	ids []int64,
	names map[int64]string,
	targets map[int64]string,
	before time.Time,
	timezone string,
) ([]historyDay, string, error) {
	auto, err := r.store.ListIncidentHistoryForMonitors(ctx, ids, before, historyPageSize+1)
	if err != nil {
		return nil, "", err
	}
	manual, err := r.store.ListEndedPageAnnouncementsBefore(ctx, page.ID, before, historyPageSize+1)
	if err != nil {
		return nil, "", err
	}

	entries := make([]historyEntry, 0, len(auto)+len(manual))
	for _, incident := range auto {
		if incident.ResolvedAt == nil {
			// Still running, so it belongs to the ongoing list instead.
			continue
		}
		name := names[incident.MonitorID]
		if name == "" {
			name = fmt.Sprintf("monitor %d", incident.MonitorID)
		}
		entries = append(entries, historyEntry{
			Title:     name + " was down",
			Detail:    publicMessage(incident.LastError, targets[incident.MonitorID]),
			StartedAt: incident.StartedAt.Format(time.RFC3339),
			Duration:  humanDuration(incident.ResolvedAt.Sub(incident.StartedAt)),
			at:        incident.StartedAt,
		})
	}
	for _, announcement := range manual {
		entry := historyEntry{
			Title:     announcement.Title,
			Detail:    announcement.Content,
			StartedAt: announcement.StartedAt.Format(time.RFC3339),
			at:        announcement.StartedAt,
		}
		if announcement.EndedAt != nil {
			entry.Duration = humanDuration(announcement.EndedAt.Sub(announcement.StartedAt))
		}
		entries = append(entries, entry)
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].at.After(entries[j].at) })
	older := ""
	if len(entries) > historyPageSize {
		entries = entries[:historyPageSize]
		// The cursor is the exact instant of the oldest row shown, so the next
		// page starts strictly before it and cannot repeat it.
		oldest := entries[len(entries)-1].at.Format(time.RFC3339Nano)
		older = "/status/" + page.Slug + "?before=" + url.QueryEscape(oldest)
	}
	if len(entries) == 0 {
		return nil, "", nil
	}

	location, err := model.Location(timezone)
	if err != nil {
		location = time.UTC
	}
	days := make([]historyDay, 0, len(entries))
	for _, entry := range entries {
		date := entry.at.In(location).Format("2006-01-02")
		if len(days) == 0 || days[len(days)-1].Date != date {
			days = append(days, historyDay{Date: date})
		}
		days[len(days)-1].Entries = append(days[len(days)-1].Entries, entry)
	}
	return days, older, nil
}

// maintenanceSchedule renders the window in the one line a visitor needs.
func maintenanceSchedule(m model.Maintenance) string {
	location, err := model.Location(m.Timezone)
	if err != nil {
		location = time.UTC
	}
	switch m.Strategy {
	case model.MaintenanceSingle:
		const layout = "2006-01-02 15:04 MST"
		return m.StartAt.In(location).Format(layout) + " → " + m.EndAt.In(location).Format(layout)
	case model.MaintenanceRecurring:
		return fmt.Sprintf("Every %s, %s–%s (%s)", m.Recurrence, m.WindowStart, m.WindowEnd, m.Timezone)
	default:
		return "Until further notice"
	}
}

// visibleGroups drops the groups an operator hid, keeping the stored order.
func visibleGroups(page model.StatusPage) []model.StatusPageGroup {
	out := make([]model.StatusPageGroup, 0, len(page.Groups))
	for _, group := range page.Groups {
		if group.Visible {
			out = append(out, group)
		}
	}
	return out
}

func monitorIDs(groups []model.StatusPageGroup) []int64 {
	seen := make(map[int64]struct{})
	out := make([]int64, 0, len(groups))
	for _, group := range groups {
		for _, entry := range group.Monitors {
			if _, ok := seen[entry.MonitorID]; ok {
				continue
			}
			seen[entry.MonitorID] = struct{}{}
			out = append(out, entry.MonitorID)
		}
	}
	return out
}

// pageMonitorNames resolves every monitor of a page to the name it is shown
// under there, which is the per-page override when one is set.
func pageMonitorNames(page model.StatusPage, monitors []model.Monitor) map[int64]string {
	byID := make(map[int64]string, len(monitors))
	for _, monitor := range monitors {
		byID[monitor.ID] = monitor.Name
	}
	for _, group := range page.Groups {
		for _, entry := range group.Monitors {
			if entry.CustomName != "" {
				byID[entry.MonitorID] = entry.CustomName
			}
		}
	}
	return byID
}

// pageMonitorTargets maps each monitor to the address it checks, for
// scrubbing public renderings of its check messages (see publicMessage).
func pageMonitorTargets(monitors []model.Monitor) map[int64]string {
	targets := make(map[int64]string, len(monitors))
	for _, monitor := range monitors {
		targets[monitor.ID] = monitor.Target
	}
	return targets
}

// newestOnly keeps the last bar of a strip, which is the most recent reading.
func newestOnly[T any](bars []T) []T {
	if len(bars) <= 1 {
		return bars
	}
	return bars[len(bars)-1:]
}

func pageHasMonitor(page model.StatusPage, monitorID int64) bool {
	for _, group := range page.Groups {
		for _, entry := range group.Monitors {
			if entry.MonitorID == monitorID {
				return true
			}
		}
	}
	return false
}

// probeFilter reports whether a probe's readings belong on the page.
func probeFilter(scope string) func(string) bool {
	switch scope {
	case "", model.ProbeScopeLocal:
		return func(id string) bool { return id == model.LocalProbeID }
	case model.ProbeScopeAll:
		return func(string) bool { return true }
	default:
		allowed := make(map[string]struct{})
		for _, part := range strings.Split(scope, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				allowed[trimmed] = struct{}{}
			}
		}
		return func(id string) bool {
			_, ok := allowed[id]
			return ok
		}
	}
}

// scopedProbes intersects a page's probe scope with the locations a monitor
// is attached to. Readings from a location that was detached from the
// monitor (or deleted) must not count anywhere: not on the monitor's row,
// not in its uptime, and not in the badges.
func scopedProbes(allowed func(string) bool, bound []string) func(string) bool {
	set := make(map[string]struct{}, len(bound))
	for _, id := range bound {
		set[id] = struct{}{}
	}
	return func(id string) bool {
		if _, ok := set[id]; !ok {
			return false
		}
		return allowed(id)
	}
}

// boundByMonitor maps each monitor to the set of locations it is attached to.
func boundByMonitor(monitors []model.Monitor) map[int64]map[string]struct{} {
	bound := make(map[int64]map[string]struct{}, len(monitors))
	for _, m := range monitors {
		set := make(map[string]struct{}, len(m.ProbeIDs))
		for _, probeID := range m.ProbeIDs {
			set[probeID] = struct{}{}
		}
		bound[m.ID] = set
	}
	return bound
}

// monitorStatus reduces the readings of the monitor's attached probes in
// scope to one verdict. A single location reporting down is enough to call
// the monitor down.
func monitorStatus(states []model.MonitorState, allowed func(string) bool) (model.MonitorStatus, string) {
	status := model.StatusPending
	message := ""
	seen := false
	for _, st := range states {
		if !allowed(st.ProbeID) {
			continue
		}
		seen = true
		if st.Status == model.StatusDown {
			return model.StatusDown, st.LastMessage
		}
		if st.Status == model.StatusUp {
			status = model.StatusUp
			if message == "" {
				message = st.LastMessage
			}
		}
	}
	if !seen {
		return model.StatusPending, ""
	}
	return status, message
}

// monitorUptime reports the worst availability across the probes in scope, so a
// page that shows every location does not average a broken one away.
func monitorUptime(points []store.UptimePoint, allowed func(string) bool) (float64, bool) {
	ratio := 0.0
	found := false
	for _, point := range points {
		if !allowed(point.ProbeID) || point.Total == 0 {
			continue
		}
		value := point.Ratio()
		if !found || value < ratio {
			ratio = value
		}
		found = true
	}
	return ratio, found
}

func dayBars(points []store.DailyPoint, allowed func(string) bool, now time.Time, days int) []dayBar {
	byDay := make(map[string][]store.DailyPoint, len(points))
	for _, point := range points {
		if allowed(point.ProbeID) {
			byDay[point.Day] = append(byDay[point.Day], point)
		}
	}

	bars := make([]dayBar, 0, days)
	for i := days - 1; i >= 0; i-- {
		day := now.AddDate(0, 0, -i).Format("2006-01-02")
		bar := dayBar{Date: day, Class: "none"}
		ratio, total, found := 0.0, 0, false
		for _, point := range byDay[day] {
			if point.Total == 0 {
				continue
			}
			value := float64(point.OK) / float64(point.Total)
			if !found || value < ratio {
				ratio = value
			}
			total += point.Total
			found = true
		}
		if found {
			bar.Ratio = ratio
			bar.Total = total
			bar.Class = classForRatio(ratio)
		}
		bars = append(bars, bar)
	}
	return bars
}

func beatBars(results []model.CheckResult, allowed func(string) bool, limit int) []beatBar {
	filtered := make([]model.CheckResult, 0, len(results))
	for _, result := range results {
		if allowed(result.ProbeID) {
			filtered = append(filtered, result)
		}
	}
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].At.After(filtered[j].At) })
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}

	bars := make([]beatBar, 0, len(filtered))
	for i := len(filtered) - 1; i >= 0; i-- {
		result := filtered[i]
		class := "up"
		if !result.OK {
			class = "down"
		}
		bars = append(bars, beatBar{
			At:        result.At.Format(time.RFC3339),
			OK:        result.OK,
			LatencyMs: result.LatencyMs,
			Class:     class,
		})
	}
	return bars
}

func classForRatio(ratio float64) string {
	switch {
	case ratio >= 0.999:
		return "up"
	case ratio >= 0.9:
		return "degraded"
	default:
		return "down"
	}
}

func colorScheme(value string) string {
	switch value {
	case model.ColorSchemeLight, model.ColorSchemeDark:
		return value
	default:
		return model.ColorSchemeAuto
	}
}

func clampInt(value, low, high, fallback int) int {
	if value <= 0 {
		return fallback
	}
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

// templateFor returns the template for a theme, falling back to the built-in
// one when the theme does not override it.
func (r *Renderer) templateFor(themeID string) *template.Template {
	if themeID == "" {
		return r.templates[""]
	}
	r.mu.RLock()
	tmpl, ok := r.templates[themeID]
	r.mu.RUnlock()
	if ok {
		return tmpl
	}

	source, err := LoadThemeTemplate(r.themesDir, themeID)
	if err != nil {
		return r.templates[""]
	}
	parsed, err := template.New("status").Funcs(templateFuncs).Parse(source)
	if err != nil {
		r.logger.Error("theme status template is invalid", "theme", themeID, "error", err)
		return r.templates[""]
	}

	r.mu.Lock()
	r.templates[themeID] = parsed
	r.mu.Unlock()
	return parsed
}

// InvalidateTheme drops a cached theme template so a reinstall takes effect
// without restarting the host.
func (r *Renderer) InvalidateTheme(themeID string) {
	r.mu.Lock()
	delete(r.templates, themeID)
	r.mu.Unlock()
}

func mustParse(source string) *template.Template {
	return template.Must(template.New("status").Funcs(templateFuncs).Parse(source))
}

var templateFuncs = template.FuncMap{
	"percent": func(ratio float64) string {
		return fmt.Sprintf("%.2f%%", ratio*100)
	},
	"lower": strings.ToLower,
	// statusKey maps a stored status to its catalog key, so the template prints
	// a translated word while the CSS class keeps the stored value.
	"statusKey": func(status string) string {
		if status == "" {
			return "statusPending"
		}
		return "status" + strings.ToUpper(status[:1]) + status[1:]
	},
	"abs": func(n int) int {
		if n < 0 {
			return -n
		}
		return n
	},
	// stamp renders an RFC3339 instant in the timezone of the page. The JSON
	// feed keeps the machine-readable value; the HTML shows what a reader
	// would write down.
	"stamp": func(timezone, value string) string {
		at, err := time.Parse(time.RFC3339, value)
		if err != nil {
			return value
		}
		location, err := model.Location(timezone)
		if err != nil {
			location = time.UTC
		}
		return at.In(location).Format("2006-01-02 15:04 MST")
	},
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

// soonestExpiry picks the earlier of a certificate and a registration expiry,
// naming which one it is. A zero time means that source said nothing.
func soonestExpiry(cert, domain time.Time) (time.Time, string, bool) {
	switch {
	case cert.IsZero() && domain.IsZero():
		return time.Time{}, "", false
	case domain.IsZero():
		return cert, "Certificate", true
	case cert.IsZero():
		return domain, "Domain", true
	case domain.Before(cert):
		return domain, "Domain", true
	default:
		return cert, "Certificate", true
	}
}
