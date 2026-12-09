package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"context"

	"github.com/bangzi-dev/bangzi/internal/auth"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// tokenUseInterval is how often a token's last use is written. An authenticated
// request must not turn into a write, and SQLite has a single writer.
const tokenUseInterval = time.Minute

// maxTokenNameBytes bounds the label an operator gives a token.
const maxTokenNameBytes = 64

func (s *Server) handleListAPITokens(w http.ResponseWriter, r *http.Request) {
	tokens, err := s.deps.Store.ListAPITokens(r.Context())
	if err != nil {
		s.deps.Logger.Error("list api tokens", "error", err)
		writeError(w, http.StatusInternalServerError, "could not list tokens")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (s *Server) handleCreateAPIToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name      string `json:"name"`
		ExpiresAt string `json:"expiresAt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len(name) > maxTokenNameBytes {
		writeError(w, http.StatusBadRequest, "a token name is required")
		return
	}

	var expiresAt *time.Time
	if strings.TrimSpace(body.ExpiresAt) != "" {
		at, err := time.Parse(time.RFC3339, strings.TrimSpace(body.ExpiresAt))
		if err != nil {
			writeError(w, http.StatusBadRequest, "expiresAt must be an RFC 3339 timestamp")
			return
		}
		if !at.After(time.Now().UTC()) {
			writeError(w, http.StatusBadRequest, "expiresAt must be in the future")
			return
		}
		utc := at.UTC()
		expiresAt = &utc
	}

	secret, err := auth.NewToken()
	if err != nil {
		s.deps.Logger.Error("generate api token", "error", err)
		writeError(w, http.StatusInternalServerError, "could not create token")
		return
	}
	created, err := s.deps.Store.CreateAPIToken(r.Context(), name, auth.HashToken(secret), expiresAt)
	if err != nil {
		s.deps.Logger.Error("create api token", "error", err)
		writeError(w, http.StatusInternalServerError, "could not create token")
		return
	}
	// The secret is shown here and only here.
	writeJSON(w, http.StatusCreated, map[string]any{"token": secret, "apiToken": created})
}

func (s *Server) handleDeleteAPIToken(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid token id")
		return
	}
	if err := s.deps.Store.DeleteAPIToken(r.Context(), id); err != nil {
		s.deps.Logger.Error("delete api token", "error", err)
		writeError(w, http.StatusInternalServerError, "could not revoke token")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// bearerToken extracts a well-formed bearer header. Anything else is not a
// credential, and the request continues down the session path.
func bearerToken(r *http.Request) (string, bool) {
	header := r.Header.Get("Authorization")
	const prefix = "bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	token := strings.TrimSpace(header[len(prefix):])
	if token == "" {
		return "", false
	}
	return token, true
}

// bearerAuthorised reports whether the request carries a live API token.
func (s *Server) bearerAuthorised(r *http.Request) bool {
	token, ok := bearerToken(r)
	if !ok {
		return false
	}
	record, err := s.deps.Store.APITokenByHash(r.Context(), auth.HashToken(token))
	if err != nil {
		return false
	}
	now := s.clock()
	if record.ExpiresAt != nil && !record.ExpiresAt.After(now) {
		return false
	}
	s.noteTokenUse(record.ID, now)
	return true
}

// noteTokenUse records that a token was used, at most once per interval. The
// in-memory timestamp keeps a scrape or a script loop from writing every time.
func (s *Server) noteTokenUse(id int64, now time.Time) {
	s.tokenMu.Lock()
	if s.tokenUsed == nil {
		s.tokenUsed = make(map[int64]time.Time)
	}
	if last, ok := s.tokenUsed[id]; ok && now.Sub(last) < tokenUseInterval {
		s.tokenMu.Unlock()
		return
	}
	s.tokenUsed[id] = now
	s.tokenMu.Unlock()

	if err := s.deps.Store.TouchAPIToken(context.Background(), id, now); err != nil {
		s.deps.Logger.Warn("record api token use", "token", id, "error", err)
	}
}

// APITokensView is the console's view of the token list.
type APITokensView struct {
	Tokens []model.APIToken `json:"tokens"`
}
