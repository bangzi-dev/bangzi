package statuspage

import "regexp"

// slugPattern keeps a slug to what is safe in a path segment and in a template
// name: lowercase alphanumerics and dashes, no leading or trailing dash.
var slugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// reservedSlugs are the paths a page slug must never shadow, because the
// renderer serves them itself.
var reservedSlugs = map[string]struct{}{
	"data.json":     {},
	"theme.css":     {},
	"logo":          {},
	"badge":         {},
	"rss.xml":       {},
	"manifest.json": {},
	"api":           {},
	"new":           {},
	"edit":          {},
}

// ValidSlug reports whether a slug can be used as a page address.
func ValidSlug(slug string) bool {
	if !slugPattern.MatchString(slug) {
		return false
	}
	_, reserved := reservedSlugs[slug]
	return !reserved
}
