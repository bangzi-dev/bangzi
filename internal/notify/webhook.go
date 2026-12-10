package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

// WebhookConfig is the configuration of the built-in webhook template channel.
type WebhookConfig struct {
	URL          string            `json:"url"`
	Method       string            `json:"method"`
	Headers      map[string]string `json:"headers"`
	BodyTemplate string            `json:"bodyTemplate"`
}

// maxWebhookResponse bounds how much of a webhook response is read for error
// reporting.
const maxWebhookResponse = 64 << 10

// maxRetryAfter caps a pause a provider asks for, so a hostile or broken
// Retry-After header cannot park a notification for a day.
const maxRetryAfter = 5 * time.Minute

// permanentError marks a delivery failure that another attempt cannot fix: a
// rejected configuration or a 4xx the provider will keep rejecting.
type permanentError struct{ err error }

func (e *permanentError) Error() string { return e.err.Error() }
func (e *permanentError) Unwrap() error { return e.err }

// retryAfterError carries the pause a provider asked for with Retry-After.
type retryAfterError struct {
	err  error
	wait time.Duration
}

func (e *retryAfterError) Error() string { return e.err.Error() }
func (e *retryAfterError) Unwrap() error { return e.err }

// isPermanent reports whether err is a failure another attempt cannot fix.
func isPermanent(err error) bool {
	var target *permanentError
	return errors.As(err, &target)
}

// requestedWait returns the pause a provider asked for, if it asked for one.
// Zero is a pause too — "come back at once" — so presence is reported apart
// from the duration.
func requestedWait(err error) (time.Duration, bool) {
	var target *retryAfterError
	if errors.As(err, &target) {
		return target.wait, true
	}
	return 0, false
}

// parseRetryAfter reads a Retry-After header, given either as a number of
// seconds or as an HTTP date. The second result reports whether the header
// carried a usable pause at all; an instant in the past means "now".
func parseRetryAfter(value string) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds < 0 {
			return 0, false
		}
		return min(time.Duration(seconds)*time.Second, maxRetryAfter), true
	}
	at, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}
	return min(max(time.Until(at), 0), maxRetryAfter), true
}

// ParseWebhookConfig decodes and validates a webhook channel configuration.
func ParseWebhookConfig(raw json.RawMessage) (WebhookConfig, error) {
	var cfg WebhookConfig
	if len(raw) == 0 {
		return cfg, fmt.Errorf("webhook config is empty")
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("decode webhook config: %w", err)
	}
	if strings.TrimSpace(cfg.URL) == "" {
		return cfg, fmt.Errorf("webhook url is required")
	}
	parsed, err := url.Parse(cfg.URL)
	if err != nil {
		return cfg, fmt.Errorf("parse webhook url: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return cfg, fmt.Errorf("webhook url must use http or https")
	}
	if parsed.Host == "" {
		return cfg, fmt.Errorf("webhook url has no host")
	}
	if cfg.Method == "" {
		cfg.Method = http.MethodPost
	}
	cfg.Method = strings.ToUpper(cfg.Method)
	return cfg, nil
}

// placeholders flattens an event into the dotted names a body template may
// reference. Names mirror the event object handed to notifier plugins.
func placeholders(ev model.Event) map[string]string {
	values := map[string]string{
		"type":       string(ev.Type),
		"occurredAt": ev.OccurredAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
		"probe":      ev.Probe,

		"monitor.id":   strconv.FormatInt(ev.Monitor.ID, 10),
		"monitor.name": ev.Monitor.Name,
		"monitor.url":  ev.Monitor.URL,
		"monitor.kind": string(ev.Monitor.Kind),

		"check.status":     ev.Check.Status,
		"check.error":      ev.Check.Error,
		"check.warning":    ev.Check.Warning,
		"check.latencyMs":  "",
		"check.statusCode": "",
		// A warning may be about a certificate that expires; the instant is
		// empty for every other event.
		"check.certNotAfter": "",
	}
	if ev.Check.CertNotAfter != nil {
		values["check.certNotAfter"] = ev.Check.CertNotAfter.UTC().Format("2006-01-02T15:04:05Z07:00")
	}
	if ev.Check.LatencyMs != nil {
		values["check.latencyMs"] = strconv.FormatInt(*ev.Check.LatencyMs, 10)
	}
	if ev.Check.StatusCode != nil {
		values["check.statusCode"] = strconv.Itoa(*ev.Check.StatusCode)
	}
	values["probes"] = strings.Join(ev.Probes, ", ")
	if ev.Incident != nil {
		values["incident.startedAt"] = ev.Incident.StartedAt.UTC().Format("2006-01-02T15:04:05Z07:00")
		values["incident.consecutiveFailures"] = strconv.Itoa(ev.Incident.ConsecutiveFailures)
		values["incident.durationSeconds"] = strconv.FormatInt(ev.Incident.DurationSeconds, 10)
	} else {
		values["incident.startedAt"] = ""
		values["incident.consecutiveFailures"] = ""
		values["incident.durationSeconds"] = ""
	}
	return values
}

// RenderBody expands {{name}} placeholders in a webhook body template.
//
// A bare {{name}} is escaped for use inside a JSON string literal, because
// almost every webhook body is JSON and an unescaped quote in a monitor name
// would otherwise produce invalid JSON or inject fields. Use {{name:raw}} when
// the template is not JSON.
func RenderBody(template string, ev model.Event) (string, error) {
	values := placeholders(ev)
	var out strings.Builder

	for i := 0; i < len(template); {
		start := strings.Index(template[i:], "{{")
		if start < 0 {
			out.WriteString(template[i:])
			break
		}
		start += i
		end := strings.Index(template[start:], "}}")
		if end < 0 {
			return "", fmt.Errorf("unterminated placeholder at offset %d", start)
		}
		end += start

		out.WriteString(template[i:start])

		token := strings.TrimSpace(template[start+2 : end])
		raw := false
		if name, ok := strings.CutSuffix(token, ":raw"); ok {
			token = strings.TrimSpace(name)
			raw = true
		}
		value, ok := values[token]
		if !ok {
			return "", fmt.Errorf("unknown placeholder %q", token)
		}
		if raw {
			out.WriteString(value)
		} else {
			out.WriteString(jsonEscape(value))
		}
		i = end + 2
	}
	return out.String(), nil
}

func jsonEscape(s string) string {
	encoded, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	return string(encoded[1 : len(encoded)-1])
}

// SendWebhook renders and delivers an event through a webhook channel.
func SendWebhook(ctx context.Context, client *http.Client, raw json.RawMessage, ev model.Event) error {
	cfg, err := ParseWebhookConfig(raw)
	if err != nil {
		return &permanentError{err: err}
	}

	body := cfg.BodyTemplate
	if strings.TrimSpace(body) == "" {
		encoded, err := json.Marshal(ev)
		if err != nil {
			return fmt.Errorf("encode event: %w", err)
		}
		body = string(encoded)
	} else {
		body, err = RenderBody(cfg.BodyTemplate, ev)
		if err != nil {
			return &permanentError{err: fmt.Errorf("render webhook body: %w", err)}
		}
	}

	req, err := http.NewRequestWithContext(ctx, cfg.Method, cfg.URL, strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("build webhook request: %w", err)
	}
	for key, value := range cfg.Headers {
		req.Header.Set(key, value)
	}
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("send webhook: %w", err)
	}
	defer resp.Body.Close()

	payload, _ := io.ReadAll(io.LimitReader(resp.Body, maxWebhookResponse))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		failure := fmt.Errorf("webhook returned %d: %s", resp.StatusCode, snippet(payload))
		if statusIsPermanent(resp.StatusCode) {
			return &permanentError{err: failure}
		}
		if wait, ok := parseRetryAfter(resp.Header.Get("Retry-After")); ok {
			return &retryAfterError{err: failure, wait: wait}
		}
		return failure
	}
	return nil
}

func snippet(payload []byte) string {
	text := strings.TrimSpace(string(bytes.TrimSpace(payload)))
	if len(text) > 200 {
		return text[:200] + "…"
	}
	return text
}

// statusIsPermanent reports whether a provider's answer means the request
// itself is wrong. A timeout, a rate limit and a server error are worth
// another attempt; the rest of the 4xx range is not.
func statusIsPermanent(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusTooManyRequests:
		return false
	}
	return status >= 400 && status < 500
}
