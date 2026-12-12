// Package model holds the domain types shared by the scheduler, the HTTP API,
// the plugin host and the probe protocol.
package model

import (
	"encoding/json"
	"errors"
	"time"
)

// MonitorKind identifies how a monitor is checked.
type MonitorKind string

// Built-in check kinds. The built-in list is closed: anything else must be a
// check plugin.
const (
	KindHTTP   MonitorKind = "http"
	KindTCP    MonitorKind = "tcp"
	KindICMP   MonitorKind = "icmp"
	KindDNS    MonitorKind = "dns"
	KindPush   MonitorKind = "push"
	KindPlugin MonitorKind = "plugin"
)

// LocalProbeID is the probe id used for checks executed by the host itself.
const LocalProbeID = "local"

// Monitor is a configured check target.
type Monitor struct {
	ID               int64           `json:"id"`
	Name             string          `json:"name"`
	Kind             MonitorKind     `json:"kind"`
	PluginID         string          `json:"pluginId,omitempty"`
	Target           string          `json:"target"`
	Config           json.RawMessage `json:"config"`
	IntervalSec      int             `json:"intervalSec"`
	TimeoutSec       int             `json:"timeoutSec"`
	Retries          int             `json:"retries"`
	RetryIntervalSec int             `json:"retryIntervalSec"`
	// RemindAfterMin repeats a still-down notification while an incident is open.
	// Zero sends the state change once, which is the default.
	RemindAfterMin int `json:"remindAfterMin"`
	// ProbePolicy decides how the locations combine into one verdict: "any"
	// (the default, every location speaks for itself), "all", or "quorum:N".
	ProbePolicy string    `json:"probePolicy"`
	ChannelIDs  []int64   `json:"channelIds"`
	ProbeIDs    []string  `json:"probeIds"`
	Tags        []string  `json:"tags"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// MonitorStatus is the current health of a monitor at one probe.
type MonitorStatus string

// Monitor statuses.
const (
	StatusPending MonitorStatus = "pending"
	StatusUp      MonitorStatus = "up"
	StatusDown    MonitorStatus = "down"
)

// MonitorState is the rolling state of a monitor at one probe.
type MonitorState struct {
	MonitorID           int64         `json:"monitorId"`
	ProbeID             string        `json:"probeId"`
	Status              MonitorStatus `json:"status"`
	ConsecutiveFailures int           `json:"consecutiveFailures"`
	LastCheckAt         *time.Time    `json:"lastCheckAt,omitempty"`
	LastLatencyMs       *int64        `json:"lastLatencyMs,omitempty"`
	LastMessage         string        `json:"lastMessage,omitempty"`
	// UpSince is when the monitor last became up at this probe, nil while it is down.
	UpSince *time.Time `json:"upSince,omitempty"`
}

// CheckPhases splits an HTTP check into its phases. Every field is optional:
// a plain HTTP request has no TLS phase, and non-HTTP kinds, plugin checks and
// probes that predate the breakdown report none at all.
type CheckPhases struct {
	DNSMs      *int64 `json:"dnsMs,omitempty"`
	ConnectMs  *int64 `json:"connectMs,omitempty"`
	TLSMs      *int64 `json:"tlsMs,omitempty"`
	TransferMs *int64 `json:"transferMs,omitempty"`
}

// CheckResult is one recorded check execution.
type CheckResult struct {
	ID         int64        `json:"id"`
	MonitorID  int64        `json:"monitorId"`
	ProbeID    string       `json:"probeId"`
	At         time.Time    `json:"at"`
	OK         bool         `json:"ok"`
	LatencyMs  *int64       `json:"latencyMs,omitempty"`
	StatusCode *int         `json:"statusCode,omitempty"`
	Message    string       `json:"message,omitempty"`
	Phases     *CheckPhases `json:"phases,omitempty"`
	// CertNotAfter is when the certificate of an HTTPS target expires; nil when
	// the check never reached TLS.
	CertNotAfter *time.Time `json:"certNotAfter,omitempty"`
	// DomainNotAfter is when the registration of the target's domain expires;
	// nil when the monitor does not ask for a lookup.
	DomainNotAfter *time.Time `json:"domainNotAfter,omitempty"`
}

// Incident is a period during which a monitor was down at one probe.
type Incident struct {
	ID                  int64      `json:"id"`
	MonitorID           int64      `json:"monitorId"`
	ProbeID             string     `json:"probeId"`
	StartedAt           time.Time  `json:"startedAt"`
	ResolvedAt          *time.Time `json:"resolvedAt,omitempty"`
	ConsecutiveFailures int        `json:"consecutiveFailures"`
	LastError           string     `json:"lastError,omitempty"`
	// RemindersSent and LastReminderAt are the reminder schedule of an open
	// incident, kept in the row so a restart does not lose it.
	RemindersSent  int        `json:"remindersSent"`
	LastReminderAt *time.Time `json:"lastReminderAt,omitempty"`
}

// ChannelType distinguishes the built-in webhook template channel from
// plugin-backed channels.
type ChannelType string

// Channel types.
const (
	ChannelWebhook ChannelType = "webhook"
	ChannelPlugin  ChannelType = "plugin"
)

// NotificationChannel is a configured notification destination.
type NotificationChannel struct {
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	Type      ChannelType     `json:"type"`
	PluginID  string          `json:"pluginId,omitempty"`
	Config    json.RawMessage `json:"config"`
	Enabled   bool            `json:"enabled"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

// PluginSource records where an installed plugin came from.
type PluginSource string

// Plugin sources.
const (
	SourceOfficial  PluginSource = "official"
	SourceCommunity PluginSource = "community"
	SourceLocal     PluginSource = "local"
)

// PluginKind is the plugin role.
type PluginKind string

// Plugin kinds.
const (
	PluginNotifier PluginKind = "notifier"
	PluginCheck    PluginKind = "check"
	PluginTheme    PluginKind = "theme"
)

// Plugin is an installed plugin record.
type Plugin struct {
	ID           string       `json:"id"`
	Kind         PluginKind   `json:"kind"`
	Version      string       `json:"version"`
	Source       PluginSource `json:"source"`
	Enabled      bool         `json:"enabled"`
	FailureCount int          `json:"failureCount"`
	LastError    string       `json:"lastError,omitempty"`
	InstalledAt  time.Time    `json:"installedAt"`
	UpdatedAt    time.Time    `json:"updatedAt"`
}

// NotificationDelivery is the outcome of one notification, as the console shows
// it. The payload is deliberately absent: it may carry a token.
type NotificationDelivery struct {
	ID          int64     `json:"id"`
	ChannelID   int64     `json:"channelId"`
	MonitorID   int64     `json:"monitorId"`
	MonitorName string    `json:"monitorName,omitempty"`
	EventType   string    `json:"eventType"`
	At          time.Time `json:"at"`
	Attempts    int       `json:"attempts"`
	OK          bool      `json:"ok"`
	Error       string    `json:"error,omitempty"`
}

// MonitorVerdict is the combined status of a monitor's locations, remembered so
// a policy can tell a change from a repetition.
type MonitorVerdict struct {
	MonitorID  int64
	Status     MonitorStatus
	Since      time.Time
	DownProbes []string
	UpdatedAt  time.Time
}

// APIToken is a named credential for programmatic access. The secret itself is
// never stored, so it is absent here by construction.
type APIToken struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
}

// Probe is a registered remote check node.
type Probe struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Location        string     `json:"location"`
	Version         string     `json:"version,omitempty"`
	ProtocolVersion int        `json:"protocolVersion"`
	Enabled         bool       `json:"enabled"`
	LastSeenAt      *time.Time `json:"lastSeenAt,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
}

// ProbeSummary is a probe together with the observations the console shows
// next to it in one list render: how many monitors are assigned to it, how
// its monitors currently stand there, and what the checks it reported in
// the requested window (see Window) looked like. The rate and latency
// fields are nil rather than invented when the probe reported nothing in
// the window: a freshly registered probe has no history, and a fabricated
// 100% would read as health. Outdated marks a probe reporting a different
// version than the server's, so the fleet view can flag pending upgrades;
// it stays false when either side's version is unknown.
type ProbeSummary struct {
	Probe
	Window           string     `json:"window"`
	Outdated         bool       `json:"outdated"`
	AssignedMonitors int        `json:"assignedMonitors"`
	UpMonitors       int        `json:"upMonitors"`
	DownMonitors     int        `json:"downMonitors"`
	Checks           int        `json:"checks"`
	OK               int        `json:"ok"`
	SuccessRate      *float64   `json:"successRate,omitempty"`
	AvgLatencyMs     *float64   `json:"avgLatencyMs,omitempty"`
	LastResultAt     *time.Time `json:"lastResultAt,omitempty"`
}

// ProbeMonitor is one monitor assigned to a probe, with the state that probe
// last reported for it. A monitor the probe has not checked yet is pending
// with no last-check fields. DownSince is when the currently open incident
// at this probe started, set only while the monitor is down there, so the
// console can show how long the outage has already lasted.
type ProbeMonitor struct {
	MonitorID     int64         `json:"monitorId"`
	Name          string        `json:"name"`
	Enabled       bool          `json:"enabled"`
	Status        MonitorStatus `json:"status"`
	DownSince     *time.Time    `json:"downSince,omitempty"`
	LastCheckAt   *time.Time    `json:"lastCheckAt,omitempty"`
	LastLatencyMs *int64        `json:"lastLatencyMs,omitempty"`
	LastMessage   string        `json:"lastMessage,omitempty"`
}

// ProbeDetail is a probe summary plus every monitor assigned to it.
type ProbeDetail struct {
	ProbeSummary
	Monitors []ProbeMonitor `json:"monitors"`
}

// ProbeTrendPoint is one bucket of a probe's reported checks. Buckets with
// no checks are present with zero totals, so a chart reads gaps as silence
// rather than skipping them.
type ProbeTrendPoint struct {
	Start        time.Time `json:"start"`
	Total        int       `json:"total"`
	OK           int       `json:"ok"`
	AvgLatencyMs *float64  `json:"avgLatencyMs,omitempty"`
}

// ProbeTrend is a probe's check volume over a window at a fixed bucket size
// ("hour" for the 24h window, "day" for longer ones).
type ProbeTrend struct {
	ProbeID string            `json:"probeId"`
	Window  string            `json:"window"`
	Bucket  string            `json:"bucket"`
	Points  []ProbeTrendPoint `json:"points"`
}

// EventType is the notification event kind handed to notifier plugins.
type EventType string

// Event types.
const (
	EventDown EventType = "down"
	EventUp   EventType = "up"
	// EventCertExpiring is the standing condition of a certificate that expires
	// within the monitor's threshold. The check itself stays up: an expiring
	// certificate is a warning, not an outage.
	EventCertExpiring EventType = "cert-expiring"
	// EventStillDown repeats an outage that is still running, on the monitor's
	// own schedule. It is not a new outage, and not a retry.
	EventStillDown EventType = "still-down"
	// EventDomainExpiring is the same standing condition for a domain
	// registration that runs out.
	EventDomainExpiring EventType = "domain-expiring"
	EventRecovered      EventType = "recovered"
	EventTest           EventType = "test"
)

// Event is the notification payload passed to notifier plugins.
//
// The shape is a hard contract: it carries only the fields a notifier needs.
// Credentials and host settings never appear here.
type Event struct {
	Type       EventType      `json:"type"`
	Monitor    EventMonitor   `json:"monitor"`
	Check      EventCheck     `json:"check"`
	Incident   *EventIncident `json:"incident,omitempty"`
	OccurredAt time.Time      `json:"occurredAt"`
	// Probe carries the location label when the event originates from a remote
	// probe; empty for the local probe.
	Probe string `json:"probe,omitempty"`
	// Probes lists every location the aggregate event is about, when the
	// monitor's policy combines locations into one message.
	Probes []string `json:"probes,omitempty"`
}

// EventMonitor is the monitor section of an Event.
type EventMonitor struct {
	ID   int64       `json:"id"`
	Name string      `json:"name"`
	URL  string      `json:"url"`
	Kind MonitorKind `json:"kind"`
}

// EventCheck is the check section of an Event.
type EventCheck struct {
	Status     string `json:"status"`
	LatencyMs  *int64 `json:"latencyMs,omitempty"`
	StatusCode *int   `json:"statusCode,omitempty"`
	Error      string `json:"error,omitempty"`
	// Warning carries a standing condition that is not a failure, such as a
	// certificate that is about to expire.
	Warning string `json:"warning,omitempty"`
	// CertNotAfter is the expiry the warning is about.
	CertNotAfter *time.Time `json:"certNotAfter,omitempty"`
}

// EventIncident is the incident section of an Event.
type EventIncident struct {
	StartedAt           time.Time `json:"startedAt"`
	ConsecutiveFailures int       `json:"consecutiveFailures"`
	// DurationSeconds is how long the incident has been running when the event
	// was produced.
	DurationSeconds int64 `json:"durationSeconds,omitempty"`
}

// CheckOutcome is the result of executing one check.
type CheckOutcome struct {
	OK         bool         `json:"ok"`
	LatencyMs  int64        `json:"latencyMs"`
	StatusCode *int         `json:"statusCode,omitempty"`
	Message    string       `json:"message,omitempty"`
	Phases     *CheckPhases `json:"phases,omitempty"`
	// CertNotAfter is when the certificate of an HTTPS target expires.
	CertNotAfter *time.Time `json:"certNotAfter,omitempty"`
	// DomainNotAfter is when the registration of the target's domain expires.
	DomainNotAfter *time.Time `json:"domainNotAfter,omitempty"`
	// Warning reports a condition that does not fail the check, such as a
	// certificate that expires within the configured threshold.
	Warning string `json:"warning,omitempty"`
	// WarningKind names what the warning is about, so the host announces it
	// once per condition rather than once per probe.
	WarningKind string `json:"warningKind,omitempty"`
	// WarningExpiresAt is the instant the condition is about: the certificate
	// or the domain registration.
	WarningExpiresAt *time.Time `json:"warningExpiresAt,omitempty"`
	// WarningBand is the day band the remaining time has fallen into. Each band
	// is announced once.
	WarningBand int `json:"warningBand,omitempty"`
}

// ErrCheckNotPerformed marks a failed check that produced no verdict about the
// target: the plugin never ran, so the outcome says nothing about the service.
//
// A plugin that throws *is* a verdict — it ran far enough to report that it
// could not reach or authenticate to the target — and deliberately does not
// carry this marker.
var ErrCheckNotPerformed = errors.New("check not performed")

// UptimeBucket is one aggregated point of a monitor's history.
type UptimeBucket struct {
	Start       time.Time `json:"start"`
	Total       int       `json:"total"`
	OK          int       `json:"ok"`
	AvgLatency  *float64  `json:"avgLatencyMs,omitempty"`
	UptimeRatio float64   `json:"uptimeRatio"`
}
