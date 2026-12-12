package checker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

// A domain registration is a standing condition like a certificate: the site
// answers, and the name it is reached by will vanish on a date the registry
// knows. RDAP is the registry's own JSON API, so no new dependency is needed.
const (
	// rdapDefaultBase redirects to the registry that serves the TLD.
	rdapDefaultBase = "https://rdap.org"
	// rdapMaxBody bounds a registry answer.
	rdapMaxBody = 1 << 20
	// rdapTimeout is how long one registry answer may take. It is spent inside
	// the check that asked for it, so it stays well under a check timeout.
	rdapTimeout = 5 * time.Second
	// rdapTTL is how long an answer is trusted: registrations change by hand.
	rdapTTL = 24 * time.Hour
	// rdapFailureTTL is how long a failure is remembered, so an unreachable
	// registry is not asked on every check of every monitor.
	rdapFailureTTL = 15 * time.Minute
	// rdapMaxStripped bounds how many labels are dropped while looking for the
	// registrable domain behind a hostname.
	rdapMaxStripped = 3
	// rdapMaxCacheEntries bounds the in-memory cache. Expired entries are
	// otherwise only removed when their hostname is looked up again, so a
	// long-lived checker would accumulate one entry per hostname ever seen.
	rdapMaxCacheEntries = 512
)

var errDomainNotFound = errors.New("rdap: no registry knows the domain")

// defaultRDAP is the client the built-in HTTP checker uses.
var defaultRDAP = newRDAPClient(rdapDefaultBase)

// domainExpiry is what the registry says about one registration.
type domainExpiry struct {
	Domain  string
	Expires time.Time
}

type rdapEntry struct {
	expiry domainExpiry
	failed bool
	at     time.Time
}

type rdapClient struct {
	base       string
	http       *http.Client
	ttl        time.Duration
	failTTL    time.Duration
	maxEntries int
	now        func() time.Time

	mu    sync.Mutex
	cache map[string]rdapEntry
}

func newRDAPClient(base string) *rdapClient {
	return &rdapClient{
		base:       strings.TrimRight(base, "/"),
		http:       &http.Client{Timeout: rdapTimeout},
		ttl:        rdapTTL,
		failTTL:    rdapFailureTTL,
		maxEntries: rdapMaxCacheEntries,
		now:        time.Now,
		cache:      make(map[string]rdapEntry),
	}
}

// lookup resolves the registration behind a hostname. A hostname is usually not
// the registrable domain — "api.eu.example.com" is registered as "example.com"
// — so labels are dropped until the registry answers one it knows.
func (c *rdapClient) lookup(ctx context.Context, hostname string) (domainExpiry, error) {
	hostname = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(hostname)), ".")
	if hostname == "" || net.ParseIP(hostname) != nil {
		return domainExpiry{}, fmt.Errorf("rdap: %q has no registration", hostname)
	}
	if expiry, failed, ok := c.cached(hostname); ok {
		if failed {
			return domainExpiry{}, fmt.Errorf("rdap: no registration for %q", hostname)
		}
		return expiry, nil
	}

	labels := strings.Split(hostname, ".")
	var lastErr error
	for stripped := 0; stripped <= rdapMaxStripped && len(labels)-stripped >= 2; stripped++ {
		candidate := strings.Join(labels[stripped:], ".")
		expiry, err := c.fetch(ctx, candidate)
		if err == nil {
			c.remember(hostname, rdapEntry{expiry: expiry, at: c.now()})
			return expiry, nil
		}
		lastErr = err
		if !errors.Is(err, errDomainNotFound) {
			break
		}
	}
	c.remember(hostname, rdapEntry{failed: true, at: c.now()})
	if lastErr == nil {
		lastErr = errDomainNotFound
	}
	return domainExpiry{}, lastErr
}

func (c *rdapClient) cached(hostname string) (domainExpiry, bool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.cache[hostname]
	if !ok {
		return domainExpiry{}, false, false
	}
	ttl := c.ttl
	if entry.failed {
		ttl = c.failTTL
	}
	if c.now().Sub(entry.at) > ttl {
		delete(c.cache, hostname)
		return domainExpiry{}, false, false
	}
	return entry.expiry, entry.failed, true
}

// cacheLimit resolves the bound, tolerating clients built as struct
// literals (tests) that never set maxEntries.
func (c *rdapClient) cacheLimit() int {
	if c.maxEntries > 0 {
		return c.maxEntries
	}
	return rdapMaxCacheEntries
}

func (c *rdapClient) remember(hostname string, entry rdapEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.cache[hostname]; !exists && len(c.cache) >= c.cacheLimit() {
		// Evict the oldest entry; at this bound an O(n) scan is cheaper
		// than the bookkeeping a strict LRU would need.
		var oldest string
		var oldestAt time.Time
		for name, e := range c.cache {
			if oldest == "" || e.at.Before(oldestAt) {
				oldest, oldestAt = name, e.at
			}
		}
		delete(c.cache, oldest)
	}
	c.cache[hostname] = entry
}

func (c *rdapClient) fetch(ctx context.Context, domain string) (domainExpiry, error) {
	ctx, cancel := context.WithTimeout(ctx, rdapTimeout)
	defer cancel()

	endpoint := c.base + "/domain/" + url.PathEscape(domain)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return domainExpiry{}, fmt.Errorf("rdap: build request: %w", err)
	}
	req.Header.Set("Accept", "application/rdap+json")
	resp, err := c.http.Do(req)
	if err != nil {
		return domainExpiry{}, fmt.Errorf("rdap: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return domainExpiry{}, errDomainNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return domainExpiry{}, fmt.Errorf("rdap: %s returned %d", domain, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, rdapMaxBody))
	if err != nil {
		return domainExpiry{}, fmt.Errorf("rdap: read answer: %w", err)
	}

	var doc struct {
		Events []struct {
			Action string `json:"eventAction"`
			Date   string `json:"eventDate"`
		} `json:"events"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return domainExpiry{}, fmt.Errorf("rdap: decode answer: %w", err)
	}
	var expires time.Time
	for _, event := range doc.Events {
		if event.Action != "expiration" {
			continue
		}
		at, err := time.Parse(time.RFC3339, event.Date)
		if err != nil {
			continue
		}
		if expires.IsZero() || at.Before(expires) {
			expires = at
		}
	}
	if expires.IsZero() {
		return domainExpiry{}, fmt.Errorf("rdap: %s has no expiration event", domain)
	}
	return domainExpiry{Domain: domain, Expires: expires.UTC()}, nil
}

// applyDomainWarning turns a registration that runs out soon into the same
// standing warning a certificate produces. A registry the host cannot reach,
// a TLD it does not know and an answer it cannot read all leave the check
// verdict alone, which is what keeps an offline host behaving as it did.
func applyDomainWarning(ctx context.Context, result *Result, target *url.URL, threshold int, client *rdapClient) {
	if threshold <= 0 || target == nil || client == nil {
		return
	}
	expiry, err := client.lookup(ctx, target.Hostname())
	if err != nil {
		slog.Default().Debug("domain expiry lookup failed", "host", target.Hostname(), "error", err)
		return
	}
	// The expiry is worth recording even when it is far away: the status page
	// shows it as soon as the monitor asks for a lookup.
	result.DomainNotAfter = &expiry.Expires
	days := int(time.Until(expiry.Expires).Hours() / 24)
	if days >= threshold {
		return
	}
	// One standing condition is reported at a time, and the one that runs out
	// first is the one to act on.
	if result.WarningExpiresAt != nil && !expiry.Expires.Before(*result.WarningExpiresAt) {
		return
	}
	result.Warning = fmt.Sprintf("http: domain %s registration expires in %d day(s) on %s, below the %d day threshold",
		expiry.Domain, days, expiry.Expires.Format("2006-01-02"), threshold)
	result.WarningKind = model.WarningDomain
	result.WarningExpiresAt = &expiry.Expires
	result.WarningBand = model.WarningBand(days, threshold)
}
