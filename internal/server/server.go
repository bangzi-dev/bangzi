// Package server exposes the REST API, the embedded web UI, the public status
// page and the probe endpoints.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alexedwards/scs/v2"

	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/notify"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/scheduler"
	"github.com/bangzi-dev/bangzi/internal/secrets"
	"github.com/bangzi-dev/bangzi/internal/store"
	"github.com/bangzi-dev/bangzi/internal/update"
)

// maxRequestBody bounds request bodies so a hostile client cannot exhaust
// memory before authentication rejects it.
const maxRequestBody = 1 << 20

// PluginView is the API representation of an installed plugin.
type PluginView struct {
	ID string `json:"id"`
	// Name and I18n are the manifest's display labels, forwarded untouched so
	// pickers can lead with the readable name and demote the id to secondary
	// text. They are read from the manifest file at list time and stay empty
	// when it cannot be read; the console falls back to the id.
	Name         string          `json:"name,omitempty"`
	I18n         json.RawMessage `json:"i18n,omitempty"`
	Kind         string          `json:"kind"`
	Version      string          `json:"version"`
	Source       string          `json:"source"`
	Enabled      bool            `json:"enabled"`
	FailureCount int             `json:"failureCount"`
	LastError    string          `json:"lastError,omitempty"`
	InstalledAt  time.Time       `json:"installedAt"`
	UpdatedAt    time.Time       `json:"updatedAt"`
}

// Permissions is the declared capability set of a plugin.
type Permissions struct {
	Network        []string                 `json:"network"`
	EndpointFields *manifest.EndpointFields `json:"endpointFields,omitempty"`
}

// PluginDetail extends PluginView with the manifest and schema needed to
// render its configuration form.
type PluginDetail struct {
	PluginView
	Manifest          json.RawMessage `json:"manifest"`
	Permissions       Permissions     `json:"permissions"`
	ConfigSchema      json.RawMessage `json:"configSchema,omitempty"`
	InstalledVersions []string        `json:"installedVersions"`
}

// MarketEntry is one plugin in the remote index.
type MarketEntry struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Version        string `json:"version"`
	Description    string `json:"description"`
	Author         string `json:"author"`
	NpmPackage     string `json:"npmPackage"`
	Source         string `json:"source"`
	Kind           string `json:"kind"`
	HostApiVersion string `json:"hostApiVersion"`
	Homepage       string `json:"homepage,omitempty"`
	// I18n is the index's localized label table, forwarded untouched for the console
	// to resolve, mirroring the manifest labels PluginView carries for installed plugins.
	I18n json.RawMessage `json:"i18n,omitempty"`
	// Unverified marks an entry the index does not pin with an integrity hash.
	Unverified bool `json:"unverified"`
	// IconURL is the index-relative icon resolved against the index origin, or
	// empty. The raw index path is not passed through, so the origin rule lives
	// in one place.
	IconURL          string `json:"iconUrl,omitempty"`
	InstalledVersion string `json:"installedVersion,omitempty"`
	UpdateAvailable  bool   `json:"updateAvailable"`
}

// MarketView is the store listing plus the addresses it was fetched from.
type MarketView struct {
	Plugins     []MarketEntry `json:"plugins"`
	IndexURL    string        `json:"indexUrl"`
	RegistryURL string        `json:"registryUrl"`
}

// InstallResult reports what an install or upgrade produced.
type InstallResult struct {
	Plugin      PluginView `json:"plugin"`
	Permissions []string   `json:"permissions"`
	// Unverified reports an install from an index that did not pin the artifact
	// with an integrity hash. The console shows it rather than hiding a weaker
	// install behind a success toast.
	Unverified bool `json:"unverified"`
}

// PluginService is the host-side view of installed plugins.
type PluginService interface {
	List(ctx context.Context) ([]PluginView, error)
	Get(ctx context.Context, id string) (PluginDetail, error)
	SetEnabled(ctx context.Context, id string, enabled bool) error
	Uninstall(ctx context.Context, id string) error
	// Icon returns the icon bytes of an installed plugin and their content type.
	Icon(ctx context.Context, id string) ([]byte, string, error)
}

// MarketService browses and installs plugins from the configured index.
type MarketService interface {
	Browse(ctx context.Context) (MarketView, error)
	Install(ctx context.Context, id, version string) (InstallResult, error)
	Upgrade(ctx context.Context, id string) (InstallResult, error)
	Rollback(ctx context.Context, id string) (InstallResult, error)
}

// ProbeService manages remote probe registrations.
type ProbeService interface {
	List(ctx context.Context, window string) ([]model.ProbeSummary, error)
	Register(ctx context.Context, name, location string) (model.Probe, string, error)
	Update(ctx context.Context, id string, name, location *string, enabled *bool) (model.Probe, error)
	Detail(ctx context.Context, id string, window string) (model.ProbeDetail, error)
	Trend(ctx context.Context, id string, window string) (model.ProbeTrend, error)
	Remove(ctx context.Context, id string) error
}

// Dependencies are the collaborators a Server needs. Plugin, market and probe
// services are optional; their routes report 501 until they are wired in.
type Dependencies struct {
	Config     config.Config
	Store      *store.Store
	Sessions   *scs.SessionManager
	Scheduler  *scheduler.Scheduler
	Dispatcher *notify.Dispatcher
	Plugins    PluginService
	Market     MarketService
	Probes     ProbeService
	// Cipher encrypts plugin secrets at rest; nil leaves stored secrets
	// unreadable and refuses to store new ones.
	Cipher *secrets.Cipher
	Logger *slog.Logger
	// ProbeAgent serves the probe-facing endpoints, which authenticate with a
	// bearer token rather than a session.
	ProbeAgent http.Handler
	// ConfigChanged is called after a monitor changes so open probe streams can
	// be told to re-read their assignment.
	ConfigChanged func()
	// StatusPage renders the public status pages; nil disables the routes.
	// When it also implements StatusPageHost, a request whose host is a
	// configured custom domain is answered by it instead of the console.
	StatusPage http.Handler
	// WebUI serves the embedded single-page app; nil serves a placeholder.
	WebUI http.Handler
	// ApplyRestore validates an uploaded archive, swaps the data directory for
	// it and restarts the process. Main supplies it because only main can tear
	// the runtime down safely.
	ApplyRestore func(ctx context.Context, archive io.Reader) error
	// Version, Commit and Date are the build metadata main links in. The version
	// is also what backup archives record, and all three answer /api/v1/version so
	// a deployment can be identified without shelling into the host.
	Version string
	Commit  string
	Date    string
	// Updates asks GitHub for the newest release, and is consulted by
	// /api/v1/version only when the operator turned the check on. Nil means the
	// instance never asks, which is also what a build without the checker does.
	Updates UpdateChecker
	// DevAutoLogin is the administrator id an anonymous request is answered as,
	// which is how the development listener skips the login screen. Zero disables
	// it, and config refuses the flag on an address other machines can reach.
	DevAutoLogin int64
}

// UpdateChecker reports the newest published release, and whether that is
// known. It is an interface so the version handler can be tested without the
// network; update.Checker is the implementation.
type UpdateChecker interface {
	Latest(ctx context.Context) (update.Release, bool)
}

// StatusPageHost is implemented by a status page handler that can also answer
// for a custom domain.
type StatusPageHost interface {
	http.Handler
	// DomainSlug returns the slug of the page served on a host.
	DomainSlug(ctx context.Context, host string) (string, bool)
}

// Server owns the HTTP routing table.
type Server struct {
	deps Dependencies
	mux  *http.ServeMux

	// now is the clock the token throttle reads; tests set it.
	now func() time.Time
	// tokenUsed is when each token last wrote its use, so an authenticated
	// request does not become a write.
	tokenMu   sync.Mutex
	tokenUsed map[int64]time.Time
}

// clock is the server's notion of now.
func (s *Server) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now().UTC()
}

// New builds a Server and its routing table.
func New(deps Dependencies) *Server {
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	s := &Server{deps: deps, mux: http.NewServeMux(), tokenUsed: make(map[int64]time.Time)}
	s.routes()
	return s
}

// Handler returns the fully wrapped HTTP handler.
func (s *Server) Handler() http.Handler {
	var handler http.Handler = s.mux
	handler = s.withStatusPageDomains(handler)
	handler = s.deps.Sessions.LoadAndSave(handler)
	return handler
}

// withStatusPageDomains answers a request that arrives on a custom domain with
// the status page configured for it, whatever path it asked for. Everything
// else falls through to the console.
func (s *Server) withStatusPageDomains(next http.Handler) http.Handler {
	pages, ok := s.deps.StatusPage.(StatusPageHost)
	if !ok {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The health check is how a container behind a custom domain stays up.
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		slug, ok := pages.DomainSlug(r.Context(), hostWithoutPort(r.Host))
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		clone := r.Clone(r.Context())
		// A path that already addresses this page (the absolute asset URLs
		// the page links to, like /status/{slug}/theme.css) is left alone;
		// prefixing it again would double the slug and miss every route.
		// Any other path is taken as relative to the page, as before.
		if r.URL.Path == "/status/"+slug || strings.HasPrefix(r.URL.Path, "/status/"+slug+"/") {
			clone.URL.Path = r.URL.Path
		} else {
			clone.URL.Path = "/status/" + slug
			if r.URL.Path != "" && r.URL.Path != "/" {
				clone.URL.Path += r.URL.Path
			}
		}
		pages.ServeHTTP(w, clone)
	})
}

func hostWithoutPort(host string) string {
	if idx := strings.LastIndex(host, ":"); idx > 0 && !strings.Contains(host[idx:], "]") {
		return host[:idx]
	}
	return host
}

func (s *Server) routes() {
	m := s.mux

	m.HandleFunc("GET /healthz", s.handleHealth)
	m.HandleFunc("GET /metrics", s.handleMetrics)

	// Public on purpose: an operator checking what they deployed, or a bug
	// report, should not need to sign in first. It carries nothing secret.
	m.HandleFunc("GET /api/v1/version", s.handleVersion)

	m.HandleFunc("GET /api/v1/auth/session", s.handleSession)
	m.HandleFunc("POST /api/v1/auth/setup", s.handleSetup)
	m.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	m.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)

	m.Handle("GET /api/v1/dashboard", s.authenticated(s.handleDashboard))

	m.Handle("GET /api/v1/monitors", s.authenticated(s.handleListMonitors))
	m.Handle("POST /api/v1/monitors", s.authenticated(s.handleCreateMonitor))
	m.Handle("GET /api/v1/monitors/{id}", s.authenticated(s.handleGetMonitor))
	m.Handle("PUT /api/v1/monitors/{id}", s.authenticated(s.handleUpdateMonitor))
	m.Handle("PATCH /api/v1/monitors/{id}/enabled", s.authenticated(s.handleSetMonitorEnabled))
	m.Handle("DELETE /api/v1/monitors/{id}", s.authenticated(s.handleDeleteMonitor))
	m.Handle("POST /api/v1/monitors/{id}/check", s.authenticated(s.handleTriggerCheck))
	m.Handle("POST /api/v1/monitors/test", s.authenticated(s.handleTestMonitor))
	m.Handle("GET /api/v1/monitors/{id}/results", s.authenticated(s.handleMonitorResults))
	m.Handle("GET /api/v1/monitors/{id}/series", s.authenticated(s.handleMonitorSeries))
	m.Handle("GET /api/v1/monitors/{id}/incidents", s.authenticated(s.handleMonitorIncidents))
	m.Handle("GET /api/v1/monitors/{id}/availability", s.authenticated(s.handleMonitorAvailability))
	m.Handle("POST /api/v1/monitors/{id}/test-alert", s.authenticated(s.handleTestMonitorAlert))

	m.Handle("GET /api/v1/channels", s.authenticated(s.handleListChannels))
	m.Handle("POST /api/v1/channels", s.authenticated(s.handleCreateChannel))
	m.Handle("PUT /api/v1/channels/{id}", s.authenticated(s.handleUpdateChannel))
	m.Handle("DELETE /api/v1/channels/{id}", s.authenticated(s.handleDeleteChannel))
	m.Handle("POST /api/v1/channels/{id}/test", s.authenticated(s.handleTestChannel))
	m.Handle("GET /api/v1/channels/{id}/deliveries", s.authenticated(s.handleChannelDeliveries))

	m.Handle("GET /api/v1/plugins", s.authenticated(s.handleListPlugins))
	m.Handle("GET /api/v1/plugins/{id}", s.authenticated(s.handleGetPlugin))
	m.Handle("GET /api/v1/plugins/{id}/icon", s.authenticated(s.handlePluginIcon))
	m.Handle("POST /api/v1/plugins/{id}/enabled", s.authenticated(s.handleSetPluginEnabled))
	m.Handle("DELETE /api/v1/plugins/{id}", s.authenticated(s.handleUninstallPlugin))

	m.Handle("GET /api/v1/market", s.authenticated(s.handleBrowseMarket))
	m.Handle("POST /api/v1/market/install", s.authenticated(s.handleInstallPlugin))
	m.Handle("POST /api/v1/market/upgrade", s.authenticated(s.handleUpgradePlugin))
	m.Handle("POST /api/v1/market/rollback", s.authenticated(s.handleRollbackPlugin))

	m.Handle("GET /api/v1/tokens", s.authenticated(s.handleListAPITokens))
	m.Handle("POST /api/v1/tokens", s.authenticated(s.handleCreateAPIToken))
	m.Handle("DELETE /api/v1/tokens/{id}", s.authenticated(s.handleDeleteAPIToken))
	m.Handle("GET /api/v1/settings", s.authenticated(s.handleGetSettings))
	m.Handle("PUT /api/v1/settings", s.authenticated(s.handleUpdateSettings))
	m.Handle("POST /api/v1/settings/password", s.authenticated(s.handleChangePassword))

	m.Handle("GET /api/v1/backup", s.authenticated(s.handleBackup))
	m.Handle("POST /api/v1/restore", s.authenticated(s.handleRestore))

	m.Handle("GET /api/v1/probes", s.authenticated(s.handleListProbes))
	m.Handle("POST /api/v1/probes", s.authenticated(s.handleRegisterProbe))
	m.Handle("GET /api/v1/probes/{id}", s.authenticated(s.handleProbeDetail))
	m.Handle("GET /api/v1/probes/{id}/trend", s.authenticated(s.handleProbeTrend))
	m.Handle("PUT /api/v1/probes/{id}", s.authenticated(s.handleUpdateProbe))
	m.Handle("DELETE /api/v1/probes/{id}", s.authenticated(s.handleDeleteProbe))

	m.Handle("GET /api/v1/status-pages", s.authenticated(s.handleListStatusPages))
	m.Handle("POST /api/v1/status-pages", s.authenticated(s.handleCreateStatusPage))
	m.Handle("GET /api/v1/status-pages/{id}", s.authenticated(s.handleGetStatusPage))
	m.Handle("PUT /api/v1/status-pages/{id}", s.authenticated(s.handleUpdateStatusPage))
	m.Handle("DELETE /api/v1/status-pages/{id}", s.authenticated(s.handleDeleteStatusPage))
	m.Handle("GET /api/v1/status-pages/{id}/logo", s.authenticated(s.handleGetStatusPageLogo))
	m.Handle("POST /api/v1/status-pages/{id}/logo", s.authenticated(s.handleUploadStatusPageLogo))
	m.Handle("DELETE /api/v1/status-pages/{id}/logo", s.authenticated(s.handleDeleteStatusPageLogo))

	m.Handle("GET /api/v1/status-pages/{id}/incidents", s.authenticated(s.handleListAnnouncements))
	m.Handle("POST /api/v1/status-pages/{id}/incidents", s.authenticated(s.handleCreateAnnouncement))
	m.Handle("PUT /api/v1/status-pages/{id}/incidents/{incidentID}", s.authenticated(s.handleUpdateAnnouncement))
	m.Handle("DELETE /api/v1/status-pages/{id}/incidents/{incidentID}", s.authenticated(s.handleDeleteAnnouncement))

	m.Handle("GET /api/v1/app-categories", s.authenticated(s.handleListAppCategories))
	m.Handle("GET /api/v1/apps", s.authenticated(s.handleListAppListings))
	m.Handle("POST /api/v1/apps", s.authenticated(s.handleCreateAppListing))
	m.Handle("GET /api/v1/apps/search", s.authenticated(s.handleSearchAppListings))
	m.Handle("GET /api/v1/apps/{id}", s.authenticated(s.handleGetAppListing))
	m.Handle("PUT /api/v1/apps/{id}", s.authenticated(s.handleUpdateAppListing))
	m.Handle("DELETE /api/v1/apps/{id}", s.authenticated(s.handleDeleteAppListing))
	m.Handle("POST /api/v1/apps/{id}/submit", s.authenticated(s.handleSubmitAppListing))
	m.Handle("POST /api/v1/apps/{id}/publish", s.authenticated(s.handlePublishAppListing))
	m.Handle("GET /api/v1/apps/{id}/icon", s.authenticated(s.handleGetAppIcon))
	m.Handle("POST /api/v1/apps/{id}/icon", s.authenticated(s.handleUploadAppIcon))
	m.Handle("DELETE /api/v1/apps/{id}/icon", s.authenticated(s.handleDeleteAppIcon))
	m.Handle("GET /api/v1/apps/{id}/screenshots/{screenshotId}", s.authenticated(s.handleGetAppScreenshot))
	m.Handle("POST /api/v1/apps/{id}/screenshots", s.authenticated(s.handleUploadAppScreenshot))
	m.Handle("POST /api/v1/apps/{id}/screenshots/order", s.authenticated(s.handleReorderAppScreenshots))
	m.Handle("DELETE /api/v1/apps/{id}/screenshots/{screenshotId}", s.authenticated(s.handleDeleteAppScreenshot))

	m.Handle("GET /api/v1/maintenances", s.authenticated(s.handleListMaintenances))
	m.Handle("POST /api/v1/maintenances", s.authenticated(s.handleCreateMaintenance))
	m.Handle("GET /api/v1/maintenances/{id}", s.authenticated(s.handleGetMaintenance))
	m.Handle("PUT /api/v1/maintenances/{id}", s.authenticated(s.handleUpdateMaintenance))
	m.Handle("DELETE /api/v1/maintenances/{id}", s.authenticated(s.handleDeleteMaintenance))

	m.HandleFunc("POST /push/{token}", s.handlePush)
	m.HandleFunc("GET /push/{token}", s.handlePush)

	if s.deps.ProbeAgent != nil {
		m.Handle("/api/v1/probe/", s.deps.ProbeAgent)
	}

	if s.deps.StatusPage != nil {
		m.Handle("/status", s.deps.StatusPage)
		m.Handle("/status/", s.deps.StatusPage)
	}

	m.HandleFunc("/", s.handleWebUI)
}

// authenticated wraps a handler so that only a logged-in administrator reaches
// it.
func (s *Server) authenticated(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A live API token is administrator-equivalent. A missing or malformed
		// header is not a rejection: the request continues as a browser one.
		if s.bearerAuthorised(r) {
			next(w, r)
			return
		}
		if s.currentUserID(r.Context()) == 0 {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r)
	})
}

func (s *Server) currentUserID(ctx context.Context) int64 {
	if s.deps.Sessions != nil {
		if id := s.deps.Sessions.GetInt64(ctx, SessionUserIDKey); id != 0 {
			return id
		}
	}
	// The development listener has no login screen to get past, so an anonymous
	// request is the local administrator.
	if s.deps.DevAutoLogin != 0 {
		return s.deps.DevAutoLogin
	}
	return 0
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := s.deps.Store.DB().PingContext(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleWebUI(w http.ResponseWriter, r *http.Request) {
	if s.deps.WebUI == nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, "web ui is not built into this binary\n")
		return
	}
	s.deps.WebUI.ServeHTTP(w, r)
}

// --- helpers ---------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		// The status line is already committed, so there is nothing to do but
		// stop writing.
		return
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeStoreError(w http.ResponseWriter, err error, what string) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, what+" not found")
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("invalid request body: %w", err)
	}
	return nil
}

func pathID(r *http.Request) (int64, error) {
	return pathIDValue(r, "id")
}

// pathIDValue reads a positive integer path parameter by name.
func pathIDValue(r *http.Request, name string) (int64, error) {
	raw := r.PathValue(name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid %s %q", name, raw)
	}
	return id, nil
}

func queryInt(r *http.Request, key string, fallback int) int {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}

func queryTime(r *http.Request, key string, fallback time.Time) time.Time {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return fallback
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return fallback
	}
	return parsed.UTC()
}

func queryString(r *http.Request, key, fallback string) string {
	if value := r.URL.Query().Get(key); value != "" {
		return value
	}
	return fallback
}

func requireService[T any](w http.ResponseWriter, service T, name string) (T, bool) {
	var zero T
	if any(service) == any(zero) {
		writeError(w, http.StatusNotImplemented, name+" is not available in this build")
		return zero, false
	}
	return service, true
}

func clientIP(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		return strings.TrimSpace(strings.Split(forwarded, ",")[0])
	}
	host := r.Host
	if idx := strings.LastIndex(host, ":"); idx > 0 {
		return host[:idx]
	}
	return host
}
