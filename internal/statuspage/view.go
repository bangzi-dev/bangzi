package statuspage

import (
	"html/template"
	"time"
)

// pageData is what the status page template renders, and what data.json
// returns. The two are deliberately the same document so an API consumer and a
// browser never disagree about what the page says.
type pageData struct {
	Title         string        `json:"title"`
	Description   template.HTML `json:"description,omitempty"`
	Footer        template.HTML `json:"footer,omitempty"`
	Analytics     template.HTML `json:"-"`
	LogoURL       string        `json:"logoUrl,omitempty"`
	GeneratedAt   string        `json:"generatedAt"`
	Overall       string        `json:"overall"`
	Timezone      string        `json:"timezone"`
	ThemeURL      string        `json:"themeUrl,omitempty"`
	ColorScheme   string        `json:"colorScheme"`
	AllowIndexing bool          `json:"allowIndexing"`
	RefreshSec    int           `json:"refreshSec"`
	ShowPoweredBy bool          `json:"showPoweredBy"`
	ShowTags      bool          `json:"showTags"`
	// OnlyLastHeartbeat collapses every availability strip to its newest reading.
	OnlyLastHeartbeat bool               `json:"onlyLastHeartbeat"`
	RSSURL            string             `json:"rssUrl,omitempty"`
	Groups            []groupView        `json:"groups"`
	Incidents         []incidentView     `json:"incidents"`
	Announcements     []announcementView `json:"announcements"`
	Maintenances      []maintenanceView  `json:"maintenances"`
	History           []historyDay       `json:"history"`
	OlderURL          string             `json:"olderUrl,omitempty"`
	// Lang is the language the page resolved to, for the html element and the
	// catalog lookups the default template makes.
	Lang string `json:"lang"`
	// Languages lists every language a visitor can switch to; Current marks
	// the one this response renders in.
	Languages []LanguageOption `json:"languages,omitempty"`
	// Before is the raw history cursor of the request, echoed back so the
	// language switcher can carry it in a hidden form field. It is a template
	// concern only, never part of the data document.
	Before string `json:"-"`
	// SwitcherScriptURL is the same-origin script that makes the switcher
	// submit on change when JavaScript is available. Template concern only.
	SwitcherScriptURL string `json:"-"`
	// translations carries the catalog of Lang. A page has to work without
	// JavaScript, so the strings are resolved here rather than in the browser.
	translations
}

// LanguageOption is one entry of the visitor-facing language switcher. The
// name is written in the language itself, so it needs no translation.
type LanguageOption struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Current bool   `json:"current,omitempty"`
}

// groupView is one section of the page. An empty name renders the monitors
// without a heading, which is what a page with a single unnamed group wants.
type groupView struct {
	Name     string        `json:"name"`
	Monitors []monitorView `json:"monitors"`
}

// monitorView is one monitor row on the status page.
type monitorView struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Target      string   `json:"target"`
	LinkURL     string   `json:"linkUrl,omitempty"`
	Status      string   `json:"status"`
	Uptime      float64  `json:"uptime"`
	HasUptime   bool     `json:"hasUptime"`
	LastMessage string   `json:"lastMessage,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	// Maintenance marks a monitor inside a planned window, where a failure is
	// expected and must not read as an outage.
	Maintenance bool `json:"maintenance,omitempty"`
	// CertDays is how many days the certificate of an HTTPS target is still
	// valid for, negative once it has expired; HasCert says whether anything
	// was recorded at all.
	CertDays int  `json:"certDays,omitempty"`
	HasCert  bool `json:"hasCert,omitempty"`
	// CertSubject names what CertDays counts down: "Certificate" or "Domain".
	CertSubject string    `json:"certSubject,omitempty"`
	Days        []dayBar  `json:"days,omitempty"`
	Beats       []beatBar `json:"beats,omitempty"`
}

// dayBar is one day of the availability strip.
type dayBar struct {
	Date  string  `json:"date"`
	Ratio float64 `json:"ratio"`
	Total int     `json:"total"`
	Class string  `json:"class"`
}

// beatBar is one check of the availability strip.
type beatBar struct {
	At        string `json:"at"`
	OK        bool   `json:"ok"`
	LatencyMs *int64 `json:"latencyMs,omitempty"`
	Class     string `json:"class"`
}

// announcementView is an incident the operator wrote on the page.
type announcementView struct {
	Title     string        `json:"title"`
	Content   template.HTML `json:"content,omitempty"`
	Style     string        `json:"style"`
	Pinned    bool          `json:"pinned"`
	StartedAt string        `json:"startedAt"`
	EndedAt   string        `json:"endedAt,omitempty"`
}

// maintenanceView is a planned window shown on the page.
type maintenanceView struct {
	Title       string        `json:"title"`
	Description template.HTML `json:"description,omitempty"`
	Schedule    string        `json:"schedule"`
}

// historyDay groups the past incidents of one day, which is how a reader
// scans a month of history.
type historyDay struct {
	Date    string         `json:"date"`
	Entries []historyEntry `json:"entries"`
}

// historyEntry is one past incident or announcement.
type historyEntry struct {
	Title     string `json:"title"`
	Detail    string `json:"detail,omitempty"`
	StartedAt string `json:"startedAt"`
	Duration  string `json:"duration,omitempty"`
	// at is the instant the entry started, kept at full precision because the
	// cursor of the next page has to exclude exactly this row.
	at time.Time
}

// incidentView is one unresolved incident.
type incidentView struct {
	MonitorName string `json:"monitorName"`
	ProbeID     string `json:"probeId"`
	StartedAt   string `json:"startedAt"`
	Since       string `json:"since"`
	Error       string `json:"error,omitempty"`
}
