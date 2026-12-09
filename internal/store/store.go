// Package store is the persistence layer. It converts between the sqlc
// generated row types and the domain types in internal/model.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
)

// ErrNotFound is returned when a lookup matches no row.
var ErrNotFound = errors.New("store: not found")

// Store owns the database handle and the generated queries.
type Store struct {
	db      *sql.DB
	queries *dbgen.Queries
}

// New wraps an open database handle.
func New(handle *sql.DB) *Store {
	return &Store{db: handle, queries: dbgen.New(handle)}
}

// DB exposes the underlying handle for callers that need raw access.
func (s *Store) DB() *sql.DB { return s.db }

// Queries exposes the generated query set.
func (s *Store) Queries() *dbgen.Queries { return s.queries }

// CheckpointWAL folds the write-ahead log back into the database file. A
// pruning sweep leaves deleted pages in the log, so the file only shrinks again
// after this runs.
func (s *Store) CheckpointWAL(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return fmt.Errorf("checkpoint wal: %w", err)
	}
	return nil
}

// WithTx runs fn inside a transaction, rolling back on error.
func (s *Store) WithTx(ctx context.Context, fn func(*dbgen.Queries) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := fn(s.queries.WithTx(tx)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

func wrapNotFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func fmtTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func fmtTimePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	v := fmtTime(*t)
	return &v
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

func parseTimePtr(s *string) *time.Time {
	if s == nil || *s == "" {
		return nil
	}
	t := parseTime(*s)
	if t.IsZero() {
		return nil
	}
	return &t
}

// marshalJSONList encodes a slice for a JSON text column, never producing null.
func marshalJSONList[T any](items []T) string {
	if items == nil {
		items = []T{}
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func unmarshalJSONList[T any](raw string) []T {
	items := []T{}
	if raw == "" {
		return items
	}
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return []T{}
	}
	return items
}

// marshalJSONObject encodes an object for a JSON text column, never producing
// null so that callers always get a usable document.
func marshalJSONObject(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "{}"
	}
	if !json.Valid(raw) {
		return "{}"
	}
	return string(raw)
}

func unmarshalJSONObject(raw string) json.RawMessage {
	if raw == "" || !json.Valid([]byte(raw)) {
		return json.RawMessage("{}")
	}
	return json.RawMessage(raw)
}

func boolToInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

func intToBool(v int64) bool { return v != 0 }

func intPtr(v *int64) *int {
	if v == nil {
		return nil
	}
	out := int(*v)
	return &out
}

func intPtrToInt64(v *int) *int64 {
	if v == nil {
		return nil
	}
	out := int64(*v)
	return &out
}
