// Package market fetches the plugin index and npm artifacts, verifies their
// integrity, and installs them into the data directory.
//
// # What the integrity checks do and do not protect
//
// A plugin is JavaScript the host runs in a sandbox, so an artifact that is not
// what the catalogue said is the worst outcome here. Three checks stand in
// front of it:
//
//   - The npm registry's own SRI hash (verifyIntegrity) proves the tarball is
//     the one that registry published, so a mirror or a proxy cannot swap the
//     bytes.
//   - The index's per-entry "sha256:<hex>" (verifySHA256) proves the downloaded
//     tarball is the one the catalogue named, which is what an operator audited
//     when they read the marketplace.
//   - The manifest is re-read after unpacking and must agree with the index's
//     id, so an artifact cannot quietly claim to be another plugin.
//
// What none of that protects against is a compromised index. Whoever can write
// registry.json can name any package and any hash, and the host will faithfully
// install what it is told. Hashes pin transit and storage; only signing the
// index (not implemented) would pin the catalogue itself. Until then, an
// operator who needs that guarantee should point the index URL at a file they
// control and review the digests.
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

// SupportedIndexVersion is the newest registry.json schema this host reads.
//
// A newer index is refused outright: an older host cannot know what a field it
// has never heard of was supposed to enforce, and silently ignoring it is how a
// schema bump turns into quietly weaker checks on the machines that did not
// upgrade. Two is the schema that requires an integrity hash per entry.
const SupportedIndexVersion = 2

// integrityRequiredFrom is the index version from which every entry must pin
// its artifact. Version 1 indexes predate the field and keep working so an
// upgrade does not break the marketplace it came with.
const integrityRequiredFrom = 2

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
	// Permissions optionally declares the network hosts the manifest will ask
	// for, so the console can show them before installation. The manifest
	// remains authoritative; this is only the index publisher's claim.
	Permissions []string `json:"permissions,omitempty"`
	Homepage       string `json:"homepage,omitempty"`
	// Icon is a path relative to the index file itself, such as
	// "packages/bark/icon.png", so a mirror of the index keeps working.
	Icon string `json:"icon,omitempty"`
	// Integrity pins the packed artifact: "sha256:<hex>" over the exact tarball
	// bytes the registry serves. Optional in a version 1 index, required from
	// version 2 on. It protects against a tampered artifact in transit or at a
	// mirror; it does not protect against a compromised index, which is what a
	// signature would be for.
	Integrity string `json:"integrity,omitempty"`
	// I18n is the plugin's localized labels, kept as the bytes the index carried.
	// Nothing in the host reads it: the market page needs the table for a plugin
	// nobody has installed yet, so there is no manifest to forward it from.
	I18n json.RawMessage `json:"i18n,omitempty"`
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

// Fetch downloads and parses the index. On failure it returns an *IndexError
// carrying a per-address reason, which is what lets the UI tell a wrong index
// URL apart from a server with no network.
func (c *IndexClient) Fetch(ctx context.Context) (Index, error) {
	if len(c.urls) == 0 {
		return Index{}, &IndexError{Code: ReasonNotConfigured}
	}

	var attempts []IndexAttempt
	var details []string
	var primary error
	for _, url := range c.urls {
		index, failure := c.fetchOne(ctx, url)
		if failure == nil {
			return index, nil
		}
		attempts = append(attempts, failure.attempt(url))
		details = append(details, url+": "+failure.Error())
		if primary == nil {
			primary = failure
		}
	}

	return Index{}, &IndexError{
		Code:     attempts[0].Reason,
		Attempts: attempts,
		detail:   strings.Join(details, "; "),
		err:      primary,
	}
}

func (c *IndexClient) fetchOne(ctx context.Context, url string) (Index, *fetchError) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Index{}, &fetchError{reason: ReasonRequest, err: err}
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return Index{}, &fetchError{reason: classifyTransport(ctx, err), err: err}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return Index{}, &fetchError{reason: reasonForStatus(resp.StatusCode), status: resp.StatusCode}
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxIndexBytes))
	if err != nil {
		return Index{}, &fetchError{reason: ReasonRead, err: err}
	}

	var index Index
	if err := json.Unmarshal(payload, &index); err != nil {
		return Index{}, &fetchError{reason: ReasonParse, err: err}
	}
	if index.Version > SupportedIndexVersion {
		return Index{}, &fetchError{
			reason: ReasonUnsupported,
			err: fmt.Errorf("index version %d is newer than this host supports (%d); upgrade bangzi to read it",
				index.Version, SupportedIndexVersion),
		}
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
