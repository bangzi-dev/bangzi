package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/auth"
	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/store"
)

func newTokenTestServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	handle, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })
	st := store.New(handle)
	return New(Dependencies{Store: st}), st
}

type createdToken struct {
	Token    string `json:"token"`
	APIToken struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"apiToken"`
}

func createToken(t *testing.T, s *Server, body string) createdToken {
	t.Helper()
	rec := do(t, s.handleCreateAPIToken, http.MethodPost, "/api/v1/tokens", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create token: status %d body %s", rec.Code, rec.Body.String())
	}
	var out createdToken
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

func TestCreateAPITokenShowsTheSecretOnce(t *testing.T) {
	s, st := newTokenTestServer(t)
	created := createToken(t, s, `{"name":"deploy"}`)

	if created.Token == "" {
		t.Fatal("the creation response must carry the secret")
	}
	if created.APIToken.Name != "deploy" {
		t.Errorf("name = %q, want deploy", created.APIToken.Name)
	}

	// The database holds the hash, and the hash is what finds the token again.
	found, err := st.APITokenByHash(context.Background(), auth.HashToken(created.Token))
	if err != nil {
		t.Fatalf("APITokenByHash: %v", err)
	}
	if found.ID != created.APIToken.ID {
		t.Errorf("found token %d, want %d", found.ID, created.APIToken.ID)
	}
	if _, err := st.APITokenByHash(context.Background(), created.Token); err == nil {
		t.Error("the plaintext must not be a stored key")
	}

	rec := do(t, s.handleListAPITokens, http.MethodGet, "/api/v1/tokens", "")
	if strings.Contains(rec.Body.String(), created.Token) {
		t.Error("a listing must not echo the secret")
	}
}

func TestBearerTokenAuthenticatesWithoutASession(t *testing.T) {
	s, _ := newTokenTestServer(t)
	created := createToken(t, s, `{"name":"ci"}`)

	handler := s.authenticated(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/monitors", nil)
	req.Header.Set("Authorization", "Bearer "+created.Token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("a bearer token must authenticate: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/monitors", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no credential must stay unauthorized, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "authentication required") {
		t.Errorf("the error envelope should say what is missing: %s", rec.Body.String())
	}
}

func TestRevokedAndUnknownTokensAreRefused(t *testing.T) {
	s, _ := newTokenTestServer(t)
	created := createToken(t, s, `{"name":"old"}`)

	rec := do(t, s.handleDeleteAPIToken, http.MethodDelete, "/api/v1/tokens/1", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke: status %d body %s", rec.Code, rec.Body.String())
	}

	handler := s.authenticated(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	for _, token := range []string{created.Token, "not-a-real-token"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/monitors", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("token %q: got %d, want 401", token, rec.Code)
		}
	}
}

func TestMalformedAuthorizationFallsBackToTheSession(t *testing.T) {
	s, _ := newTokenTestServer(t)
	s.deps.DevAutoLogin = 1 // stands in for a logged-in administrator

	handler := s.authenticated(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	for _, header := range []string{"Basic abc", "Bearer", "Bearer ", "token abc"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/monitors", nil)
		req.Header.Set("Authorization", header)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("header %q: got %d, want the session to answer", header, rec.Code)
		}
	}
}

// An authenticated request must not become a write on every call.
func TestTokenUseIsWrittenAtMostOnceAMinute(t *testing.T) {
	s, st := newTokenTestServer(t)
	created := createToken(t, s, `{"name":"ci"}`)

	now := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	handler := s.authenticated(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	call := func() {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/monitors", nil)
		req.Header.Set("Authorization", "Bearer "+created.Token)
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}

	call()
	first, err := st.APITokenByHash(context.Background(), auth.HashToken(created.Token))
	if err != nil {
		t.Fatalf("APITokenByHash: %v", err)
	}
	if first.LastUsedAt == nil || !first.LastUsedAt.Equal(now) {
		t.Fatalf("the first use should be recorded, got %+v", first.LastUsedAt)
	}

	now = now.Add(30 * time.Second)
	call()
	second, err := st.APITokenByHash(context.Background(), auth.HashToken(created.Token))
	if err != nil {
		t.Fatalf("APITokenByHash: %v", err)
	}
	if !second.LastUsedAt.Equal(now.Add(-30 * time.Second)) {
		t.Errorf("a second call inside a minute must not write again, got %s", second.LastUsedAt)
	}

	now = now.Add(31 * time.Second)
	call()
	third, err := st.APITokenByHash(context.Background(), auth.HashToken(created.Token))
	if err != nil {
		t.Fatalf("APITokenByHash: %v", err)
	}
	if !third.LastUsedAt.Equal(now) {
		t.Errorf("a use after a minute should be recorded, got %s", third.LastUsedAt)
	}
}

func TestExpiredTokenIsRefused(t *testing.T) {
	s, st := newTokenTestServer(t)
	created := createToken(t, s, `{"name":"old"}`)
	// An expiry that has already passed, written straight to the row: creation
	// refuses one, and this is the state a token reaches by living long enough.
	past := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	if _, err := st.DB().ExecContext(context.Background(),
		"UPDATE api_tokens SET expires_at = ? WHERE id = ?", past, created.APIToken.ID); err != nil {
		t.Fatalf("expire token: %v", err)
	}

	handler := s.authenticated(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	req := httptest.NewRequest(http.MethodGet, "/api/v1/monitors", nil)
	req.Header.Set("Authorization", "Bearer "+created.Token)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("an expired token must be refused, got %d", rec.Code)
	}
}

func TestCreateAPITokenRejectsAnEmptyName(t *testing.T) {
	s, _ := newTokenTestServer(t)
	rec := do(t, s.handleCreateAPIToken, http.MethodPost, "/api/v1/tokens", `{"name":"  "}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestCreateAPITokenRejectsAnExpiryInThePast(t *testing.T) {
	s, _ := newTokenTestServer(t)
	past := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	rec := do(t, s.handleCreateAPIToken, http.MethodPost, "/api/v1/tokens", `{"name":"old","expiresAt":"`+past+`"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}
