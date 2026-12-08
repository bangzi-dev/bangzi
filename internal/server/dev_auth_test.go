package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/alexedwards/scs/v2"

	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// newDevAuthServer is a server over a database that may hold one administrator,
// with or without the bypass that answers an anonymous request as that account.
func newDevAuthServer(t *testing.T, withUser, bypass bool) *Server {
	t.Helper()
	handle, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })

	st := store.New(handle)
	// Requests arrive without a session, so sessions have nowhere to be written.
	sessions := scs.New()
	sessions.Cookie.Secure = true

	var id int64
	if withUser {
		if id, err = st.CreateUser(context.Background(), "admin", "hash-not-a-real-one"); err != nil {
			t.Fatalf("create user: %v", err)
		}
	} else {
		id = 1 // an account the database does not have
	}
	if !bypass {
		id = 0
	}
	return New(Dependencies{Store: st, Sessions: sessions, DevAutoLogin: id})
}

func get(t *testing.T, s *Server, path string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	// Through Handler() so the session manager has something to load; a request
	// that never went through the middleware has no session data in its context.
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	body := map[string]any{}
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode %s: %v (%s)", path, err, rec.Body.String())
		}
	}
	return rec.Code, body
}

func TestDevAutologinAnswersAsTheDevelopmentAccount(t *testing.T) {
	s := newDevAuthServer(t, true, true)

	if code, _ := get(t, s, "/api/v1/dashboard"); code == http.StatusUnauthorized {
		t.Fatalf("dashboard stayed behind a login, got %d", code)
	}

	code, body := get(t, s, "/api/v1/auth/session")
	if code != http.StatusOK {
		t.Fatalf("session status = %d, want 200", code)
	}
	if body["authenticated"] != true {
		t.Fatalf("session = %v, want authenticated", body)
	}
	if body["setupRequired"] == true {
		t.Fatalf("session = %v, want no setup prompt", body)
	}
	user, _ := body["user"].(map[string]any)
	if user == nil || user["username"] != "admin" {
		t.Fatalf("session user = %v, want admin", body["user"])
	}
}

func TestSessionStaysRequiredWithoutDevAutologin(t *testing.T) {
	s := newDevAuthServer(t, true, false)

	if code, _ := get(t, s, "/api/v1/dashboard"); code != http.StatusUnauthorized {
		t.Fatalf("dashboard status = %d, want 401", code)
	}
	if _, body := get(t, s, "/api/v1/auth/session"); body["authenticated"] != false {
		t.Fatalf("session = %v, want anonymous", body)
	}
}

// The bypass answers as an account, so a database with none still has to reach
// the setup screen rather than pretend to be logged in. Start-up seeding is what
// keeps that combination out of practice, and this is the behaviour if the
// account goes away.
func TestDevAutologinDoesNotMaskTheSetupScreen(t *testing.T) {
	s := newDevAuthServer(t, false, true)

	_, body := get(t, s, "/api/v1/auth/session")
	if body["setupRequired"] != true {
		t.Fatalf("session = %v, want setupRequired", body)
	}
}
