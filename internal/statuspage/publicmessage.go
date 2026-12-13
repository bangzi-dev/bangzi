package statuspage

import (
	"net"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// redactedAddress stands in for a check address in a message shown to
// status-page visitors. A single ellipsis keeps the sentence readable
// without disclosing where the monitor actually looks.
const redactedAddress = "…"

// Patterns for the shapes a check address takes inside an error message
// even when it is not spelled exactly like the configured target: a
// *url.Error prints the whole URL (query included), a dial error prints
// the resolved IP and port, and a warning may name only the host.
var (
	publicURLPattern      = regexp.MustCompile(`\b[a-zA-Z][a-zA-Z0-9+.-]*://[^\s"'<>()\[\]{}]+`)
	publicIPv4Pattern     = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b`)
	publicIPv6Pattern     = regexp.MustCompile(`\[[0-9a-fA-F:.]+\](?::\d+)?`)
	publicHostnamePattern = regexp.MustCompile(`\b(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?\.)+[a-zA-Z]{2,}(?::\d+)?\b`)
	// A spelling replacement can strand the port of an address it cut in
	// half ("192.0.2.5" out of "192.0.2.5:8080"); sweep those up last.
	publicPortPattern = regexp.MustCompile(redactedAddress + `:\d+`)
)

// publicMessage makes a check result message safe to show to the public.
//
// The stored message keeps its full detail for the operator console and
// notifications; only this public rendering is scrubbed. Scrubbing is not
// just the configured target verbatim: messages embed derived forms — the
// full URL (with query) from a *url.Error, the resolved IP:port from a
// dial error, the bare hostname in a domain-expiry warning — so the
// target's own spellings are replaced first (longest first) and the
// generic address shapes afterwards.
func publicMessage(message, target string) string {
	if message == "" {
		return message
	}
	out := message
	// URLs first: a *url.Error embeds the whole URL, query included, and
	// replacing the target prefix first would strand the path and query
	// (secrets included) where no pattern recognises them any more.
	out = publicURLPattern.ReplaceAllString(out, redactedAddress)
	for _, candidate := range targetSpellings(target) {
		out = strings.ReplaceAll(out, candidate, redactedAddress)
	}
	out = publicIPv4Pattern.ReplaceAllString(out, redactedAddress)
	out = publicIPv6Pattern.ReplaceAllString(out, redactedAddress)
	out = publicHostnamePattern.ReplaceAllString(out, redactedAddress)
	out = publicPortPattern.ReplaceAllString(out, redactedAddress)
	return out
}

// targetSpellings lists the literal forms of a check target that may
// appear in its own error messages: the target as configured, and its
// hostname alone (a URL target usually surfaces as just the host).
func targetSpellings(target string) []string {
	target = strings.TrimSpace(target)
	if len(target) < 3 {
		return nil
	}
	spellings := []string{target}
	host := targetHostname(target)
	if host != "" && host != target && len(host) >= 3 {
		spellings = append(spellings, host)
	}
	sort.Slice(spellings, func(i, j int) bool { return len(spellings[i]) > len(spellings[j]) })
	return spellings
}

// targetHostname extracts the host part of a target in any of its common
// shapes: a URL, a host:port pair, or a bare host or IP.
func targetHostname(target string) string {
	if parsed, err := url.Parse(target); err == nil && parsed.Host != "" {
		return parsed.Hostname()
	}
	if host, _, err := net.SplitHostPort(target); err == nil {
		return host
	}
	if cut := strings.Index(target, "/"); cut >= 0 {
		return target[:cut]
	}
	return target
}
