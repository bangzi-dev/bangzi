// Package db opens the SQLite database and applies migrations on start.
package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Open opens the SQLite database at path and applies all pending migrations.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	dsn := buildDSN(path)
	handle, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite tolerates a single writer only; a small pool keeps "database is
	// locked" errors away without pretending the file is a network database.
	// Idle connections beyond two only hold page cache: the workload is a
	// handful of sequential queries per check, not concurrent OLTP.
	handle.SetMaxOpenConns(4)
	handle.SetMaxIdleConns(2)

	if err := handle.PingContext(ctx); err != nil {
		handle.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	if err := migrate(ctx, handle); err != nil {
		handle.Close()
		return nil, err
	}
	return handle, nil
}

func buildDSN(path string) string {
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(10000)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "synchronous(NORMAL)")
	// The default page cache is about 2 MiB per connection; a quarter of
	// that is ample for this workload and keeps four pooled connections
	// from holding several MiB of mostly-idle cache. Memory-mapping the
	// database file is left off explicitly.
	q.Add("_pragma", "cache_size(-256)")
	q.Add("_pragma", "mmap_size(0)")
	return "file:" + filepath.ToSlash(path) + "?" + q.Encode()
}

func migrate(ctx context.Context, handle *sql.DB) error {
	fsys, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("open migrations: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, fsys)
	if err != nil {
		return fmt.Errorf("init migrations: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}
