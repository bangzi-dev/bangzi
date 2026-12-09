package statuspage

import (
	"context"
	"html"
	"html/template"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

// The snippets load a provider script from its own origin, which cannot be
// pinned with subresource integrity: these endpoints serve whatever the
// provider currently ships. The page therefore stays script-free unless an
// operator deliberately configures analytics, and the policy is narrowed to
// that one origin rather than opened up.

// domainCacheTTL is how long a host to page mapping is trusted. Saving a page
// invalidates nothing, so a new domain starts answering within this window.
const domainCacheTTL = 30 * time.Second

// analyticsIDPattern keeps an analytics identifier to what can be embedded in a
// snippet without escaping games.
var analyticsIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

type domainCache struct {
	mu      sync.Mutex
	loaded  time.Time
	mapping map[string]string
}

// DomainSlug returns the slug of the page served on a host, if one is
// configured. The mapping is cached briefly because every request on a custom
// domain asks for it.
func (r *Renderer) DomainSlug(ctx context.Context, host string) (string, bool) {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return "", false
	}

	r.domains.mu.Lock()
	defer r.domains.mu.Unlock()
	if r.domains.mapping == nil || time.Since(r.domains.loaded) > domainCacheTTL {
		mapping, err := r.store.ListStatusPageDomainSlugs(ctx)
		if err != nil {
			r.logger.Error("load status page domains", "error", err)
			return "", false
		}
		r.domains.mapping = mapping
		r.domains.loaded = time.Now()
	}
	slug, ok := r.domains.mapping[host]
	return slug, ok
}

// hostOnly strips the port from a Host header.
func hostOnly(host string) string {
	if host == "" {
		return ""
	}
	if idx := strings.LastIndex(host, ":"); idx > 0 && !strings.Contains(host[idx:], "]") {
		return host[:idx]
	}
	return host
}

// analytics returns the snippet a page loads, and the content security policy
// additions it needs. An unusable configuration yields no snippet at all
// rather than a broken one.
func analytics(page model.StatusPage) (template.HTML, string) {
	if page.AnalyticsType == "" || !analyticsIDPattern.MatchString(page.AnalyticsID) {
		return "", ""
	}
	id := html.EscapeString(page.AnalyticsID)

	switch page.AnalyticsType {
	case "google":
		snippet := `<script async src="https://www.googletagmanager.com/gtag/js?id=` + id + `"></script>` +
			`<script>window.dataLayer=window.dataLayer||[];function gtag(){dataLayer.push(arguments);}gtag('js',new Date());gtag('config','` + id + `');</script>`
		return template.HTML(snippet), "script-src 'self' 'unsafe-inline' https://www.googletagmanager.com; connect-src 'self' https://www.google-analytics.com"
	case "umami":
		src, host, ok := analyticsSource(page.AnalyticsScriptURL)
		if !ok {
			return "", ""
		}
		return template.HTML(`<script defer src="` + src + `" data-website-id="` + id + `"></script>`),
			"script-src 'self' " + host + "; connect-src 'self' " + host
	case "plausible":
		src, host, ok := analyticsSource(page.AnalyticsScriptURL)
		if !ok {
			return "", ""
		}
		return template.HTML(`<script defer data-domain="` + id + `" src="` + src + `"></script>`),
			"script-src 'self' " + host + "; connect-src 'self' " + host
	case "matomo":
		src, host, ok := analyticsSource(page.AnalyticsScriptURL)
		if !ok {
			return "", ""
		}
		snippet := `<script>var _paq=window._paq=window._paq||[];_paq.push(['trackPageView']);_paq.push(['setSiteId','` + id + `']);</script>` +
			`<script src="` + src + `"></script>`
		return template.HTML(snippet), "script-src 'self' 'unsafe-inline' " + host + "; connect-src 'self' " + host
	case "rybbit":
		src, host, ok := analyticsSource(page.AnalyticsScriptURL)
		if !ok {
			return "", ""
		}
		return template.HTML(`<script src="` + src + `" data-site-id="` + id + `" defer></script>`),
			"script-src 'self' " + host + "; connect-src 'self' " + host
	default:
		return "", ""
	}
}

// analyticsSource validates a script address and returns it with the origin a
// policy has to allow.
func analyticsSource(raw string) (string, string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", "", false
	}
	return html.EscapeString(parsed.String()), parsed.Scheme + "://" + parsed.Host, true
}
