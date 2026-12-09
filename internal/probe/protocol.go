// Package probe holds the wire protocol shared by the server and the probe
// binary, plus the server-side and probe-side implementations of it.
//
// A probe only ever makes outbound connections: it opens no listening port, so
// it can live on a machine the operator does not want to expose.
package probe

import (
	"encoding/json"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

// ProtocolVersion is the version this build speaks.
const ProtocolVersion = 2

// MinSupportedProtocolVersion is the oldest probe protocol the server accepts.
// Accepting one generation back lets an operator upgrade the server before
// rolling out new probes.
const MinSupportedProtocolVersion = 1

// HandshakeRequest is the first thing a probe sends.
type HandshakeRequest struct {
	Name            string `json:"name"`
	Location        string `json:"location"`
	Version         string `json:"version"`
	ProtocolVersion int    `json:"protocolVersion"`
}

// HandshakeResponse tells the probe who it is and how to behave.
type HandshakeResponse struct {
	ProbeID         string `json:"probeId"`
	Name            string `json:"name"`
	Location        string `json:"location"`
	ProtocolVersion int    `json:"protocolVersion"`
	ServerVersion   string `json:"serverVersion"`
	// HeartbeatSec is how often to poll when the event stream is unavailable.
	HeartbeatSec int `json:"heartbeatSec"`
	// UpgradeRequired is set when the probe is too old to be served.
	UpgradeRequired bool   `json:"upgradeRequired,omitempty"`
	Message         string `json:"message,omitempty"`
}

// MonitorSpec is one monitor assigned to a probe.
type MonitorSpec struct {
	ID          int64           `json:"id"`
	Name        string          `json:"name"`
	Kind        string          `json:"kind"`
	PluginID    string          `json:"pluginId,omitempty"`
	Target      string          `json:"target"`
	Config      json.RawMessage `json:"config"`
	IntervalSec int             `json:"intervalSec"`
	TimeoutSec  int             `json:"timeoutSec"`
}

// PluginSpec describes a check plugin the probe needs to run a monitor.
type PluginSpec struct {
	ID        string `json:"id"`
	Version   string `json:"version"`
	Integrity string `json:"integrity"`
	// URL is where the probe fetches the package from.
	URL string `json:"url"`
}

// ConfigResponse is the full assignment for one probe.
type ConfigResponse struct {
	// Revision changes whenever the assignment changes, so a probe can tell
	// whether it needs to re-read anything.
	Revision string        `json:"revision"`
	Monitors []MonitorSpec `json:"monitors"`
	Plugins  []PluginSpec  `json:"plugins"`
}

// Result is one check outcome reported by a probe.
type Result struct {
	MonitorID  int64              `json:"monitorId"`
	At         time.Time          `json:"at"`
	OK         bool               `json:"ok"`
	LatencyMs  int64              `json:"latencyMs"`
	StatusCode *int               `json:"statusCode,omitempty"`
	Message    string             `json:"message,omitempty"`
	Phases     *model.CheckPhases `json:"phases,omitempty"`
	// CertNotAfter is when the certificate of an HTTPS target expires.
	CertNotAfter *time.Time `json:"certNotAfter,omitempty"`
	// DomainNotAfter is when the registration of the target's domain expires.
	DomainNotAfter *time.Time `json:"domainNotAfter,omitempty"`
	// Warning is a condition the check found without failing, such as a
	// certificate that expires soon.
	Warning string `json:"warning,omitempty"`
	// WarningKind and WarningExpiresAt identify the condition, so the host can
	// announce it once across every probe that reports it.
	WarningKind      string     `json:"warningKind,omitempty"`
	WarningExpiresAt *time.Time `json:"warningExpiresAt,omitempty"`
	WarningBand      int        `json:"warningBand,omitempty"`
}

// ResultsRequest is a batch of outcomes, including any buffered while the
// probe was offline.
type ResultsRequest struct {
	Results []Result `json:"results"`
}

// ResultsResponse reports how many outcomes were accepted.
type ResultsResponse struct {
	Accepted int `json:"accepted"`
}

// Endpoint paths, relative to the server base URL.
const (
	PathHandshake = "/api/v1/probe/handshake"
	PathConfig    = "/api/v1/probe/config"
	PathStream    = "/api/v1/probe/stream"
	PathResults   = "/api/v1/probe/results"
	PathPlugin    = "/api/v1/probe/plugins/"
)
