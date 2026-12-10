package market

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"syscall"
)

// Reason classifies why an index address could not be used. The values reach
// the web UI inside the error envelope, so they are part of the API surface.
type Reason string

const (
	ReasonNotConfigured Reason = "not_configured"
	ReasonNotFound      Reason = "not_found"
	ReasonUnauthorized  Reason = "unauthorized"
	ReasonForbidden     Reason = "forbidden"
	ReasonRateLimited   Reason = "rate_limited"
	ReasonServerError   Reason = "server_error"
	ReasonStatus        Reason = "status"
	ReasonTimeout       Reason = "timeout"
	ReasonDNS           Reason = "dns"
	ReasonRefused       Reason = "refused"
	ReasonCanceled      Reason = "canceled"
	ReasonRead          Reason = "read"
	ReasonParse         Reason = "parse"
	// ReasonUnsupported is an index whose schema version this host does not know.
	// It is not a parse failure: the bytes are fine, this binary is too old.
	ReasonUnsupported Reason = "unsupported"
	// ReasonRequest is a URL that could not be built or a transport failure
	// nothing more specific describes.
	ReasonRequest Reason = "request"
)

// IndexAttempt records why one candidate address failed. It deliberately
// carries no response body: an HTML error page would be echoed straight into
// the operator's toast.
type IndexAttempt struct {
	URL    string `json:"url"`
	Reason Reason `json:"reason"`
	Status int    `json:"status,omitempty"`
}

// IndexError reports that no candidate address produced a usable index.
type IndexError struct {
	// Code is the reason of the configured address rather than of a derived
	// mirror: the address the operator can edit is the one that explains the
	// failure.
	Code     Reason         `json:"code"`
	Attempts []IndexAttempt `json:"attempts"`

	detail string
	err    error
}

func (e *IndexError) Error() string {
	switch {
	case e.Code == ReasonNotConfigured:
		return "no plugin index URL is configured"
	case e.detail == "":
		return "could not load the plugin index"
	default:
		return "could not load the plugin index (" + e.detail + ")"
	}
}

// Unwrap exposes the configured address's failure, so errors.Is still finds
// sentinels such as context.DeadlineExceeded.
func (e *IndexError) Unwrap() error { return e.err }

// fetchError is one failed attempt. Carrying the reason next to the
// underlying error saves callers from re-deriving it from the message.
type fetchError struct {
	reason Reason
	status int
	err    error
}

func (e *fetchError) Error() string {
	switch {
	case isStatusReason(e.reason):
		return fmt.Sprintf("status %d", e.status)
	case e.reason == ReasonParse:
		return fmt.Sprintf("parse index: %v", e.err)
	case e.err != nil:
		return e.err.Error()
	default:
		return string(e.reason)
	}
}

func (e *fetchError) Unwrap() error { return e.err }

func (e *fetchError) attempt(address string) IndexAttempt {
	return IndexAttempt{URL: address, Reason: e.reason, Status: e.status}
}

func isStatusReason(reason Reason) bool {
	switch reason {
	case ReasonNotFound, ReasonUnauthorized, ReasonForbidden, ReasonRateLimited,
		ReasonServerError, ReasonStatus:
		return true
	default:
		return false
	}
}

// reasonForStatus names an HTTP response that did not yield an index.
func reasonForStatus(status int) Reason {
	switch {
	case status == http.StatusNotFound:
		return ReasonNotFound
	case status == http.StatusUnauthorized:
		return ReasonUnauthorized
	case status == http.StatusForbidden:
		return ReasonForbidden
	case status == http.StatusTooManyRequests:
		return ReasonRateLimited
	case status >= http.StatusInternalServerError:
		return ReasonServerError
	default:
		return ReasonStatus
	}
}

// classifyTransport turns a transport failure into a reason. DNS, refused
// connections and timeouts all mean "the server has no route", which is one
// sentence in the UI, but they point at different fixes, so they stay distinct
// for the detail list.
func classifyTransport(ctx context.Context, err error) Reason {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}

	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return ReasonCanceled
	}
	if isTimeout(ctx, err) {
		return ReasonTimeout
	}

	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return ReasonDNS
	}
	// A refused connection arrives as `dial tcp <addr>: connect: connection
	// refused`, so the *net.OpError's Op is "dial" and the signal is the errno
	// underneath it.
	if errors.Is(err, syscall.ECONNREFUSED) {
		return ReasonRefused
	}
	return ReasonRequest
}

// isTimeout reports whether err means a deadline elapsed rather than the
// remote end answering slowly.
func isTimeout(ctx context.Context, err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return errors.Is(ctx.Err(), context.DeadlineExceeded)
}
