// Package update asks GitHub for the newest published release, and answers the
// question an operator asks next: "is there a newer one than this?".
//
// It is a notice, never a self-updater. Replacing a running binary means a
// graceful shutdown path, container detection and a signature to trust, none of
// which belongs in the console. All this package does is read a tag.
package update

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// DefaultEndpoint is the GitHub releases API for this project.
const DefaultEndpoint = "https://api.github.com/repos/bangzi-dev/bangzi/releases/latest"

// Release is what the upstream reported about its newest release.
type Release struct {
	// Version is the bare form ("0.1.2"), the same spelling the console and the
	// CLI use for the running build.
	Version string
	// Tag is the tag as published ("v0.1.2"), which is also the image tag an
	// operator would pull.
	Tag string
	// URL is the release notes page.
	URL string
}

// tagShape is what a release tag has to look like to be usable as a version.
// GitHub's "latest" endpoint already skips drafts and pre-releases, so anything
// else here is a mistyped tag or an error body, and neither is an update.
var tagShape = regexp.MustCompile(`^v?(\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?)$`)

// Checker caches the upstream answer so a page render does not depend on GitHub
// being reachable, or on its rate limits.
//
// It is safe for concurrent use, and it never returns an error: a failure is
// reported as "no answer", or as the last answer when there is one.
type Checker struct {
	client   *http.Client
	endpoint string
	ttl      time.Duration
	// now is the clock; tests replace it to make the cache lifetime pass
	// instantly instead of sleeping for twenty minutes.
	now func() time.Time

	mu       sync.Mutex
	cached   Release
	cachedAt time.Time
	have     bool
}

// New returns a checker with a timeout short enough to sit inside a page
// render, and a cache lifetime long enough that a busy console asks GitHub
// about once per hour of uptime rather than once per page.
//
// A nil client means the default one, which is what main uses.
func New(client *http.Client) *Checker {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	return &Checker{
		client:   client,
		endpoint: DefaultEndpoint,
		ttl:      20 * time.Minute,
		now:      time.Now,
	}
}

// Latest returns the newest release, and whether that answer is known.
//
// The lock is held across the request: callers are page renders that share one
// cache, so a second concurrent fetch would only duplicate the same call, and
// the request is bounded by the client's timeout.
func (c *Checker) Latest(ctx context.Context) (Release, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.have && c.now().Sub(c.cachedAt) < c.ttl {
		return c.cached, true
	}

	release, ok := c.fetch(ctx)
	if !ok {
		// Keep serving the last good answer; a stale version is better than
		// losing the notice because GitHub had a bad minute.
		return c.cached, c.have
	}
	c.cached, c.cachedAt, c.have = release, c.now(), true
	return release, true
}

func (c *Checker) fetch(ctx context.Context) (Release, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint, nil)
	if err != nil {
		return Release{}, false
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "bangzi-update-check")

	resp, err := c.client.Do(req)
	if err != nil {
		return Release{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, false
	}

	var body struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return Release{}, false
	}

	match := tagShape.FindStringSubmatch(strings.TrimSpace(body.TagName))
	if match == nil {
		return Release{}, false
	}
	return Release{
		Version: match[1],
		Tag:     "v" + match[1],
		URL:     body.HTMLURL,
	}, true
}
