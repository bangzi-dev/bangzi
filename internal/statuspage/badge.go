package statuspage

import (
	"fmt"
	"html"
	"strings"
)

// UptimeBadge renders an SVG availability badge for a monitor.
//
// The SVG is built by hand rather than templated so that a caller-supplied
// monitor name cannot inject markup.
func UptimeBadge(label string, ratio float64, known bool) []byte {
	value := "unknown"
	colour := "#8a8f98"
	if known {
		value = fmt.Sprintf("%.2f%%", ratio*100)
		switch {
		case ratio >= 0.999:
			colour = "#2f9e6b"
		case ratio >= 0.99:
			colour = "#c08a2e"
		default:
			colour = "#c2483d"
		}
	}

	label = html.EscapeString(truncate(label, 24))
	labelWidth := 8 + textWidth(label)
	valueWidth := 8 + textWidth(value)
	total := labelWidth + valueWidth

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="20" role="img" aria-label="%s: %s">`,
		total, label, value)
	fmt.Fprintf(&b, `<title>%s: %s</title>`, label, value)
	b.WriteString(`<linearGradient id="s" x2="0" y2="100%"><stop offset="0" stop-color="#bbb" stop-opacity=".1"/><stop offset="1" stop-opacity=".1"/></linearGradient>`)
	fmt.Fprintf(&b, `<clipPath id="r"><rect width="%d" height="20" rx="3"/></clipPath>`, total)
	b.WriteString(`<g clip-path="url(#r)">`)
	fmt.Fprintf(&b, `<rect width="%d" height="20" fill="#555"/>`, labelWidth)
	fmt.Fprintf(&b, `<rect x="%d" width="%d" height="20" fill="%s"/>`, labelWidth, valueWidth, colour)
	fmt.Fprintf(&b, `<rect width="%d" height="20" fill="url(#s)"/>`, total)
	b.WriteString(`</g>`)
	b.WriteString(`<g fill="#fff" text-anchor="middle" font-family="Verdana,DejaVu Sans,Geneva,sans-serif" font-size="11">`)
	fmt.Fprintf(&b, `<text x="%.1f" y="14">%s</text>`, float64(labelWidth)/2, label)
	fmt.Fprintf(&b, `<text x="%.1f" y="14">%s</text>`, float64(labelWidth)+float64(valueWidth)/2, value)
	b.WriteString(`</g></svg>`)
	return []byte(b.String())
}

// textWidth approximates the rendered width of a string in the badge font.
func textWidth(s string) int {
	return len(s) * 7
}

func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-1]) + "…"
}
