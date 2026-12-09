package manifest

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// LogoExtensions lists the image extensions a plugin may use for its icon, in
// the order an undeclared icon is probed. It is the same set the unpacker
// accepts for a package-root icon, so a file that installs can be served.
var LogoExtensions = []string{".svg", ".png", ".webp", ".jpg", ".jpeg", ".gif"}

// ErrNoIcon reports that a plugin ships no icon at all, which callers turn into
// a 404 rather than a failure worth logging.
var ErrNoIcon = errors.New("plugin has no icon")

// iconPathPattern is the conservative character set an icon path may use.
var iconPathPattern = regexp.MustCompile(`^[A-Za-z0-9._@/-]+$`)

// maxIconBytes bounds one icon read. The unpacker allows a much larger single
// file, but an icon is read per request behind a session cookie, so the budget
// of a manifest is the right one here.
const maxIconBytes = MaxSizeBytes

// LogoContentType returns the media type of an image extension. The type comes
// from the extension alone so a plugin never chooses what the browser is told.
func LogoContentType(ext string) string {
	switch strings.ToLower(ext) {
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return "image/jpeg"
	}
}

// IconFile returns the icon bytes of the plugin in dir and their content type.
//
// declared is manifest.Icon, which is only trustworthy when it came through
// Validate: Sync loads manifests without validating them, so a directory an
// operator placed by hand can declare anything. The path is therefore checked
// again here. A declared icon that is missing is an error rather than a cue to
// fall back to the convention, because shipping a manifest that points at a
// file the package does not contain is a packaging bug.
func IconFile(dir, declared string) ([]byte, string, error) {
	if declared != "" {
		if err := ValidateIconPath(declared); err != nil {
			return nil, "", err
		}
		full := filepath.Join(dir, filepath.FromSlash(declared))
		if err := withinDir(dir, full); err != nil {
			return nil, "", err
		}
		return readIcon(full, declared)
	}
	// Probe the current icon.<ext> convention across every extension before the
	// legacy logo.<ext>, so a package shipping both names shows its current icon.
	for _, stem := range []string{"icon", "logo"} {
		for _, ext := range LogoExtensions {
			name := stem + ext
			payload, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				continue
			}
			if len(payload) > maxIconBytes {
				return nil, "", fmt.Errorf("icon %q is larger than %d bytes", name, maxIconBytes)
			}
			return payload, LogoContentType(ext), nil
		}
	}
	return nil, "", ErrNoIcon
}

func readIcon(full, declared string) ([]byte, string, error) {
	info, err := os.Stat(full)
	if err != nil {
		return nil, "", fmt.Errorf("declared icon %q is missing from the plugin directory", declared)
	}
	if !info.Mode().IsRegular() {
		return nil, "", fmt.Errorf("declared icon %q is not a regular file", declared)
	}
	if info.Size() > maxIconBytes {
		return nil, "", fmt.Errorf("icon %q is larger than %d bytes", declared, maxIconBytes)
	}
	payload, err := os.ReadFile(full)
	if err != nil {
		return nil, "", fmt.Errorf("read icon %q: %w", declared, err)
	}
	return payload, LogoContentType(path.Ext(declared)), nil
}

// withinDir reports whether full stays inside dir, the same way the status page
// keeps a theme id inside the themes directory.
func withinDir(dir, full string) error {
	rel, err := filepath.Rel(dir, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("icon %q is outside the plugin directory", filepath.Base(full))
	}
	return nil
}

// ValidateIconPath checks the shape of an icon path: manifest.Icon, and the
// index-relative icon of a market entry. It never touches the filesystem, so
// callers that have no local copy can reuse it.
func ValidateIconPath(icon string) error {
	if icon == "" {
		return nil
	}
	if strings.Contains(icon, `\`) {
		return errors.New(`must not contain "\"`)
	}
	if strings.Contains(icon, "://") {
		return fmt.Errorf("%q must be a file path, not a URL", icon)
	}
	if path.IsAbs(icon) {
		return fmt.Errorf("%q must be a package-relative path, not an absolute one", icon)
	}
	// A path that Clean would rewrite is refused rather than normalised, so
	// "./logo.svg" and "assets//logo.png" cannot silently disagree with the
	// file the package ships.
	if cleaned := path.Clean(icon); cleaned != icon {
		return fmt.Errorf("%q must be a clean relative path such as icon.svg or assets/icon.png", icon)
	}
	// A leading ".." is already clean, so it needs its own refusal.
	if icon == ".." || strings.HasPrefix(icon, "../") {
		return fmt.Errorf("%q must stay inside the package directory", icon)
	}
	// A fixed character set keeps percent escapes away from the path, so a value
	// like "..%2Flogo.png" cannot turn into a slash once the browser decodes it.
	if !iconPathPattern.MatchString(icon) {
		return fmt.Errorf("%q must only contain letters, digits, dots, dashes, underscores, @ and slashes", icon)
	}
	if !slices.Contains(LogoExtensions, strings.ToLower(path.Ext(icon))) {
		return fmt.Errorf("%q must end in one of %s", icon, strings.Join(LogoExtensions, ", "))
	}
	return nil
}
