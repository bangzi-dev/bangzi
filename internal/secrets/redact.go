package secrets

import (
	"context"
	"encoding/json"
	"log/slog"
	"sort"
	"strings"
	"sync"

	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
)

// minRedactableLength keeps short values out of the mask set: replacing a
// two-character secret would mangle unrelated log output without protecting
// anything worth protecting.
const minRedactableLength = 6

// mask replaces a redacted value in log output.
const mask = "[redacted]"

// Redactor masks known secret values in log output. A plugin that prints its
// own configuration is the most likely way a secret escapes into the log, and
// this is the cheap defence against it; a plugin that encodes a secret before
// logging still gets through, which is why the API never hands it back either.
//
// It is safe for concurrent use.
type Redactor struct {
	mu     sync.RWMutex
	values []string
}

// NewRedactor returns an empty Redactor.
func NewRedactor() *Redactor { return &Redactor{} }

// Add registers secret values to mask. Values shorter than
// minRedactableLength are ignored.
func (r *Redactor) Add(values ...string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	known := make(map[string]struct{}, len(r.values))
	for _, value := range r.values {
		known[value] = struct{}{}
	}
	added := false
	for _, value := range values {
		if len(value) < minRedactableLength {
			continue
		}
		if _, ok := known[value]; ok {
			continue
		}
		known[value] = struct{}{}
		r.values = append(r.values, value)
		added = true
	}
	if added {
		// Longest first, so a secret that contains another one is masked whole.
		sort.SliceStable(r.values, func(i, j int) bool { return len(r.values[i]) > len(r.values[j]) })
	}
}

// String masks every registered value in s.
func (r *Redactor) String(s string) string {
	if r == nil {
		return s
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, value := range r.values {
		if strings.Contains(s, value) {
			s = strings.ReplaceAll(s, value, mask)
		}
	}
	return s
}

// Handler wraps a slog handler so messages and string attributes are masked.
func (r *Redactor) Handler(inner slog.Handler) slog.Handler {
	return &redactHandler{inner: inner, redactor: r}
}

// ConfigValues returns the secret values a plugin configuration document
// carries, so a caller can register them with a Redactor.
func ConfigValues(schema, config json.RawMessage) []string {
	paths := manifest.SecretPaths(schema)
	if len(paths) == 0 || len(config) == 0 {
		return nil
	}
	doc := map[string]any{}
	if err := json.Unmarshal(config, &doc); err != nil {
		return nil
	}
	_, found := manifest.TakePaths(doc, paths)
	values := make([]string, 0, len(found))
	for _, value := range found {
		if text, ok := value.(string); ok {
			values = append(values, text)
		}
	}
	return values
}

type redactHandler struct {
	inner    slog.Handler
	redactor *Redactor
}

func (h *redactHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h *redactHandler) Handle(ctx context.Context, record slog.Record) error {
	masked := slog.NewRecord(record.Time, record.Level, h.redactor.String(record.Message), record.PC)
	record.Attrs(func(attr slog.Attr) bool {
		masked.AddAttrs(h.maskAttr(attr))
		return true
	})
	return h.inner.Handle(ctx, masked)
}

func (h *redactHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	masked := make([]slog.Attr, len(attrs))
	for i, attr := range attrs {
		masked[i] = h.maskAttr(attr)
	}
	return &redactHandler{inner: h.inner.WithAttrs(masked), redactor: h.redactor}
}

func (h *redactHandler) WithGroup(name string) slog.Handler {
	return &redactHandler{inner: h.inner.WithGroup(name), redactor: h.redactor}
}

func (h *redactHandler) maskAttr(attr slog.Attr) slog.Attr {
	switch attr.Value.Kind() {
	case slog.KindString:
		return slog.String(attr.Key, h.redactor.String(attr.Value.String()))
	case slog.KindGroup:
		group := attr.Value.Group()
		masked := make([]any, len(group))
		for i, member := range group {
			masked[i] = h.maskAttr(member)
		}
		return slog.Group(attr.Key, masked...)
	default:
		return attr
	}
}
