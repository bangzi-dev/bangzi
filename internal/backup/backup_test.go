package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/db"
)

func seedInstallation(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	dataDir := t.TempDir()

	handle, err := db.Open(ctx, filepath.Join(dataDir, databaseName))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if _, err := handle.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES ('timezone', 'Asia/Shanghai')`); err != nil {
		t.Fatalf("seed setting: %v", err)
	}

	pluginDir := filepath.Join(dataDir, pluginsDirName, "dingtalk")
	if err := os.MkdirAll(pluginDir, 0o750); err != nil {
		t.Fatalf("create plugin dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "index.js"), []byte("module.exports={};"), 0o640); err != nil {
		t.Fatalf("write plugin entry: %v", err)
	}
	themeDir := filepath.Join(dataDir, themesDirName, "midnight")
	if err := os.MkdirAll(themeDir, 0o750); err != nil {
		t.Fatalf("create theme dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(themeDir, "theme.css"), []byte(":root{--bg:#000}"), 0o640); err != nil {
		t.Fatalf("write theme: %v", err)
	}

	// A staging directory must never end up in an archive.
	if err := os.MkdirAll(filepath.Join(dataDir, "staging"), 0o750); err != nil {
		t.Fatalf("create staging dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "staging", "junk"), []byte("x"), 0o640); err != nil {
		t.Fatalf("write staging file: %v", err)
	}

	return dataDir
}

func TestCreateAndRestoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	dataDir := seedInstallation(t)

	handle, err := db.Open(ctx, filepath.Join(dataDir, databaseName))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer handle.Close()

	var buf bytes.Buffer
	if err := Create(ctx, handle, dataDir, "test", &buf); err != nil {
		t.Fatalf("Create: %v", err)
	}

	target := filepath.Join(t.TempDir(), "restored")
	if err := Restore(target, bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	restored, err := db.Open(ctx, filepath.Join(target, databaseName))
	if err != nil {
		t.Fatalf("open restored db: %v", err)
	}
	defer restored.Close()

	var timezone string
	if err := restored.QueryRowContext(ctx,
		`SELECT value FROM settings WHERE key = 'timezone'`).Scan(&timezone); err != nil {
		t.Fatalf("read restored setting: %v", err)
	}
	if timezone != "Asia/Shanghai" {
		t.Errorf("restored timezone = %q", timezone)
	}

	if _, err := os.Stat(filepath.Join(target, pluginsDirName, "dingtalk", "index.js")); err != nil {
		t.Errorf("plugin was not restored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, themesDirName, "midnight", "theme.css")); err != nil {
		t.Errorf("theme was not restored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "staging")); !os.IsNotExist(err) {
		t.Error("staging directory must not be archived")
	}
}

func buildArchive(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	archive := tar.NewWriter(gz)
	for name, content := range entries {
		if err := archive.WriteHeader(&tar.Header{
			Name: name, Mode: 0o640, Size: int64(len(content)), Typeflag: tar.TypeReg,
		}); err != nil {
			t.Fatalf("write header: %v", err)
		}
		if _, err := archive.Write([]byte(content)); err != nil {
			t.Fatalf("write body: %v", err)
		}
	}
	archive.Close()
	gz.Close()
	return buf.Bytes()
}

func TestRestoreRejectsPathTraversal(t *testing.T) {
	archive := buildArchive(t, map[string]string{
		"../escape.txt": "pwned",
	})
	target := filepath.Join(t.TempDir(), "restored")
	if err := Restore(target, bytes.NewReader(archive)); err == nil {
		t.Fatal("expected a traversal entry to be rejected")
	}
}

func TestRestoreRejectsUnknownEntries(t *testing.T) {
	archive := buildArchive(t, map[string]string{
		databaseName: "x",
		"etc/passwd": "root:x:0:0",
	})
	target := filepath.Join(t.TempDir(), "restored")
	err := Restore(target, bytes.NewReader(archive))
	if err == nil || !strings.Contains(err.Error(), "not part of a Bangzi backup") {
		t.Fatalf("expected an unexpected-entry error, got %v", err)
	}
}

func TestRestoreRequiresDatabase(t *testing.T) {
	archive := buildArchive(t, map[string]string{manifestName: "{}"})
	target := filepath.Join(t.TempDir(), "restored")
	if err := Restore(target, bytes.NewReader(archive)); err == nil {
		t.Fatal("expected an archive without a database to be rejected")
	}
}

func TestRestoreRejectsNonRegularEntries(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	archive := tar.NewWriter(gz)
	if err := archive.WriteHeader(&tar.Header{
		Name: "plugins/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd",
	}); err != nil {
		t.Fatalf("write header: %v", err)
	}
	archive.Close()
	gz.Close()

	target := filepath.Join(t.TempDir(), "restored")
	if err := Restore(target, bytes.NewReader(buf.Bytes())); err == nil {
		t.Fatal("expected a symlink entry to be rejected")
	}
}
