package server

import (
	"errors"
	"net/http"
	"sync"

	"github.com/bangzi-dev/bangzi/internal/auth"
)

const (
	// SessionUserIDKey is the session key holding the signed-in administrator.
	// It is exported so the status page renderer can tell an administrator
	// previewing an unpublished page from an anonymous visitor.
	SessionUserIDKey = "user_id"

	sessionUsernameKey = "username"
)

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type sessionResponse struct {
	Authenticated bool       `json:"authenticated"`
	User          *userBrief `json:"user,omitempty"`
	SetupRequired bool       `json:"setupRequired"`
}

type userBrief struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	count, err := s.deps.Store.CountUsers(r.Context())
	if err != nil {
		writeStoreError(w, err, "users")
		return
	}
	if count == 0 {
		writeJSON(w, http.StatusOK, sessionResponse{SetupRequired: true})
		return
	}

	userID := s.currentUserID(r.Context())
	if userID == 0 {
		writeJSON(w, http.StatusOK, sessionResponse{})
		return
	}
	user, err := s.deps.Store.GetUser(r.Context(), userID)
	if err != nil {
		// The account disappeared under a live session; treat it as logged out.
		s.deps.Sessions.Destroy(r.Context())
		writeJSON(w, http.StatusOK, sessionResponse{})
		return
	}
	writeJSON(w, http.StatusOK, sessionResponse{
		Authenticated: true,
		User:          &userBrief{ID: user.ID, Username: user.Username},
	})
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	count, err := s.deps.Store.CountUsers(r.Context())
	if err != nil {
		writeStoreError(w, err, "users")
		return
	}
	if count > 0 {
		writeError(w, http.StatusConflict, "an administrator already exists")
		return
	}

	var body credentials
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateCredentials(body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	userID, err := s.deps.Store.CreateUser(r.Context(), body.Username, hash)
	if err != nil {
		writeStoreError(w, err, "user")
		return
	}

	s.startSession(r, userID, body.Username)
	writeJSON(w, http.StatusCreated, userBrief{ID: userID, Username: body.Username})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body credentials
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	user, err := s.deps.Store.GetUserByUsername(r.Context(), body.Username)
	if err != nil {
		// Spend the same work on a missing account as on a wrong password so
		// the response time does not reveal which usernames exist.
		_, _ = auth.VerifyPassword(body.Password, dummyHash())
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	ok, err := auth.VerifyPassword(body.Password, user.PasswordHash)
	if err != nil || !ok {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}

	s.startSession(r, user.ID, user.Username)
	writeJSON(w, http.StatusOK, userBrief{ID: user.ID, Username: user.Username})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.deps.Sessions.Destroy(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(body.NewPassword) < 8 {
		writeError(w, http.StatusBadRequest, "new password must be at least 8 characters")
		return
	}

	userID := s.currentUserID(r.Context())
	user, err := s.deps.Store.GetUser(r.Context(), userID)
	if err != nil {
		writeStoreError(w, err, "user")
		return
	}
	ok, err := auth.VerifyPassword(body.CurrentPassword, user.PasswordHash)
	if err != nil || !ok {
		writeError(w, http.StatusUnauthorized, "current password is incorrect")
		return
	}

	hash, err := auth.HashPassword(body.NewPassword)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.deps.Store.UpdateUserPassword(r.Context(), userID, hash); err != nil {
		writeStoreError(w, err, "user")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// startSession issues a fresh session token so that a token captured before
// login cannot be reused after it.
func (s *Server) startSession(r *http.Request, userID int64, username string) {
	ctx := r.Context()
	if err := s.deps.Sessions.RenewToken(ctx); err != nil {
		s.deps.Logger.Error("renew session token", "error", err)
	}
	s.deps.Sessions.Put(ctx, SessionUserIDKey, userID)
	s.deps.Sessions.Put(ctx, sessionUsernameKey, username)
}

func validateCredentials(body credentials) error {
	if len(body.Username) < 3 || len(body.Username) > 64 {
		return errBadCredentials
	}
	if len(body.Password) < 8 {
		return errBadCredentials
	}
	return nil
}

// dummyHash is a valid argon2id hash of a value nobody knows; verifying
// against it costs the same as verifying a real account. It is computed
// lazily on the first login attempt for a missing account: hashing at
// package init would allocate the full argon2id working set (64 MiB) in
// every process that links this package, plugin workers included, only
// for nearly every process to throw it away unused.
var dummyHash = sync.OnceValue(mustDummyHash)

func mustDummyHash() string {
	hash, err := auth.HashPassword("bangzi-timing-equaliser")
	if err != nil {
		// Only reachable if the argon2 parameters are invalid, which is a
		// build-time constant mistake.
		panic(err)
	}
	return hash
}

var errBadCredentials = errors.New("username must be 3-64 characters and password at least 8 characters")
