package webui

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
)

func mustHandler(t *testing.T) http.Handler {
	t.Helper()
	h, err := Handler()
	if err != nil {
		t.Fatal(err)
	}
	return h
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

func assetJS(t *testing.T) (string, []byte) {
	t.Helper()
	assets, err := fs.Sub(dist, "dist")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := fs.ReadDir(assets, "assets")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".js") {
			data, err := fs.ReadFile(assets, path.Join("assets", e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			return "/assets/" + e.Name(), data
		}
	}
	t.Fatal("no JS asset in dist")
	return "", nil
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
	target, original := assetJS(t)

	rec := do(t, h, http.MethodGet, target, map[string]string{"Accept-Encoding": "gzip"})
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
	if body := gunzip(t, rec.Body.Bytes()); !bytes.Equal(body, original) {
		t.Error("decompressed body differs from the embedded asset")
	}
}

func TestAssetPassThroughWithoutGzipAccept(t *testing.T) {
	h := mustHandler(t)
	target, original := assetJS(t)

	rec := do(t, h, http.MethodGet, target, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("Content-Encoding = %q, want identity", got)
	}
	if !bytes.Equal(rec.Body.Bytes(), original) {
		t.Error("identity body differs from the embedded asset")
	}
}

func TestRangeRequestNotCompressed(t *testing.T) {
	h := mustHandler(t)
	target, _ := assetJS(t)

	rec := do(t, h, http.MethodGet, target, map[string]string{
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
