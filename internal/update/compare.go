package update

import "github.com/Masterminds/semver/v3"

// HasUpdate reports whether latest is a newer release than current.
//
// It answers false for everything it cannot compare: a source build ("dev"), a
// hand-rolled version, or an upstream answer that did not parse. A false
// positive here is a permanent nag on every developer's console, so silence is
// the right default.
func HasUpdate(current, latest string) bool {
	if current == "" || latest == "" || current == "dev" {
		return false
	}
	c, err := semver.NewVersion(current)
	if err != nil {
		return false
	}
	l, err := semver.NewVersion(latest)
	if err != nil {
		return false
	}
	return l.GreaterThan(c)
}
