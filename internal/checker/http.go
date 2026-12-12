package checker

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

// maxBodyBytes caps the response body so a hostile target cannot exhaust memory.
const maxBodyBytes = 1 << 20

// phaseTracer accumulates the phases of one request. The hooks run on
// transport goroutines and fire again for every redirect hop, so the state is
// guarded and the sums cover the whole attempt.
type phaseTracer struct {
	mu        sync.Mutex
	dns       []time.Time
	connect   map[string]time.Time
	tls       []time.Time
	dnsTotal  time.Duration
	connTotal time.Duration
	tlsTotal  time.Duration
	measured  bool
}

func (p *phaseTracer) trace() *httptrace.ClientTrace {
	p.connect = map[string]time.Time{}
	return &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.dns = append(p.dns, time.Now())
		},
		DNSDone: func(httptrace.DNSDoneInfo) {
			p.mu.Lock()
			defer p.mu.Unlock()
			if len(p.dns) > 0 {
				start := p.dns[0]
				p.dns = p.dns[1:]
				p.dnsTotal += time.Since(start)
				p.measured = true
			}
		},
		ConnectStart: func(network, addr string) {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.connect[network+addr] = time.Now()
		},
		ConnectDone: func(network, addr string, _ error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			if start, ok := p.connect[network+addr]; ok {
				delete(p.connect, network+addr)
				p.connTotal += time.Since(start)
				p.measured = true
			}
		},
		TLSHandshakeStart: func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.tls = append(p.tls, time.Now())
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, _ error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			if len(p.tls) > 0 {
				start := p.tls[0]
				p.tls = p.tls[1:]
				p.tlsTotal += time.Since(start)
				p.measured = true
			}
		},
	}
}

// phases reports the accumulated breakdown of an attempt that took latency in
// total. Phases that did not happen — no TLS on a plain request, a reused
// connection — are left out, and whatever is left of the total is the transfer.
func (p *phaseTracer) phases(latency time.Duration) *model.CheckPhases {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.measured {
		return nil
	}
	out := &model.CheckPhases{}
	taken := time.Duration(0)
	if p.dnsTotal > 0 {
		ms := p.dnsTotal.Milliseconds()
		out.DNSMs = &ms
		taken += p.dnsTotal
	}
	if p.connTotal > 0 {
		ms := p.connTotal.Milliseconds()
		out.ConnectMs = &ms
		taken += p.connTotal
	}
	if p.tlsTotal > 0 {
		ms := p.tlsTotal.Milliseconds()
		out.TLSMs = &ms
		taken += p.tlsTotal
	}
	transfer := latency - taken
	if transfer < 0 {
		transfer = 0
	}
	ms := transfer.Milliseconds()
	out.TransferMs = &ms
	return out
}

func withPhases(r Result, phases *model.CheckPhases) Result {
	r.Phases = phases
	return r
}

// withCert records when the certificate of the target expires. A response that
// never reached TLS has none, which is not a failure by itself.
func withCert(r Result, resp *http.Response) Result {
	if resp != nil && resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		notAfter := resp.TLS.PeerCertificates[0].NotAfter
		r.CertNotAfter = &notAfter
	}
	return r
}

type httpChecker struct {
	// rdap is nil in the built-in registry, which then uses the default client.
	rdap *rdapClient
}

// rdapClient returns the client this checker was built with, or the shared one.
func (c httpChecker) rdapClient() *rdapClient {
	if c.rdap != nil {
		return c.rdap
	}
	return defaultRDAP
}

type httpOptions struct {
	Method             string            `json:"method"`
	Headers            map[string]string `json:"headers"`
	Body               string            `json:"body"`
	ExpectedStatus     statusExpectation `json:"expectedStatus"`
	Keyword            string            `json:"keyword"`
	KeywordAbsent      string            `json:"keywordAbsent"`
	JSONPath           string            `json:"jsonPath"`
	JSONPathExpected   *string           `json:"jsonPathExpected"`
	FollowRedirects    *bool             `json:"followRedirects"`
	InsecureSkipVerify bool              `json:"insecureSkipVerify"`
	CertExpiryDays     int               `json:"certExpiryDays"`
	DomainExpiryDays   int               `json:"domainExpiryDays"`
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

func (c httpChecker) Check(ctx context.Context, req Request) Result {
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

	tracer := &phaseTracer{}
	httpReq = httpReq.WithContext(httptrace.WithClientTrace(httpReq.Context(), tracer.trace()))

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
		phases := tracer.phases(time.Since(start))
		if isTimeout(ctx, err) {
			return withPhases(failNow(start, "http: %s", timeoutMessage(req)), phases)
		}
		return withPhases(failNow(start, "http request failed: %v", err), phases)
	}
	defer resp.Body.Close()

	// The body is always drained (up to the cap) so latency measures the
	// transfer, but it is only held when an assertion needs it: a plain
	// status check streams up to a megabyte through discard instead of
	// allocating it per check, per concurrent monitor.
	var raw []byte
	var readErr error
	if opts.Keyword == "" && opts.KeywordAbsent == "" && opts.JSONPath == "" {
		_, readErr = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))
	} else {
		raw, readErr = io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	}
	latency := time.Since(start)
	code := resp.StatusCode
	phases := tracer.phases(latency)

	if readErr != nil {
		if isTimeout(ctx, readErr) {
			return withCert(withPhases(failure(start, latency, &code, "http: %s", timeoutMessage(req)), phases), resp)
		}
		return withCert(withPhases(failure(start, latency, &code, "http: reading response body failed: %v", readErr), phases), resp)
	}

	if !opts.ExpectedStatus.matches(code) {
		return withCert(withPhases(failure(start, latency, &code, "http: unexpected status %d (expected %s)", code, opts.ExpectedStatus.label()), phases), resp)
	}
	if opts.Keyword != "" && !bytes.Contains(raw, []byte(opts.Keyword)) {
		return withCert(withPhases(failure(start, latency, &code, "http: keyword %q not found in response body", opts.Keyword), phases), resp)
	}
	if opts.KeywordAbsent != "" && bytes.Contains(raw, []byte(opts.KeywordAbsent)) {
		return withCert(withPhases(failure(start, latency, &code, "http: forbidden keyword %q present in response body", opts.KeywordAbsent), phases), resp)
	}
	if opts.JSONPath != "" {
		if msg := checkJSONPath(raw, opts); msg != "" {
			return withCert(withPhases(failure(start, latency, &code, "%s", msg), phases), resp)
		}
	}
	// An expiring certificate is a warning, not a failure: the site answers
	// correctly, and turning that into an outage would page somebody about a
	// service that is up.
	result := success(start, latency, &code)
	applyCertWarning(&result, resp, opts.CertExpiryDays)
	// The lookup is a second network round trip and runs after the latency has
	// been measured, so it never inflates what the monitor reports.
	applyDomainWarning(ctx, &result, httpReq.URL, opts.DomainExpiryDays, c.rdapClient())
	return withCert(withPhases(result, phases), resp)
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

// applyCertWarning records a certificate that expires within the configured
// threshold, as a message a human can act on plus the condition the host
// announces once.
func applyCertWarning(result *Result, resp *http.Response, certExpiryDays int) {
	warning, notAfter, ok := certWarning(resp, certExpiryDays)
	if !ok {
		return
	}
	result.Warning = warning
	result.WarningKind = model.WarningCert
	result.WarningExpiresAt = &notAfter
	result.WarningBand = model.WarningBand(int(time.Until(notAfter).Hours()/24), certExpiryDays)
}

// certWarning reports a certificate that expires within the configured
// threshold, along with the expiry it is about.
func certWarning(resp *http.Response, certExpiryDays int) (string, time.Time, bool) {
	if certExpiryDays <= 0 || resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
		return "", time.Time{}, false
	}
	notAfter := resp.TLS.PeerCertificates[0].NotAfter
	remaining := time.Until(notAfter)
	if remaining >= time.Duration(certExpiryDays)*24*time.Hour {
		return "", time.Time{}, false
	}
	return fmt.Sprintf("http: TLS certificate expires in %d day(s), below the %d day threshold", int(remaining.Hours()/24), certExpiryDays), notAfter, true
}
