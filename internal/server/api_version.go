package server

import (
	"net/http"
	"regexp"

	"github.com/bangzi-dev/bangzi/internal/settings"
	"github.com/bangzi-dev/bangzi/internal/update"
)

// versionResponse identifies the binary a deployment is running.
//
// The contract is fixed here so no client has to guess what the string means:
//
//	version is the bare form, the same one `bangzi version` prints
//	        ("bangzi 0.0.1"). It is what main links in from the tag GoReleaser
//	        stripped, so it is also what a bug report should quote.
//	tag     is the same release in the spelling an operator types ("v0.0.1"),
//	        and is absent when the build is not a release. A client that wants
//	        to show a version can print tag, falling back to version.
//	commit  and date are what tell two builds of the same version apart, and are
//	        empty outside a GoReleaser build.
type versionResponse struct {
	Version string `json:"version"`
	Tag     string `json:"tag,omitempty"`
	Commit  string `json:"commit,omitempty"`
	Date    string `json:"date,omitempty"`

	// The update notice, present only when the operator opted in and the
	// upstream answered. hasUpdate is what the console acts on; latestTag is
	// the image tag an operator would pull, and updateURL the notes.
	Latest    string `json:"latest,omitempty"`
	LatestTag string `json:"latestTag,omitempty"`
	UpdateURL string `json:"updateURL,omitempty"`
	HasUpdate bool   `json:"hasUpdate,omitempty"`
}

// releaseVersion matches the versions GoReleaser passes through ldflags: three
// dot-separated numbers with an optional pre-release or build suffix. Anything
// else is a hand-rolled build ("dev", "2026-01-02-gitabc") and has no tag.
var releaseVersion = regexp.MustCompile(`^\d+\.\d+\.\d+(?:[-+].*)?$`)

// releaseTag spells a release version the way the tag and the container images
// do. It returns "" for a build that is not a release, so "vdev" cannot happen.
func releaseTag(version string) string {
	if !releaseVersion.MatchString(version) {
		return ""
	}
	return "v" + version
}

// handleVersion answers GET /api/v1/version.
//
// It deliberately reads only the fields main linked in at startup: no git
// call, no build info lookup, no store access, so it stays answerable while the
// database is rebuilding or migrating.
func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	// A zero-value Dependencies (tests, embedders) would otherwise answer with an
	// empty string, which is the one value a client cannot do anything with.
	version := s.deps.Version
	if version == "" {
		version = "dev"
	}
	// The version changes only when the binary does, so a cached answer is
	// never stale in a harmful way -- but an operator behind a CDN would see
	// the version from before their upgrade, which is exactly the answer this
	// endpoint exists to give. Keep every cache on the path out of it.
	w.Header().Set("Cache-Control", "no-store")
	body := versionResponse{
		Version: version,
		Tag:     releaseTag(version),
		Commit:  s.deps.Commit,
		Date:    s.deps.Date,
	}
	addUpdateNotice(r, s, &body)
	writeJSON(w, http.StatusOK, body)
}

// addUpdateNotice fills the "is there a newer one" fields.
//
// Three conditions, each of which has to hold: the operator turned the check on,
// the build is a release (a source build has nothing to compare against, so it
// would nag forever), and the checker has an answer. The settings read is the
// only store access this endpoint makes -- the flag cannot be known any other
// way -- and a failure to read it is treated as "off" rather than as an error,
// because a version that cannot be reported is worse than a missing notice.
func addUpdateNotice(r *http.Request, s *Server, body *versionResponse) {
	if s.deps.Updates == nil || releaseTag(body.Version) == "" {
		return
	}
	cfg, err := settings.Load(r.Context(), s.deps.Store)
	if err != nil || !cfg.UpdateCheckEnabled {
		return
	}
	latest, ok := s.deps.Updates.Latest(r.Context())
	if !ok {
		return
	}
	body.Latest = latest.Version
	body.LatestTag = latest.Tag
	body.UpdateURL = latest.URL
	body.HasUpdate = update.HasUpdate(body.Version, latest.Version)
}
