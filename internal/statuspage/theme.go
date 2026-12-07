package statuspage

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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

// LoadThemeTemplate reads a theme's status page template override.
func LoadThemeTemplate(base, id string) (string, error) {
	dir, err := themeDir(base, id)
	if err != nil {
		return "", err
	}
	source, err := os.ReadFile(filepath.Join(dir, "status.html"))
	if err != nil {
		return "", fmt.Errorf("read theme template: %w", err)
	}
	return string(source), nil
}
