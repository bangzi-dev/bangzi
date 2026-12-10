package server

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/bangzi-dev/bangzi/internal/auth"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/statuspage"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// maxLogoBytes bounds an uploaded logo. A page logo is decoration; anything
// larger is either a mistake or an attempt to fill the database.
const maxLogoBytes = 1 << 20

// domainPattern matches a bare hostname, which is all a custom domain may be:
// no scheme, no port, no path.
var domainPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

// analyticsTypes are the analytics providers a page can report to.
var analyticsTypes = map[string]bool{
	"":          true,
	"google":    true,
	"umami":     true,
	"plausible": true,
	"matomo":    true,
	"rybbit":    true,
}

type statusPageGroupInput struct {
	Name     string                   `json:"name"`
	Visible  *bool                    `json:"visible"`
	Monitors []statusPageMonitorInput `json:"monitors"`
}

type statusPageMonitorInput struct {
	MonitorID  int64  `json:"monitorId"`
	CustomName string `json:"customName"`
	LinkURL    string `json:"linkUrl"`
}

// statusPageInput is the writable part of a page. The password is write-only:
// reading a page never echoes it, and an empty value keeps the stored one.
type statusPageInput struct {
	Slug                  string                 `json:"slug"`
	Title                 string                 `json:"title"`
	Description           string                 `json:"description"`
	FooterText            string                 `json:"footerText"`
	ThemeID               string                 `json:"themeId"`
	ColorScheme           string                 `json:"colorScheme"`
	Published             bool                   `json:"published"`
	SearchEngineIndex     bool                   `json:"searchEngineIndex"`
	Password              string                 `json:"password"`
	ClearPassword         bool                   `json:"clearPassword"`
	ShowTags              bool                   `json:"showTags"`
	ShowPoweredBy         bool                   `json:"showPoweredBy"`
	ShowCertificateExpiry bool                   `json:"showCertificateExpiry"`
	ShowOnlyLastHeartbeat bool                   `json:"showOnlyLastHeartbeat"`
	BarMode               string                 `json:"barMode"`
	BarDays               int                    `json:"barDays"`
	ProbeScope            string                 `json:"probeScope"`
	AutoRefreshSec        int                    `json:"autoRefreshSec"`
	CustomCSS             string                 `json:"customCss"`
	AnalyticsType         string                 `json:"analyticsType"`
	AnalyticsID           string                 `json:"analyticsId"`
	AnalyticsScriptURL    string                 `json:"analyticsScriptUrl"`
	RSSTitle              string                 `json:"rssTitle"`
	Language              string                 `json:"language"`
	Groups                []statusPageGroupInput `json:"groups"`
	Domains               []string               `json:"domains"`
}

type statusPageGroupView struct {
	Name     string                  `json:"name"`
	Visible  bool                    `json:"visible"`
	Monitors []statusPageMonitorView `json:"monitors"`
}

type statusPageMonitorView struct {
	MonitorID  int64  `json:"monitorId"`
	CustomName string `json:"customName"`
	LinkURL    string `json:"linkUrl"`
}

type statusPageView struct {
	ID                    int64                 `json:"id"`
	Slug                  string                `json:"slug"`
	Title                 string                `json:"title"`
	Description           string                `json:"description"`
	FooterText            string                `json:"footerText"`
	ThemeID               string                `json:"themeId"`
	ColorScheme           string                `json:"colorScheme"`
	Published             bool                  `json:"published"`
	SearchEngineIndex     bool                  `json:"searchEngineIndex"`
	HasPassword           bool                  `json:"hasPassword"`
	ShowTags              bool                  `json:"showTags"`
	ShowPoweredBy         bool                  `json:"showPoweredBy"`
	ShowCertificateExpiry bool                  `json:"showCertificateExpiry"`
	ShowOnlyLastHeartbeat bool                  `json:"showOnlyLastHeartbeat"`
	BarMode               string                `json:"barMode"`
	BarDays               int                   `json:"barDays"`
	ProbeScope            string                `json:"probeScope"`
	AutoRefreshSec        int                   `json:"autoRefreshSec"`
	CustomCSS             string                `json:"customCss"`
	AnalyticsType         string                `json:"analyticsType"`
	AnalyticsID           string                `json:"analyticsId"`
	AnalyticsScriptURL    string                `json:"analyticsScriptUrl"`
	RSSTitle              string                `json:"rssTitle"`
	Language              string                `json:"language"`
	HasLogo               bool                  `json:"hasLogo"`
	URL                   string                `json:"url"`
	Groups                []statusPageGroupView `json:"groups"`
	Domains               []string              `json:"domains"`
	CreatedAt             time.Time             `json:"createdAt"`
	UpdatedAt             time.Time             `json:"updatedAt"`
}

func toStatusPageView(page model.StatusPage) statusPageView {
	view := statusPageView{
		ID:                    page.ID,
		Slug:                  page.Slug,
		Title:                 page.Title,
		Description:           page.Description,
		FooterText:            page.FooterText,
		ThemeID:               page.ThemeID,
		ColorScheme:           page.ColorScheme,
		Published:             page.Published,
		SearchEngineIndex:     page.SearchEngineIndex,
		HasPassword:           page.HasPassword(),
		ShowTags:              page.ShowTags,
		ShowPoweredBy:         page.ShowPoweredBy,
		ShowCertificateExpiry: page.ShowCertificateExpiry,
		ShowOnlyLastHeartbeat: page.ShowOnlyLastHeartbeat,
		BarMode:               page.BarMode,
		BarDays:               page.BarDays,
		ProbeScope:            page.ProbeScope,
		AutoRefreshSec:        page.AutoRefreshSec,
		CustomCSS:             page.CustomCSS,
		AnalyticsType:         page.AnalyticsType,
		AnalyticsID:           page.AnalyticsID,
		AnalyticsScriptURL:    page.AnalyticsScriptURL,
		RSSTitle:              page.RSSTitle,
		Language:              page.Language,
		HasLogo:               len(page.Logo) > 0,
		URL:                   "/status/" + page.Slug,
		Domains:               page.Domains,
		CreatedAt:             page.CreatedAt,
		UpdatedAt:             page.UpdatedAt,
	}
	if view.Domains == nil {
		view.Domains = []string{}
	}
	view.Groups = make([]statusPageGroupView, 0, len(page.Groups))
	for _, group := range page.Groups {
		groupView := statusPageGroupView{Name: group.Name, Visible: group.Visible, Monitors: make([]statusPageMonitorView, 0, len(group.Monitors))}
		for _, entry := range group.Monitors {
			groupView.Monitors = append(groupView.Monitors, statusPageMonitorView{
				MonitorID:  entry.MonitorID,
				CustomName: entry.CustomName,
				LinkURL:    entry.LinkURL,
			})
		}
		view.Groups = append(view.Groups, groupView)
	}
	return view
}

func (s *Server) handleListStatusPages(w http.ResponseWriter, r *http.Request) {
	pages, err := s.deps.Store.ListStatusPagesWithLayout(r.Context())
	if err != nil {
		writeStoreError(w, err, "status pages")
		return
	}
	out := make([]statusPageView, 0, len(pages))
	for _, page := range pages {
		out = append(out, toStatusPageView(page))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetStatusPage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	page, err := s.deps.Store.GetStatusPage(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "status page")
		return
	}
	writeJSON(w, http.StatusOK, toStatusPageView(page))
}

func (s *Server) handleCreateStatusPage(w http.ResponseWriter, r *http.Request) {
	var body statusPageInput
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	page, err := s.statusPageFromInput(r.Context(), body, model.StatusPage{})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if taken, err := s.slugTaken(r.Context(), page.Slug, 0); err != nil {
		writeStoreError(w, err, "status page")
		return
	} else if taken {
		writeError(w, http.StatusConflict, "that slug is already in use")
		return
	}

	created, err := s.deps.Store.CreateStatusPage(r.Context(), page)
	if err != nil {
		writeStoreError(w, err, "status page")
		return
	}
	writeJSON(w, http.StatusCreated, toStatusPageView(created))
}

func (s *Server) handleUpdateStatusPage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, err := s.deps.Store.GetStatusPage(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "status page")
		return
	}

	var body statusPageInput
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	page, err := s.statusPageFromInput(r.Context(), body, existing)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	page.ID = id
	if taken, err := s.slugTaken(r.Context(), page.Slug, id); err != nil {
		writeStoreError(w, err, "status page")
		return
	} else if taken {
		writeError(w, http.StatusConflict, "that slug is already in use")
		return
	}

	updated, err := s.deps.Store.UpdateStatusPage(r.Context(), page)
	if err != nil {
		writeStoreError(w, err, "status page")
		return
	}
	writeJSON(w, http.StatusOK, toStatusPageView(updated))
}

func (s *Server) handleDeleteStatusPage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.deps.Store.GetStatusPage(r.Context(), id); err != nil {
		writeStoreError(w, err, "status page")
		return
	}
	if err := s.deps.Store.DeleteStatusPage(r.Context(), id); err != nil {
		writeStoreError(w, err, "status page")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetStatusPageLogo(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	page, err := s.deps.Store.GetStatusPage(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "status page")
		return
	}
	if len(page.Logo) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", page.LogoMIME)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", iconCSP)
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write(page.Logo); err != nil {
		s.deps.Logger.Error("write status page logo", "error", err)
	}
}

func (s *Server) handleUploadStatusPageLogo(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.deps.Store.GetStatusPage(r.Context(), id); err != nil {
		writeStoreError(w, err, "status page")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxLogoBytes+1024)
	file, _, err := r.FormFile("logo")
	if err != nil {
		writeError(w, http.StatusBadRequest, "a logo file is required")
		return
	}
	defer file.Close()

	payload := make([]byte, 0, 64<<10)
	buffer := make([]byte, 32<<10)
	for {
		n, readErr := file.Read(buffer)
		payload = append(payload, buffer[:n]...)
		if len(payload) > maxLogoBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "the logo must be 1 MiB or smaller")
			return
		}
		if readErr != nil {
			break
		}
	}

	contentType, ok := sniffImage(payload)
	if !ok {
		writeError(w, http.StatusBadRequest, "the logo must be a PNG, JPEG, GIF, WebP or SVG image")
		return
	}
	if err := s.deps.Store.UpdateStatusPageLogo(r.Context(), id, payload, contentType); err != nil {
		writeStoreError(w, err, "status page")
		return
	}
	page, err := s.deps.Store.GetStatusPage(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "status page")
		return
	}
	writeJSON(w, http.StatusOK, toStatusPageView(page))
}

func (s *Server) handleDeleteStatusPageLogo(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.deps.Store.GetStatusPage(r.Context(), id); err != nil {
		writeStoreError(w, err, "status page")
		return
	}
	if err := s.deps.Store.UpdateStatusPageLogo(r.Context(), id, nil, ""); err != nil {
		writeStoreError(w, err, "status page")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// statusPageFromInput validates an input document and turns it into a page.
// existing carries the stored password hash and logo forward.
func (s *Server) statusPageFromInput(ctx context.Context, in statusPageInput, existing model.StatusPage) (model.StatusPage, error) {
	language, languageErr := statuspage.ParseLanguage(in.Language)
	page := model.StatusPage{
		Slug:                  strings.ToLower(strings.TrimSpace(in.Slug)),
		Title:                 strings.TrimSpace(in.Title),
		Description:           in.Description,
		FooterText:            in.FooterText,
		ThemeID:               strings.TrimSpace(in.ThemeID),
		ColorScheme:           in.ColorScheme,
		Published:             in.Published,
		SearchEngineIndex:     in.SearchEngineIndex,
		ShowTags:              in.ShowTags,
		ShowPoweredBy:         in.ShowPoweredBy,
		ShowCertificateExpiry: in.ShowCertificateExpiry,
		ShowOnlyLastHeartbeat: in.ShowOnlyLastHeartbeat,
		BarMode:               in.BarMode,
		BarDays:               in.BarDays,
		ProbeScope:            in.ProbeScope,
		AutoRefreshSec:        in.AutoRefreshSec,
		CustomCSS:             in.CustomCSS,
		AnalyticsType:         strings.ToLower(strings.TrimSpace(in.AnalyticsType)),
		AnalyticsID:           strings.TrimSpace(in.AnalyticsID),
		AnalyticsScriptURL:    strings.TrimSpace(in.AnalyticsScriptURL),
		RSSTitle:              strings.TrimSpace(in.RSSTitle),
		Language:              string(language),
		Logo:                  existing.Logo,
		LogoMIME:              existing.LogoMIME,
		PasswordHash:          existing.PasswordHash,
	}

	switch {
	case !statuspage.ValidSlug(page.Slug):
		return model.StatusPage{}, fmt.Errorf("slug must be 1-63 lowercase letters, digits or dashes, and must not be a reserved path")
	case page.Title == "":
		return model.StatusPage{}, fmt.Errorf("title is required")
	case len(page.Title) > 200:
		return model.StatusPage{}, fmt.Errorf("title must be 200 characters or fewer")
	case len(page.Description) > 5000:
		return model.StatusPage{}, fmt.Errorf("description must be 5000 characters or fewer")
	case len(page.FooterText) > 5000:
		return model.StatusPage{}, fmt.Errorf("footerText must be 5000 characters or fewer")
	case len(page.CustomCSS) > 20000:
		return model.StatusPage{}, fmt.Errorf("customCss must be 20000 characters or fewer")
	case len(page.RSSTitle) > 200:
		return model.StatusPage{}, fmt.Errorf("rssTitle must be 200 characters or fewer")
	case page.ThemeID != "" && !statuspage.ValidThemeID(page.ThemeID):
		return model.StatusPage{}, fmt.Errorf("themeId is not a valid theme")
	case languageErr != nil:
		return model.StatusPage{}, languageErr
	}

	switch page.ColorScheme {
	case model.ColorSchemeAuto, model.ColorSchemeLight, model.ColorSchemeDark:
	default:
		return model.StatusPage{}, fmt.Errorf("colorScheme must be auto, light or dark")
	}
	switch page.BarMode {
	case model.BarModeDaily, model.BarModeBeats:
	default:
		return model.StatusPage{}, fmt.Errorf("barMode must be daily or beats")
	}
	if page.BarDays < 1 || page.BarDays > 365 {
		return model.StatusPage{}, fmt.Errorf("barDays must be between 1 and 365")
	}
	if page.AutoRefreshSec != 0 && (page.AutoRefreshSec < 5 || page.AutoRefreshSec > 86400) {
		return model.StatusPage{}, fmt.Errorf("autoRefreshSec must be 0 to turn refreshing off, or between 5 and 86400")
	}

	scope, err := s.normalizeProbeScope(ctx, page.ProbeScope)
	if err != nil {
		return model.StatusPage{}, err
	}
	page.ProbeScope = scope

	if !analyticsTypes[page.AnalyticsType] {
		return model.StatusPage{}, fmt.Errorf("analyticsType must be one of google, umami, plausible, matomo or rybbit")
	}
	if page.AnalyticsType == "" {
		page.AnalyticsID = ""
		page.AnalyticsScriptURL = ""
	} else {
		if page.AnalyticsID == "" {
			return model.StatusPage{}, fmt.Errorf("analyticsId is required when analytics are enabled")
		}
		if page.AnalyticsType == "google" {
			page.AnalyticsScriptURL = ""
		} else if !strings.HasPrefix(page.AnalyticsScriptURL, "https://") {
			return model.StatusPage{}, fmt.Errorf("analyticsScriptUrl must be an https URL")
		}
	}

	switch {
	case in.ClearPassword:
		page.PasswordHash = ""
	case in.Password != "":
		hash, err := auth.HashPassword(in.Password)
		if err != nil {
			return model.StatusPage{}, fmt.Errorf("hash password: %w", err)
		}
		page.PasswordHash = hash
	}

	groups, err := s.statusPageGroups(ctx, in.Groups)
	if err != nil {
		return model.StatusPage{}, err
	}
	page.Groups = groups

	domains, err := normalizeDomains(in.Domains)
	if err != nil {
		return model.StatusPage{}, err
	}
	page.Domains = domains

	return page, nil
}

func (s *Server) statusPageGroups(ctx context.Context, in []statusPageGroupInput) ([]model.StatusPageGroup, error) {
	monitors, err := s.deps.Store.ListMonitors(ctx)
	if err != nil {
		return nil, fmt.Errorf("validate monitors: %w", err)
	}
	known := make(map[int64]struct{}, len(monitors))
	for _, monitor := range monitors {
		known[monitor.ID] = struct{}{}
	}

	seen := make(map[int64]struct{})
	out := make([]model.StatusPageGroup, 0, len(in))
	for _, group := range in {
		if len(group.Name) > 200 {
			return nil, fmt.Errorf("a group name must be 200 characters or fewer")
		}
		visible := true
		if group.Visible != nil {
			visible = *group.Visible
		}
		next := model.StatusPageGroup{Name: strings.TrimSpace(group.Name), Visible: visible}
		for _, entry := range group.Monitors {
			if _, ok := known[entry.MonitorID]; !ok {
				return nil, fmt.Errorf("unknown monitor %d", entry.MonitorID)
			}
			if _, duplicate := seen[entry.MonitorID]; duplicate {
				return nil, fmt.Errorf("monitor %d is on the page twice", entry.MonitorID)
			}
			seen[entry.MonitorID] = struct{}{}
			if len(entry.CustomName) > 200 {
				return nil, fmt.Errorf("a monitor name must be 200 characters or fewer")
			}
			link := strings.TrimSpace(entry.LinkURL)
			if link != "" && !strings.HasPrefix(link, "http://") && !strings.HasPrefix(link, "https://") {
				return nil, fmt.Errorf("a monitor link must be an http or https URL")
			}
			next.Monitors = append(next.Monitors, model.StatusPageMonitor{
				MonitorID:  entry.MonitorID,
				CustomName: strings.TrimSpace(entry.CustomName),
				LinkURL:    link,
			})
		}
		out = append(out, next)
	}
	return out, nil
}

// normalizeProbeScope keeps the scope to something the renderer can resolve:
// the local probe, every probe, or a list of probes that exist.
func (s *Server) normalizeProbeScope(ctx context.Context, scope string) (string, error) {
	trimmed := strings.TrimSpace(scope)
	if trimmed == "" || trimmed == model.ProbeScopeLocal {
		return model.ProbeScopeLocal, nil
	}
	if trimmed == model.ProbeScopeAll {
		return model.ProbeScopeAll, nil
	}

	probes, err := s.deps.Store.ListProbes(ctx)
	if err != nil {
		return "", fmt.Errorf("validate probes: %w", err)
	}
	known := map[string]struct{}{model.LocalProbeID: {}}
	for _, probe := range probes {
		known[probe.ID] = struct{}{}
	}

	parts := strings.Split(trimmed, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		id := strings.TrimSpace(part)
		if id == "" {
			continue
		}
		if _, ok := known[id]; !ok {
			return "", fmt.Errorf("unknown probe %q", id)
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 {
		return model.ProbeScopeLocal, nil
	}
	return strings.Join(out, ","), nil
}

func normalizeDomains(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, raw := range in {
		domain := strings.ToLower(strings.TrimSpace(raw))
		if domain == "" {
			continue
		}
		if !domainPattern.MatchString(domain) {
			return nil, fmt.Errorf("%q is not a bare hostname", raw)
		}
		if _, duplicate := seen[domain]; duplicate {
			continue
		}
		seen[domain] = struct{}{}
		out = append(out, domain)
	}
	return out, nil
}

func (s *Server) slugTaken(ctx context.Context, slug string, exceptID int64) (bool, error) {
	page, err := s.deps.Store.GetStatusPageBySlug(ctx, slug)
	if err != nil {
		if err == store.ErrNotFound {
			return false, nil
		}
		return false, err
	}
	return page.ID != exceptID, nil
}

// sniffImage identifies an upload from its bytes rather than from the name or
// the multipart header, and only accepts the formats a page can render.
func sniffImage(payload []byte) (string, bool) {
	if len(payload) == 0 {
		return "", false
	}
	switch detected := http.DetectContentType(payload); detected {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return detected, true
	}
	// An SVG is text, so the sniffer cannot tell it from any other XML.
	trimmed := bytes.TrimLeft(payload, " \t\r\n\uFEFF")
	if bytes.HasPrefix(trimmed, []byte("<svg")) || bytes.HasPrefix(trimmed, []byte("<?xml")) && bytes.Contains(trimmed, []byte("<svg")) {
		return "image/svg+xml", true
	}
	return "", false
}
