package db

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOpenAppliesMigrations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	handle, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer handle.Close()

	tables := []string{
		"users", "settings", "sessions", "plugins", "plugin_configs", "plugin_kv",
		"notification_channels", "monitors", "check_results", "monitor_state",
		"incidents", "push_state", "probes",
	}
	for _, table := range tables {
		var name string
		err := handle.QueryRow(
			`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table,
		).Scan(&name)
		if err != nil {
			t.Errorf("table %s missing: %v", table, err)
		}
	}
}

func TestOpenAppliesMemoryPragmas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	handle, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer handle.Close()

	var cacheSize int64
	if err := handle.QueryRow(`PRAGMA cache_size`).Scan(&cacheSize); err != nil {
		t.Fatalf("PRAGMA cache_size: %v", err)
	}
	if cacheSize != -256 {
		t.Fatalf("cache_size = %d, want -256 (256 KiB) per connection", cacheSize)
	}

	var mmapSize int64
	if err := handle.QueryRow(`PRAGMA mmap_size`).Scan(&mmapSize); err != nil {
		t.Fatalf("PRAGMA mmap_size: %v", err)
	}
	if mmapSize != 0 {
		t.Fatalf("mmap_size = %d, want 0 (memory-mapping disabled)", mmapSize)
	}
}

func TestOpenIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	ctx := context.Background()

	first, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	first.Close()

	second, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer second.Close()
}
