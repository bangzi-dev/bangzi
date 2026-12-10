package server

import "net/http"

// versionResponse identifies the binary a deployment is running. Version is the
// field that matters for a bug report; commit and date are what tell two builds
// of the same version apart, and are empty outside a GoReleaser build.
type versionResponse struct {
	Version string `json:"version"`
	Commit  string `json:"commit,omitempty"`
	Date    string `json:"date,omitempty"`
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
	writeJSON(w, http.StatusOK, versionResponse{
		Version: version,
		Commit:  s.deps.Commit,
		Date:    s.deps.Date,
	})
}
