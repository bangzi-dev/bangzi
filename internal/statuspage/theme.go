package statuspage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
)

var themeIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// ValidThemeID reports whether an id is safe to use as a directory name.
func ValidThemeID(id string) bool { return themeIDPattern.MatchString(id) }

// themeDir resolves a theme id to a directory inside base, refusing anything
// that would escape it.
func themeDir(base, id string) (string, error) {
	if !ValidThemeID(id) {
		return "", fmt.Errorf("invalid theme id %q", id)
	}
	if base == "" {
		return "", fmt.Errorf("no themes directory configured")
	}
	resolved := filepath.Join(base, id)
	rel, err := filepath.Rel(base, resolved)
	if err != nil || rel == ".." || filepath.IsAbs(rel) {
		return "", fmt.Errorf("theme path escapes the themes directory")
	}
	return resolved, nil
}

// LoadThemeCSS reads the stylesheet of a theme. An empty id yields no styles.
func LoadThemeCSS(base, id string) ([]byte, error) {
	if id == "" {
		return nil, fmt.Errorf("no theme is active")
	}
	dir, err := themeDir(base, id)
	if err != nil {
		return nil, err
	}
	css, err := os.ReadFile(filepath.Join(dir, "theme.css"))
	if err != nil {
		return nil, fmt.Errorf("read theme stylesheet: %w", err)
	}
	return css, nil
}

// LoadThemeTemplate reads a theme's status page template override. The
// template may sit at the package root or under templates/.
func LoadThemeTemplate(base, id string) (string, error) {
	dir, err := themeDir(base, id)
	if err != nil {
		return "", err
	}
	for _, candidate := range []string{
		filepath.Join(dir, "templates", "status.html"),
		filepath.Join(dir, "status.html"),
	} {
		source, err := os.ReadFile(candidate)
		if err == nil {
			return string(source), nil
		}
	}
	return "", fmt.Errorf("theme %q has no status page template", id)
}

// LoadThemeLogo returns the logo of a theme, if it ships one.
func LoadThemeLogo(base, id string) ([]byte, string, error) {
	dir, err := themeDir(base, id)
	if err != nil {
		return nil, "", err
	}
	// A theme that declares manifest.icon keeps that path; falling back to the
	// root probe when the manifest cannot be read keeps the logo route up.
	declared := ""
	if man, err := manifest.Load(dir); err == nil {
		declared = man.Icon
	}
	payload, contentType, err := manifest.IconFile(dir, declared)
	if err != nil {
		if errors.Is(err, manifest.ErrNoIcon) {
			return nil, "", fmt.Errorf("theme %q has no logo", id)
		}
		return nil, "", fmt.Errorf("theme %q logo: %w", id, err)
	}
	return payload, contentType, nil
}
