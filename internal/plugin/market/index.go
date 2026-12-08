// Package market fetches the plugin index and npm artifacts, verifies their
// integrity, and installs them into the data directory.
package market

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
)

// IndexEntry is one plugin in registry.json.
type IndexEntry struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Version        string `json:"version"`
	Description    string `json:"description"`
	Author         string `json:"author"`
	NpmPackage     string `json:"npmPackage"`
	Source         string `json:"source"`
	Kind           string `json:"kind"`
	HostAPIVersion string `json:"hostApiVersion"`
	Homepage       string `json:"homepage,omitempty"`
	// Icon is a path relative to the index file itself, such as
	// "packages/bark/logo.svg", so a mirror of the index keeps working.
	Icon string `json:"icon,omitempty"`
}

// Index is the plugin catalogue.
type Index struct {
	Version   int          `json:"version"`
	UpdatedAt string       `json:"updatedAt"`
	Plugins   []IndexEntry `json:"plugins"`
}

// IndexClient fetches the plugin catalogue.
type IndexClient struct {
	http *http.Client
	// urls are tried in order; the first that answers wins.
	urls []string
}

// NewIndexClient builds a client for one or more index URLs. Extra URLs act as
// fallbacks, which is what makes the jsDelivr mirror with a raw GitHub
// fallback work.
func NewIndexClient(httpClient *http.Client, urls ...string) *IndexClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	filtered := make([]string, 0, len(urls))
	for _, u := range urls {
		if strings.TrimSpace(u) != "" {
			filtered = append(filtered, u)
		}
	}
	return &IndexClient{http: httpClient, urls: filtered}
}

// URLs reports the addresses the client will try.
func (c *IndexClient) URLs() []string { return append([]string(nil), c.urls...) }

// Fetch downloads and parses the index.
func (c *IndexClient) Fetch(ctx context.Context) (Index, error) {
	if len(c.urls) == 0 {
		return Index{}, fmt.Errorf("no plugin index URL is configured")
	}

	var failures []string
	for _, url := range c.urls {
		index, err := c.fetchOne(ctx, url)
		if err == nil {
			return index, nil
		}
		failures = append(failures, fmt.Sprintf("%s: %v", url, err))
	}
	return Index{}, fmt.Errorf("could not load the plugin index (%s)", strings.Join(failures, "; "))
}

func (c *IndexClient) fetchOne(ctx context.Context, url string) (Index, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Index{}, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return Index{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return Index{}, fmt.Errorf("status %d", resp.StatusCode)
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxIndexBytes))
	if err != nil {
		return Index{}, err
	}

	var index Index
	if err := json.Unmarshal(payload, &index); err != nil {
		return Index{}, fmt.Errorf("parse index: %w", err)
	}
	return index, nil
}

// Find returns the entry with the given id.
func (i Index) Find(id string) (IndexEntry, bool) {
	for _, entry := range i.Plugins {
		if entry.ID == id {
			return entry, true
		}
	}
	return IndexEntry{}, false
}

// maxIndexBytes bounds how much of an index response is read.
const maxIndexBytes = 4 << 20

// IconURL resolves an index-relative icon against the origin the index was
// fetched from, and returns "" when it cannot. The caller hands the result to
// the browser, so the check is what keeps a hostile index from pointing the
// console at an arbitrary host or at a path the browser would not read as an
// image. An icon may only come from the same scheme, host and port as the index
// the operator configured, which already chooses what gets installed.
func IconURL(indexURL, icon string) string {
	// An absent icon is valid in a manifest but means there is no URL to build.
	if icon == "" {
		return ""
	}
	if err := manifest.ValidateIconPath(icon); err != nil {
		return ""
	}
	base, err := url.Parse(indexURL)
	if err != nil || base.Scheme == "" || base.Host == "" || base.User != nil {
		return ""
	}
	dir, _ := path.Split(base.Path)
	resolved := *base
	// The leading slash keeps the joined path absolute whatever the index path was.
	resolved.Path = path.Join("/", dir, icon)
	out := resolved.String()

	// Checked again as untrusted output, so no joining rule can be bypassed by
	// what url.String decides to escape.
	again, err := url.Parse(out)
	if err != nil || again.Scheme != base.Scheme || again.Host != base.Host || again.User != nil {
		return ""
	}
	return out
}
