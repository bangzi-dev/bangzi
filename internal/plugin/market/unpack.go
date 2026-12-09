package market

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
)

// Limits applied when unpacking an artifact.
const (
	maxUnpackedFile  = 16 << 20
	maxUnpackedTotal = 64 << 20
	maxUnpackedCount = 512
)

// allowedFiles is the set of names a plugin package may contain. Anything else
// is refused rather than skipped, so a package that ships surprises fails to
// install instead of silently dropping them.
var allowedFiles = map[string]struct{}{
	"package.json":  {},
	"manifest.json": {},
	"index.js":      {},
	"README.md":     {},
	"theme.css":     {},
	"status.html":   {},
}

// allowedPrefixes permits asset directories, which is where a theme keeps its
// logo, images and its status page template override.
var allowedPrefixes = []string{"assets/", "templates/"}

// allowedLogoExtensions permits an image at the package root, which is where a
// plugin keeps the icon the console shows. Both names are accepted: icon.<ext>
// is the current convention, logo.<ext> is the original one.
var allowedLogoExtensions = manifest.LogoExtensions

// Unpack extracts an npm tarball into target, which must not already exist.
//
// npm tarballs nest everything under a single "package" directory; it is
// stripped so the plugin directory holds manifest.json at its root.
func Unpack(tarball []byte, target string) error {
	return extract(tarball, target, true)
}

// UnpackFlat extracts an archive whose entries are already relative to the
// package root, which is how the host ships a plugin to a probe.
func UnpackFlat(tarball []byte, target string) error {
	return extract(tarball, target, false)
}

func extract(tarball []byte, target string, stripPackagePrefix bool) error {
	gz, err := gzip.NewReader(bytes.NewReader(tarball))
	if err != nil {
		return fmt.Errorf("read tarball: %w", err)
	}
	defer gz.Close()

	if err := os.MkdirAll(target, 0o750); err != nil {
		return fmt.Errorf("create %s: %w", target, err)
	}

	reader := tar.NewReader(gz)
	var total int64
	var count int

	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tarball entry: %w", err)
		}
		count++
		if count > maxUnpackedCount {
			return fmt.Errorf("tarball contains more than %d entries", maxUnpackedCount)
		}

		name, err := entryName(header.Name, stripPackagePrefix)
		if err != nil {
			return err
		}
		if name == "" {
			continue
		}
		if !allowedEntry(name) {
			return fmt.Errorf("package contains an unexpected file %q", header.Name)
		}

		destination := filepath.Join(target, filepath.FromSlash(name))
		if header.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(destination, 0o750); err != nil {
				return fmt.Errorf("create %s: %w", name, err)
			}
			continue
		}
		if header.Typeflag != tar.TypeReg {
			return fmt.Errorf("package entry %q has an unsupported type", header.Name)
		}
		if header.Size > maxUnpackedFile {
			return fmt.Errorf("package entry %q is larger than the limit", header.Name)
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0o750); err != nil {
			return fmt.Errorf("create parent of %s: %w", name, err)
		}

		file, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
		if err != nil {
			return fmt.Errorf("create %s: %w", name, err)
		}
		written, copyErr := io.Copy(file, io.LimitReader(reader, maxUnpackedFile+1))
		file.Close()
		if copyErr != nil {
			return fmt.Errorf("write %s: %w", name, copyErr)
		}
		if written > maxUnpackedFile {
			return fmt.Errorf("package entry %q exceeds the size limit", header.Name)
		}
		total += written
		if total > maxUnpackedTotal {
			return fmt.Errorf("package expands beyond the %d byte limit", int64(maxUnpackedTotal))
		}
	}
	return nil
}

// entryName normalises an archive path, rejecting anything that would escape
// the target, and optionally removes the leading "package/" that npm adds.
func entryName(raw string, stripPrefix bool) (string, error) {
	if path.IsAbs(raw) || strings.Contains(raw, `\`) {
		return "", fmt.Errorf("package entry %q is not a relative path", raw)
	}
	cleaned := path.Clean(raw)
	if cleaned == "." || cleaned == "/" {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("package entry %q escapes the package directory", raw)
	}

	if !stripPrefix {
		return cleaned, nil
	}

	parts := strings.SplitN(cleaned, "/", 2)
	if len(parts) == 1 {
		// A top-level entry outside the package directory is not part of the
		// plugin; npm metadata such as this is ignored rather than installed.
		if parts[0] == "package" {
			return "", nil
		}
		return "", fmt.Errorf("package entry %q is outside the package directory", raw)
	}
	if parts[0] != "package" {
		return "", fmt.Errorf("package entry %q is outside the package directory", raw)
	}

	rest := parts[1]
	if rest == "" || rest == "." {
		return "", nil
	}
	if strings.Contains(rest, "../") {
		return "", fmt.Errorf("package entry %q escapes the package directory", raw)
	}
	return rest, nil
}

func allowedEntry(name string) bool {
	if _, ok := allowedFiles[name]; ok {
		return true
	}
	for _, prefix := range allowedPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	if !strings.Contains(name, "/") && (strings.HasPrefix(name, "icon.") || strings.HasPrefix(name, "logo.")) {
		for _, ext := range allowedLogoExtensions {
			if strings.EqualFold(filepath.Ext(name), ext) {
				return true
			}
		}
	}
	return false
}
