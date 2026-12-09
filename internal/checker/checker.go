// Package checker executes the built-in monitor checks locally.
package checker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

// defaultTimeout applies when a request carries no usable deadline.
const defaultTimeout = 10 * time.Second

// Request describes one check execution.
type Request struct {
	MonitorID int64
	Kind      model.MonitorKind
	Address   string          // the monitor's target field
	Options   json.RawMessage // kind-specific config, may be nil/empty
	Timeout   time.Duration   // hard deadline for the whole check
}

// Result is the outcome of one check.
type Result struct {
	OK         bool
	LatencyMs  int64  // wall-clock duration of the attempt
	StatusCode *int   // HTTP status when applicable, else nil
	Message    string // human-readable failure reason, empty when OK
	// Phases splits an HTTP request into DNS, connect, TLS and transfer time.
	Phases *model.CheckPhases
	// CertNotAfter is when the leaf certificate of an HTTPS target expires,
	// which the status page shows without having to make its own connection.
	CertNotAfter *time.Time
	// Warning is a condition the check found without failing: a certificate
	// that expires soon, for instance. Empty when there is nothing to say.
	Warning string
	// WarningKind, WarningExpiresAt and WarningBand describe the condition so
	// the host can announce it once per band instead of once per check.
	WarningKind      string
	WarningExpiresAt *time.Time
	WarningBand      int
	// DomainNotAfter is when the registration of the target's domain expires,
	// whether or not that is close enough to warn about.
	DomainNotAfter *time.Time
}

// Checker executes one kind of check. It must never panic and must always
// return a Result, converting errors into a failed Result with a Message.
type Checker interface {
	Check(ctx context.Context, req Request) Result
}

// Registry resolves a monitor kind to its checker.
type Registry struct {
	checkers map[model.MonitorKind]Checker
}

// NewRegistry builds a registry holding the four built-in checkers.
func NewRegistry() *Registry {
	return &Registry{checkers: map[model.MonitorKind]Checker{
		model.KindHTTP: httpChecker{},
		model.KindTCP:  tcpChecker{},
		model.KindICMP: icmpChecker{},
		model.KindDNS:  dnsChecker{},
	}}
}

// Get returns the checker for a kind; push and plugin kinds are not built in.
func (r *Registry) Get(kind model.MonitorKind) (Checker, bool) {
	if r == nil {
		return nil, false
	}
	c, ok := r.checkers[kind]
	return c, ok
}

func timeoutOf(req Request) time.Duration {
	if req.Timeout <= 0 {
		return defaultTimeout
	}
	return req.Timeout
}

func withTimeout(ctx context.Context, req Request) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(ctx, timeoutOf(req))
}

func timeoutMessage(req Request) string {
	return fmt.Sprintf("check timed out after %s", timeoutOf(req))
}

// isTimeout reports whether err means the deadline elapsed rather than a real failure.
func isTimeout(ctx context.Context, err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	return ctx.Err() == context.DeadlineExceeded
}

func result(start time.Time, latency time.Duration, code *int, ok bool, format string, args ...any) Result {
	return Result{
		OK:         ok,
		LatencyMs:  latency.Milliseconds(),
		StatusCode: code,
		Message:    fmt.Sprintf(format, args...),
	}
}

func failure(start time.Time, latency time.Duration, code *int, format string, args ...any) Result {
	return result(start, latency, code, false, format, args...)
}

// failNow is for failures raised before any latency has been measured.
func failNow(start time.Time, format string, args ...any) Result {
	return failure(start, time.Since(start), nil, format, args...)
}

func success(start time.Time, latency time.Duration, code *int) Result {
	return result(start, latency, code, true, "")
}

// decodeOptions fills dst from raw, tolerating nil, empty and JSON null options.
func decodeOptions(raw json.RawMessage, dst any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dst)
}
