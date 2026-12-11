// Package webui serves the built single-page app embedded in the binary.
package webui

import (
	"compress/gzip"
	"embed"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var dist embed.FS

// Handler serves the embedded assets, falling back to index.html so that
// client-side routes survive a page reload.
func Handler() (http.Handler, error) {
	assets, err := fs.Sub(dist, "dist")
	if err != nil {
		return nil, err
	}
	return handlerFor(assets), nil
}

// handlerFor builds the serving handler over an already-rooted asset FS.
// Split out so tests can exercise it without a built frontend: CI runs
// the Go tests against the committed dist placeholder, which contains
// only .gitkeep.
func handlerFor(assets fs.FS) http.Handler {
	files := http.FileServer(http.FS(assets))
	index, err := fs.ReadFile(assets, "index.html")
	if err != nil {
		// The binary was built without a frontend; every request 404s.
		return http.NotFoundHandler()
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if info, err := fs.Stat(assets, name); err == nil {
			if !info.IsDir() {
				switch {
				case name == "index.html":
					// The entry document must never be cached heuristically:
					// it references hashed assets that stop existing after an
					// upgrade.
					w.Header().Set("Cache-Control", "no-cache")
				case strings.HasPrefix(name, "assets/"):
					// Asset file names carry a content hash, so a changed
					// build always ships new names and responses under an
					// existing name can be cached forever.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
			}
			serveCompressed(w, r, files, name)
			return
		}
		// A missing path that looks like an asset is a real 404; anything else
		// is a client-side route.
		if path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Add("Vary", "Accept-Encoding")
		if acceptsGzip(r) && r.Method == http.MethodGet {
			w.Header().Set("Content-Encoding", "gzip")
			gz := gzip.NewWriter(w)
			_, _ = gz.Write(index)
			_ = gz.Close()
			return
		}
		_, _ = w.Write(index)
	})
}

// serveCompressed serves h through a gzip filter when the request accepts
// it and the file type is worth compressing. Range and HEAD requests pass
// through untouched: byte ranges do not apply to a compressed stream.
func serveCompressed(w http.ResponseWriter, r *http.Request, h http.Handler, name string) {
	if compressible(name) {
		// Identity responses need Vary too, or a shared cache could play
		// them back to clients that asked for gzip (and vice versa).
		w.Header().Add("Vary", "Accept-Encoding")
	}
	if !compressible(name) || !acceptsGzip(r) || r.Method == http.MethodHead || r.Header.Get("Range") != "" {
		h.ServeHTTP(w, r)
		return
	}
	gw := &gzipResponseWriter{ResponseWriter: w}
	h.ServeHTTP(gw, r)
	gw.Close()
}

// compressible reports whether files of this name hold text that gzip
// meaningfully shrinks. Fonts and images are already compressed.
func compressible(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".css", ".html", ".js", ".json", ".svg", ".txt", ".xml":
		return true
	default:
		return false
	}
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		fields := strings.Split(part, ";")
		if strings.TrimSpace(fields[0]) != "gzip" {
			continue
		}
		for _, param := range fields[1:] {
			switch strings.TrimSpace(param) {
			case "q=0", "q=0.0":
				return false
			}
		}
		return true
	}
	return false
}

// gzipResponseWriter compresses a 200 response on the fly. Other statuses
// (304, 404, redirects from the file server) pass through uncompressed.
type gzipResponseWriter struct {
	http.ResponseWriter
	gz       *gzip.Writer
	wrote    bool
	disabled bool
}

func (w *gzipResponseWriter) start() {
	if w.gz != nil || w.disabled {
		return
	}
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Del("Content-Length")
	// BestSpeed: assets are compressed per request on possibly small hosts,
	// and the size difference against the default level is minor.
	w.gz, _ = gzip.NewWriterLevel(w.ResponseWriter, gzip.BestSpeed)
}

func (w *gzipResponseWriter) WriteHeader(status int) {
	w.wrote = true
	if status != http.StatusOK {
		w.disabled = true
	}
	if !w.disabled {
		w.start()
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *gzipResponseWriter) Write(p []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	if w.gz != nil {
		return w.gz.Write(p)
	}
	return w.ResponseWriter.Write(p)
}

func (w *gzipResponseWriter) Close() error {
	if w.gz == nil {
		return nil
	}
	err := w.gz.Close()
	w.gz = nil
	return err
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *gzipResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

var _ io.Closer = (*gzipResponseWriter)(nil)
