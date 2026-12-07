// Package sessionstore implements an scs session store backed by SQLite.
//
// scs ships in-memory and mock stores only, so the SQLite-backed store the
// deployment model calls for lives here.
package sessionstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Store persists scs session data in the sessions table.
type Store struct {
	db    *sql.DB
	now   func() time.Time
	clean time.Duration
}

// New builds a store over an open database handle. The janitor interval
// controls how often expired rows are swept.
func New(handle *sql.DB, janitorInterval time.Duration) *Store {
	if janitorInterval <= 0 {
		janitorInterval = 5 * time.Minute
	}
	return &Store{db: handle, now: time.Now, clean: janitorInterval}
}

// StartJanitor sweeps expired sessions until ctx is cancelled.
func (s *Store) StartJanitor(ctx context.Context) {
	ticker := time.NewTicker(s.clean)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// A sweep failure is not fatal; the next tick retries.
			_ = s.deleteExpired(ctx)
		}
	}
}

// Find returns the session data for a token if it exists and has not expired.
func (s *Store) Find(token string) ([]byte, bool, error) {
	row := s.db.QueryRow(
		`SELECT data, expiry FROM sessions WHERE token = ?`, token,
	)
	var data []byte
	var expiry float64
	if err := row.Scan(&data, &expiry); err != nil {
		if err == sql.ErrNoRows {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("find session: %w", err)
	}
	if s.now().Unix() > int64(expiry) {
		return nil, false, nil
	}
	return data, true, nil
}

// Commit writes session data for a token with the given expiry.
func (s *Store) Commit(token string, data []byte, expiry time.Time) error {
	_, err := s.db.Exec(
		`INSERT INTO sessions (token, data, expiry) VALUES (?, ?, ?)
		 ON CONFLICT (token) DO UPDATE SET data = excluded.data, expiry = excluded.expiry`,
		token, data, float64(expiry.Unix()),
	)
	if err != nil {
		return fmt.Errorf("commit session: %w", err)
	}
	return nil
}

// Delete removes a session.
func (s *Store) Delete(token string) error {
	if _, err := s.db.Exec(`DELETE FROM sessions WHERE token = ?`, token); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func (s *Store) deleteExpired(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expiry < ?`, float64(s.now().Unix()))
	if err != nil {
		return fmt.Errorf("delete expired sessions: %w", err)
	}
	return nil
}
