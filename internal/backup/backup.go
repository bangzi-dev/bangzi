// Package backup packs and unpacks the data directory so an installation can
// be moved or recovered with a single file.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Manifest describes an archive.
type Manifest struct {
	Version     int    `json:"version"`
	CreatedAt   string `json:"createdAt"`
	BangziVer   string `json:"bangziVersion"`
	Description string `json:"description,omitempty"`
}

// archiveVersion is the layout version written into every archive.
const archiveVersion = 1

// Limits applied when unpacking, so a hostile archive cannot fill the disk.
const (
	maxTotalBytes  = 512 << 20
	maxSingleFile  = 64 << 20
	maxEntryCount  = 100000
	databaseName   = "bangzi.db"
	manifestName   = "backup.json"
	pluginsDirName = "plugins"
	themesDirName  = "themes"
)

// Create writes a gzipped tar of the database and the installed plugins and
// themes to w.
//
// The database is snapshotted with VACUUM INTO rather than copied, because a
// live WAL file means a plain copy can miss recent writes.
func Create(ctx context.Context, db *sql.DB, dataDir, bangziVersion string, w io.Writer) error {
	// VACUUM INTO refuses to overwrite, so the snapshot goes into a fresh
	// temporary directory rather than a pre-created file.
	snapshotDir, err := os.MkdirTemp("", "bangzi-snapshot-")
	if err != nil {
		return fmt.Errorf("create snapshot directory: %w", err)
	}
	defer os.RemoveAll(snapshotDir)
	snapshotPath := filepath.Join(snapshotDir, databaseName)

	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, snapshotPath); err != nil {
		return fmt.Errorf("snapshot database: %w", err)
	}

	gz := gzip.NewWriter(w)
	archive := tar.NewWriter(gz)

	manifest := Manifest{
		Version:   archiveVersion,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		BangziVer: bangziVersion,
	}
	if err := writeJSONEntry(archive, manifestName, manifest); err != nil {
		return err
	}
	if err := writeFileEntry(archive, snapshotPath, databaseName); err != nil {
		return err
	}
	for _, dir := range []string{pluginsDirName, themesDirName} {
		if err := writeDirEntries(archive, filepath.Join(dataDir, dir), dir); err != nil {
			return err
		}
	}

	if err := archive.Close(); err != nil {
		return fmt.Errorf("close archive: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("close gzip: %w", err)
	}
	return nil
}

// Restore unpacks an archive into target, which must be empty or absent.
//
// Only the database, the manifest and the plugins and themes directories are
// accepted; anything else in the archive is rejected rather than skipped, so a
// malformed archive fails loudly.
func Restore(target string, r io.Reader) error {
	if err := os.MkdirAll(target, 0o750); err != nil {
		return fmt.Errorf("create restore target: %w", err)
	}

	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("read gzip: %w", err)
	}
	defer gz.Close()

	archive := tar.NewReader(gz)
	var total int64
	var entries int
	sawDatabase := false

	for {
		header, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}
		entries++
		if entries > maxEntryCount {
			return fmt.Errorf("archive contains more than %d entries", maxEntryCount)
		}

		name, err := safeEntryName(header.Name)
		if err != nil {
			return err
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeDir {
			return fmt.Errorf("archive entry %q has an unsupported type", header.Name)
		}
		if header.Size > maxSingleFile {
			return fmt.Errorf("archive entry %q is larger than the limit", header.Name)
		}

		destination := filepath.Join(target, filepath.FromSlash(name))
		if header.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(destination, 0o750); err != nil {
				return fmt.Errorf("create %s: %w", name, err)
			}
			continue
		}
		if !allowedEntry(name) {
			return fmt.Errorf("archive entry %q is not part of a Bangzi backup", header.Name)
		}
		if name == databaseName {
			sawDatabase = true
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0o750); err != nil {
			return fmt.Errorf("create parent of %s: %w", name, err)
		}

		file, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
		if err != nil {
			return fmt.Errorf("create %s: %w", name, err)
		}
		written, err := io.Copy(file, io.LimitReader(archive, maxSingleFile+1))
		file.Close()
		if err != nil {
			return fmt.Errorf("write %s: %w", name, err)
		}
		if written > maxSingleFile {
			return fmt.Errorf("archive entry %q exceeds the size limit", header.Name)
		}
		total += written
		if total > maxTotalBytes {
			return fmt.Errorf("archive expands beyond the %d byte limit", int64(maxTotalBytes))
		}
	}

	if !sawDatabase {
		return fmt.Errorf("archive does not contain %s", databaseName)
	}
	return nil
}

// safeEntryName normalises an archive path and rejects anything that would
// escape the restore directory.
func safeEntryName(raw string) (string, error) {
	cleaned := path.Clean("/" + strings.TrimPrefix(raw, "./"))
	cleaned = strings.TrimPrefix(cleaned, "/")
	if cleaned == "" || cleaned == "." {
		return "", fmt.Errorf("archive contains an empty path")
	}
	if strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return "", fmt.Errorf("archive entry %q escapes the restore directory", raw)
	}
	if path.IsAbs(raw) || strings.Contains(raw, `\`) {
		return "", fmt.Errorf("archive entry %q is not a relative path", raw)
	}
	return cleaned, nil
}

func allowedEntry(name string) bool {
	if name == databaseName || name == manifestName {
		return true
	}
	return strings.HasPrefix(name, pluginsDirName+"/") || strings.HasPrefix(name, themesDirName+"/")
}

func writeJSONEntry(archive *tar.Writer, name string, value any) error {
	payload, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", name, err)
	}
	header := &tar.Header{
		Name:    name,
		Mode:    0o640,
		Size:    int64(len(payload)),
		ModTime: time.Now().UTC(),
	}
	if err := archive.WriteHeader(header); err != nil {
		return fmt.Errorf("write %s header: %w", name, err)
	}
	if _, err := archive.Write(payload); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}

func writeFileEntry(archive *tar.Writer, source, name string) error {
	info, err := os.Stat(source)
	if err != nil {
		return fmt.Errorf("stat %s: %w", source, err)
	}
	file, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("open %s: %w", source, err)
	}
	defer file.Close()

	header := &tar.Header{
		Name:    name,
		Mode:    0o640,
		Size:    info.Size(),
		ModTime: info.ModTime().UTC(),
	}
	if err := archive.WriteHeader(header); err != nil {
		return fmt.Errorf("write %s header: %w", name, err)
	}
	if _, err := io.Copy(archive, file); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}

func writeDirEntries(archive *tar.Writer, root, prefix string) error {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		// A fresh installation has no plugins or themes yet.
		return nil
	}
	return filepath.Walk(root, func(current string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, current)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		name := path.Join(prefix, filepath.ToSlash(rel))
		if info.IsDir() {
			return archive.WriteHeader(&tar.Header{
				Name:     name + "/",
				Mode:     0o750,
				Typeflag: tar.TypeDir,
				ModTime:  info.ModTime().UTC(),
			})
		}
		if !info.Mode().IsRegular() {
			// Symlinks and devices have no meaning inside a plugin directory
			// and are the usual way an archive smuggles a path out of bounds.
			return fmt.Errorf("refusing to archive non-regular file %s", current)
		}
		return writeFileEntry(archive, current, name)
	})
}
