package checker

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// maxBodyBytes caps the response body so a hostile target cannot exhaust memory.
const maxBodyBytes = 1 << 20

type httpChecker struct{}

type httpOptions struct {
	Method             string            `json:"method"`
	Headers            map[string]string `json:"headers"`
	Body               string            `json:"body"`
	ExpectedStatus     []int             `json:"expectedStatus"`
	Keyword            string            `json:"keyword"`
	KeywordAbsent      string            `json:"keywordAbsent"`
	JSONPath           string            `json:"jsonPath"`
	JSONPathExpected   *string           `json:"jsonPathExpected"`
	FollowRedirects    *bool             `json:"followRedirects"`
	InsecureSkipVerify bool              `json:"insecureSkipVerify"`
	CertExpiryDays     int               `json:"certExpiryDays"`
}

func (o httpOptions) method() string {
	if strings.TrimSpace(o.Method) == "" {
		return http.MethodGet
	}
	return strings.ToUpper(strings.TrimSpace(o.Method))
}

func (o httpOptions) followRedirects() bool {
	return o.FollowRedirects == nil || *o.FollowRedirects
}

func (httpChecker) Check(ctx context.Context, req Request) Result {
	start := time.Now()
	ctx, cancel := withTimeout(ctx, req)
	defer cancel()

	var opts httpOptions
	if err := decodeOptions(req.Options, &opts); err != nil {
		return failNow(start, "http: invalid options: %v", err)
	}

	var body io.Reader
	if opts.Body != "" {
		body = strings.NewReader(opts.Body)
	}
	httpReq, err := http.NewRequestWithContext(ctx, opts.method(), req.Address, body)
	if err != nil {
		return failNow(start, "http: invalid request: %v", err)
	}
	for k, v := range opts.Headers {
		httpReq.Header.Set(k, v)
	}

	transport := &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		DisableKeepAlives: true,
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: opts.InsecureSkipVerify},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{Transport: transport}
	if !opts.followRedirects() {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		if isTimeout(ctx, err) {
			return failNow(start, "http: %s", timeoutMessage(req))
		}
		return failNow(start, "http request failed: %v", err)
	}
	defer resp.Body.Close()

	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	latency := time.Since(start)
	code := resp.StatusCode

	if readErr != nil {
		if isTimeout(ctx, readErr) {
			return failure(start, latency, &code, "http: %s", timeoutMessage(req))
		}
		return failure(start, latency, &code, "http: reading response body failed: %v", readErr)
	}

	if !statusAccepted(code, opts.ExpectedStatus) {
		return failure(start, latency, &code, "http: unexpected status %d (expected %s)", code, expectedStatusLabel(opts.ExpectedStatus))
	}
	if opts.Keyword != "" && !strings.Contains(string(raw), opts.Keyword) {
		return failure(start, latency, &code, "http: keyword %q not found in response body", opts.Keyword)
	}
	if opts.KeywordAbsent != "" && strings.Contains(string(raw), opts.KeywordAbsent) {
		return failure(start, latency, &code, "http: forbidden keyword %q present in response body", opts.KeywordAbsent)
	}
	if opts.JSONPath != "" {
		if msg := checkJSONPath(raw, opts); msg != "" {
			return failure(start, latency, &code, "%s", msg)
		}
	}
	if msg := checkCertExpiry(resp, opts.CertExpiryDays); msg != "" {
		return failure(start, latency, &code, "%s", msg)
	}
	return success(start, latency, &code)
}

func statusAccepted(code int, expected []int) bool {
	if len(expected) == 0 {
		return code >= 200 && code <= 299
	}
	for _, want := range expected {
		if want == code {
			return true
		}
	}
	return false
}

func expectedStatusLabel(expected []int) string {
	if len(expected) == 0 {
		return "2xx"
	}
	parts := make([]string, 0, len(expected))
	for _, code := range expected {
		parts = append(parts, fmt.Sprint(code))
	}
	return strings.Join(parts, ", ")
}

func checkJSONPath(raw []byte, opts httpOptions) string {
	doc, err := decodeJSON(raw)
	if err != nil {
		return fmt.Sprintf("http: json path %q could not be evaluated: response is not valid JSON: %v", opts.JSONPath, err)
	}
	value, err := evalJSONPath(doc, opts.JSONPath)
	if err != nil {
		return fmt.Sprintf("http: json path %q did not resolve: %v", opts.JSONPath, err)
	}
	if opts.JSONPathExpected == nil {
		return ""
	}
	got := jsonValueString(value)
	if got != *opts.JSONPathExpected {
		return fmt.Sprintf("http: json path %q resolved to %q, expected %q", opts.JSONPath, got, *opts.JSONPathExpected)
	}
	return ""
}

func checkCertExpiry(resp *http.Response, certExpiryDays int) string {
	if certExpiryDays <= 0 || resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
		return ""
	}
	notAfter := resp.TLS.PeerCertificates[0].NotAfter
	remaining := time.Until(notAfter)
	if remaining >= time.Duration(certExpiryDays)*24*time.Hour {
		return ""
	}
	return fmt.Sprintf("http: TLS certificate expires in %d day(s), below the %d day threshold", int(remaining.Hours()/24), certExpiryDays)
}
