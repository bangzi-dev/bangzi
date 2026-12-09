// Package textutil holds the small string helpers that several subsystems
// need to agree on.
package textutil

import "unicode/utf8"

// Truncate shortens s to at most max bytes without cutting a rune in half,
// which would leave invalid UTF-8 in a log line or a stored error.
func Truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}
