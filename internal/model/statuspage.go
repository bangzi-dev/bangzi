package model

import "time"

// Status page colour schemes.
const (
	ColorSchemeAuto  = "auto"
	ColorSchemeLight = "light"
	ColorSchemeDark  = "dark"
)

// Status page availability bar modes.
const (
	// BarModeDaily buckets history by day, which is what makes a long window
	// readable without keeping every check.
	BarModeDaily = "daily"
	// BarModeBeats draws the most recent checks one by one.
	BarModeBeats = "beats"
)

// Status page probe scopes.
const (
	// ProbeScopeLocal shows only what the host itself measured.
	ProbeScopeLocal = "local"
	// ProbeScopeAll shows the worst reading across every attached location.
	ProbeScopeAll = "all"
)

// StatusPage is a page an operator publishes. Everything the page needs to be
// rendered lives on the record, so several pages can differ in every respect.
type StatusPage struct {
	ID                    int64
	Slug                  string
	Title                 string
	Description           string
	FooterText            string
	Logo                  []byte
	LogoMIME              string
	ThemeID               string
	ColorScheme           string
	Published             bool
	SearchEngineIndex     bool
	PasswordHash          string
	ShowTags              bool
	ShowPoweredBy         bool
	ShowCertificateExpiry bool
	ShowOnlyLastHeartbeat bool
	BarMode               string
	BarDays               int
	ProbeScope            string
	AutoRefreshSec        int
	CustomCSS             string
	AnalyticsType         string
	AnalyticsID           string
	AnalyticsScriptURL    string
	RSSTitle              string
	// Language is the language the page renders in: "auto" negotiates from the
	// visitor's Accept-Language header.
	Language  string
	CreatedAt time.Time
	UpdatedAt time.Time

	Groups  []StatusPageGroup
	Domains []string
}

// StatusPageGroup is one section of a page. Weight is the position, and an
// empty name renders the section without a heading.
type StatusPageGroup struct {
	ID       int64
	Name     string
	Weight   int
	Visible  bool
	Monitors []StatusPageMonitor
}

// StatusPageMonitor is one monitor as it appears on one page. The name and the
// link are per page, so the same monitor can read differently on two pages.
type StatusPageMonitor struct {
	ID         int64
	GroupID    int64
	MonitorID  int64
	Weight     int
	CustomName string
	LinkURL    string
}

// HasPassword reports whether the page is protected.
func (p StatusPage) HasPassword() bool { return p.PasswordHash != "" }
