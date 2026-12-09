package statuspage

import "html/template"

// pageData is what the status page template renders, and what data.json
// returns. The two are deliberately the same document so an API consumer and a
// browser never disagree about what the page says.
type pageData struct {
	Title         string        `json:"title"`
	Description   template.HTML `json:"description,omitempty"`
	Footer        template.HTML `json:"footer,omitempty"`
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
	OnlyLastHeartbeat bool           `json:"onlyLastHeartbeat"`
	RSSURL            string         `json:"rssUrl,omitempty"`
	Groups            []groupView    `json:"groups"`
	Incidents         []incidentView `json:"incidents"`
}

// groupView is one section of the page. An empty name renders the monitors
// without a heading, which is what a page with a single unnamed group wants.
type groupView struct {
	Name     string        `json:"name"`
	Monitors []monitorView `json:"monitors"`
}

// monitorView is one monitor row on the status page.
type monitorView struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Target      string    `json:"target"`
	LinkURL     string    `json:"linkUrl,omitempty"`
	Status      string    `json:"status"`
	Uptime      float64   `json:"uptime"`
	HasUptime   bool      `json:"hasUptime"`
	LastMessage string    `json:"lastMessage,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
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

// incidentView is one unresolved incident.
type incidentView struct {
	MonitorName string `json:"monitorName"`
	ProbeID     string `json:"probeId"`
	StartedAt   string `json:"startedAt"`
	Since       string `json:"since"`
	Error       string `json:"error,omitempty"`
}
