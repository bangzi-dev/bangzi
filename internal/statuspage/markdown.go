package statuspage

import (
	"bytes"
	"html/template"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
)

var markdownRenderer = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(html.WithHardWraps()),
)

// RenderMarkdown turns operator-written markdown into HTML for a page.
//
// The result is inserted verbatim into a document served to anonymous
// visitors, so the defaults are the point: goldmark escapes raw HTML and drops
// potentially dangerous links unless it is told otherwise, and nothing here
// tells it otherwise.
func RenderMarkdown(source string) template.HTML {
	if strings.TrimSpace(source) == "" {
		return ""
	}
	var out bytes.Buffer
	if err := markdownRenderer.Convert([]byte(source), &out); err != nil {
		// A renderer that cannot parse falls back to nothing rather than to
		// half-escaped markup.
		return ""
	}
	return template.HTML(out.String())
}
