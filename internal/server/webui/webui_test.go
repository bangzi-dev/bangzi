package webui

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

// The tests run against a synthetic asset tree, not the embedded dist:
// CI executes the Go tests without building the frontend, so the
// committed dist contains only .gitkeep.
const testIndexHTML = `<!doctype html><html><body><div id="root"></div><script type="module" src="./assets/index-abc123.js"></script></body></html>`

const testAssetJSPath = "/assets/index-abc123.js"

var testAssetJS = []byte("console.log('bangzi');\n")

func mustHandler(t *testing.T) http.Handler {
	t.Helper()
	return handlerFor(fstest.MapFS{
		"index.html":             {Data: []byte(testIndexHTML)},
		"assets/index-abc123.js": {Data: testAssetJS},
	})
}

func do(t *testing.T, h http.Handler, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func gunzip(t *testing.T, b []byte) []byte {
	t.Helper()
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestIndexHTMLNoCacheAndGzip(t *testing.T) {
	h := mustHandler(t)
	for _, target := range []string{"/", "/monitors"} {
		rec := do(t, h, http.MethodGet, target, map[string]string{"Accept-Encoding": "gzip"})
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d", target, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s: Cache-Control = %q, want no-cache", target, got)
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Errorf("%s: Content-Encoding = %q, want gzip", target, got)
		}
		body := gunzip(t, rec.Body.Bytes())
		if !bytes.Contains(body, []byte(`id="root"`)) {
			t.Errorf("%s: decompressed body is not the index document", target)
		}
	}

	// The file server canonicalizes /index.html to / with a redirect; the
	// no-cache header must already be present on that response.
	rec := do(t, h, http.MethodGet, "/index.html", map[string]string{"Accept-Encoding": "gzip"})
	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("/index.html: status = %d, want 301", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("/index.html redirect: Cache-Control = %q, want no-cache", got)
	}
}

func TestHashedAssetImmutableAndGzip(t *testing.T) {
	h := mustHandler(t)

	rec := do(t, h, http.MethodGet, testAssetJSPath, map[string]string{"Accept-Encoding": "gzip"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control = %q, want immutable", got)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Errorf("Content-Encoding = %q, want gzip", got)
	}
	if got := rec.Header().Get("Content-Length"); got != "" {
		t.Errorf("Content-Length = %q, want unset on compressed responses", got)
	}
	if body := gunzip(t, rec.Body.Bytes()); !bytes.Equal(body, testAssetJS) {
		t.Error("decompressed body differs from the embedded asset")
	}
}

func TestAssetPassThroughWithoutGzipAccept(t *testing.T) {
	h := mustHandler(t)

	rec := do(t, h, http.MethodGet, testAssetJSPath, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("Content-Encoding = %q, want identity", got)
	}
	if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
		t.Errorf("Vary = %q, want Accept-Encoding even on identity responses", got)
	}
	if !bytes.Equal(rec.Body.Bytes(), testAssetJS) {
		t.Error("identity body differs from the embedded asset")
	}
}

func TestRangeRequestNotCompressed(t *testing.T) {
	h := mustHandler(t)

	rec := do(t, h, http.MethodGet, testAssetJSPath, map[string]string{
		"Accept-Encoding": "gzip",
		"Range":           "bytes=0-9",
	})
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("Content-Encoding = %q, want identity for ranges", got)
	}
	if rec.Body.Len() != 10 {
		t.Errorf("body length = %d, want 10", rec.Body.Len())
	}
}

func TestMissingAsset404NotCompressed(t *testing.T) {
	h := mustHandler(t)
	rec := do(t, h, http.MethodGet, "/assets/does-not-exist.js", map[string]string{"Accept-Encoding": "gzip"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("Content-Encoding = %q, want identity on 404", got)
	}
}

func TestMissingIndexServes404(t *testing.T) {
	h := handlerFor(fstest.MapFS{})
	rec := do(t, h, http.MethodGet, "/", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 when built without a frontend", rec.Code)
	}
}

func TestAcceptsGzipQualityValues(t *testing.T) {
	for value, want := range map[string]bool{
		"":                 false,
		"gzip":             true,
		"br, gzip":         true,
		"gzip;q=0.5":       true,
		"gzip; q=0.5":      true,
		"gzip;q=0":         false,
		"gzip;q=0.0":       false,
		"br;q=1, gzip;q=0": false,
		"xgzip":            false,
		"*":                false,
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if value != "" {
			req.Header.Set("Accept-Encoding", value)
		}
		if got := acceptsGzip(req); got != want {
			t.Errorf("Accept-Encoding %q: acceptsGzip = %v, want %v", value, got, want)
		}
	}
}

func TestDirectoryGetsNoImmutableHeader(t *testing.T) {
	h := mustHandler(t)
	rec := do(t, h, http.MethodGet, "/assets", map[string]string{"Accept-Encoding": "gzip"})
	if got := rec.Header().Get("Cache-Control"); got != "" {
		t.Errorf("Cache-Control = %q, want unset for directory redirects", got)
	}
}
