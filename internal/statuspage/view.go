package statuspage

// pageData is what the status page template renders.
type pageData struct {
	Title         string         `json:"title"`
	Description   string         `json:"description,omitempty"`
	LogoURL       string         `json:"logoUrl,omitempty"`
	GeneratedAt   string         `json:"generatedAt"`
	Overall       string         `json:"overall"`
	Timezone      string         `json:"timezone"`
	ThemeURL      string         `json:"themeUrl,omitempty"`
	AllowIndexing bool           `json:"allowIndexing"`
	RefreshSec    int            `json:"refreshSec"`
	Monitors      []monitorView  `json:"monitors"`
	Incidents     []incidentView `json:"incidents"`
}

// monitorView is one monitor row on the status page.
type monitorView struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Target      string   `json:"target"`
	Status      string   `json:"status"`
	Uptime      float64  `json:"uptime"`
	HasUptime   bool     `json:"hasUptime"`
	LastMessage string   `json:"lastMessage,omitempty"`
	Days        []dayBar `json:"days"`
}

// dayBar is one day of the availability strip.
type dayBar struct {
	Date  string  `json:"date"`
	Ratio float64 `json:"ratio"`
	Total int     `json:"total"`
	Class string  `json:"class"`
}

// incidentView is one unresolved incident.
type incidentView struct {
	MonitorName string `json:"monitorName"`
	ProbeID     string `json:"probeId"`
	StartedAt   string `json:"startedAt"`
	Since       string `json:"since"`
	Error       string `json:"error,omitempty"`
}
