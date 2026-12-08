package market

import "testing"

func TestIconURL(t *testing.T) {
	const jsdelivr = "https://cdn.jsdelivr.net/gh/bangzi-dev/plugins@main/registry.json"

	for _, tc := range []struct {
		name     string
		indexURL string
		icon     string
		want     string
	}{
		{
			name:     "nested package path",
			indexURL: jsdelivr,
			icon:     "packages/bark/logo.svg",
			want:     "https://cdn.jsdelivr.net/gh/bangzi-dev/plugins@main/packages/bark/logo.svg",
		},
		{
			name:     "path beside the index",
			indexURL: jsdelivr,
			icon:     "logo.svg",
			want:     "https://cdn.jsdelivr.net/gh/bangzi-dev/plugins@main/logo.svg",
		},
		{
			name:     "index at the host root",
			indexURL: "https://example.com/registry.json",
			icon:     "icons/bark.png",
			want:     "https://example.com/icons/bark.png",
		},
		{
			name:     "index without a path",
			indexURL: "https://example.com",
			icon:     "logo.svg",
			want:     "https://example.com/logo.svg",
		},
		{
			// The shape the fake registry in market_test.go produces, so the
			// browser-facing path is testable without an https exemption.
			name:     "loopback mirror",
			indexURL: "http://127.0.0.1:8080/registry.json",
			icon:     "logo.svg",
			want:     "http://127.0.0.1:8080/logo.svg",
		},
		{name: "no icon", indexURL: jsdelivr, icon: "", want: ""},
		{name: "absolute url", indexURL: jsdelivr, icon: "https://evil.example/logo.png", want: ""},
		{name: "protocol relative", indexURL: jsdelivr, icon: "//evil.example/logo.png", want: ""},
		{name: "traversal", indexURL: jsdelivr, icon: "../../etc/passwd.png", want: ""},
		{name: "encoded traversal", indexURL: jsdelivr, icon: "..%2Flogo.png", want: ""},
		{name: "not an image", indexURL: jsdelivr, icon: "packages/bark/logo.exe", want: ""},
		{name: "index without a scheme", indexURL: "cdn.example/registry.json", icon: "logo.svg", want: ""},
		{name: "index without a host", indexURL: "", icon: "logo.svg", want: ""},
		{name: "index with credentials", indexURL: "https://user:pass@example.com/registry.json", icon: "logo.svg", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := IconURL(tc.indexURL, tc.icon); got != tc.want {
				t.Errorf("IconURL(%q, %q) = %q, want %q", tc.indexURL, tc.icon, got, tc.want)
			}
		})
	}
}
