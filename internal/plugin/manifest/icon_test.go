package manifest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateAcceptsAnIcon(t *testing.T) {
	for _, icon := range []string{"icon.svg", "icon.png", "logo.svg", "logo.png", "assets/icon.webp", "assets/branding/logo.jpeg"} {
		m := notifier()
		m.Icon = icon
		if err := m.Validate(); err != nil {
			t.Errorf("icon %q: unexpected error: %v", icon, err)
		}
	}
}

func TestValidateRejectsABadIcon(t *testing.T) {
	for _, icon := range []string{
		"../logo.svg",
		"..",
		"assets/../../logo.svg",
		"/etc/logo.svg",
		"//evil.example/logo.svg",
		"./logo.svg",
		"assets//logo.svg",
		"logo.svg/",
		`assets\logo.svg`,
		"http://evil.example/logo.png",
		"https://evil.example/logo.png",
		"logo.exe",
		"logo.txt",
		"logo",
	} {
		m := notifier()
		m.Icon = icon
		err := m.Validate()
		if err == nil {
			t.Fatalf("icon %q: expected an error", icon)
		}
		if !strings.Contains(err.Error(), "icon:") {
			t.Fatalf("icon %q: error does not mention the field: %v", icon, err)
		}
	}
}

func TestValidateAllowsAnAbsentIcon(t *testing.T) {
	if err := notifier().Validate(); err != nil {
		t.Fatalf("a manifest without an icon must stay valid: %v", err)
	}
}

func TestIconFilePrefersTheDeclaredPath(t *testing.T) {
	dir := t.TempDir()
	writeIconFile(t, dir, "logo.svg", "convention")
	writeIconFile(t, dir, "assets/icon.png", "declared")

	payload, contentType, err := IconFile(dir, "assets/icon.png")
	if err != nil {
		t.Fatalf("IconFile: %v", err)
	}
	if string(payload) != "declared" {
		t.Errorf("payload = %q, want the declared file", payload)
	}
	if contentType != "image/png" {
		t.Errorf("content type = %q, want image/png", contentType)
	}
}

func TestIconFileFallsBackToTheRootIcon(t *testing.T) {
	dir := t.TempDir()
	writeIconFile(t, dir, "icon.png", "raster")

	payload, contentType, err := IconFile(dir, "")
	if err != nil {
		t.Fatalf("IconFile: %v", err)
	}
	if string(payload) != "raster" {
		t.Errorf("payload = %q, want the root icon", payload)
	}
	if contentType != "image/png" {
		t.Errorf("content type = %q, want image/png", contentType)
	}
}

func TestIconFilePrefersIconOverLegacyLogo(t *testing.T) {
	dir := t.TempDir()
	writeIconFile(t, dir, "logo.svg", "legacy")
	writeIconFile(t, dir, "icon.svg", "current")

	payload, _, err := IconFile(dir, "")
	if err != nil {
		t.Fatalf("IconFile: %v", err)
	}
	if string(payload) != "current" {
		t.Errorf("payload = %q, want icon.svg ahead of the legacy logo.svg", payload)
	}
}

func TestIconFileFallsBackToTheRootLogo(t *testing.T) {
	dir := t.TempDir()
	writeIconFile(t, dir, "logo.png", "raster")

	payload, contentType, err := IconFile(dir, "")
	if err != nil {
		t.Fatalf("IconFile: %v", err)
	}
	if string(payload) != "raster" {
		t.Errorf("payload = %q, want the root logo", payload)
	}
	if contentType != "image/png" {
		t.Errorf("content type = %q, want image/png", contentType)
	}
}

func TestIconFileProbesExtensionsInOrder(t *testing.T) {
	dir := t.TempDir()
	writeIconFile(t, dir, "logo.png", "png")
	writeIconFile(t, dir, "logo.svg", "svg")

	payload, contentType, err := IconFile(dir, "")
	if err != nil {
		t.Fatalf("IconFile: %v", err)
	}
	if string(payload) != "svg" || contentType != "image/svg+xml" {
		t.Errorf("IconFile = %q %q, want the svg, which leads the probe list", payload, contentType)
	}
}

func TestIconFileRefusesADeclaredIconThatIsMissing(t *testing.T) {
	dir := t.TempDir()
	writeIconFile(t, dir, "logo.svg", "convention")

	// A manifest that points at a file the package does not ship is a packaging
	// bug; quietly serving the conventional logo instead would hide it.
	_, _, err := IconFile(dir, "logo.png")
	if err == nil {
		t.Fatal("a missing declared icon must not fall back to the convention")
	}
	if errors.Is(err, ErrNoIcon) {
		t.Fatalf("a missing declared icon must say so, got %v", err)
	}
}

func TestIconFileReportsNoIcon(t *testing.T) {
	if _, _, err := IconFile(t.TempDir(), ""); !errors.Is(err, ErrNoIcon) {
		t.Fatalf("err = %v, want ErrNoIcon", err)
	}
}

func TestIconFileCannotEscapeTheDirectory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "plugin")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeIconFile(t, root, "secret.png", "outside")

	for _, declared := range []string{"../secret.png", "assets/../../secret.png"} {
		if _, _, err := IconFile(dir, declared); err == nil {
			t.Errorf("declared %q: a path outside the plugin directory must fail", declared)
		}
	}
}

func TestIconFileRefusesAnOversizedIcon(t *testing.T) {
	dir := t.TempDir()
	oversized := strings.Repeat("a", maxIconBytes+1)
	writeIconFile(t, dir, "logo.svg", oversized)
	if _, _, err := IconFile(dir, ""); err == nil {
		t.Error("an oversized conventional logo must be refused, not read into memory")
	}
	writeIconFile(t, dir, "big.svg", oversized)
	if _, _, err := IconFile(dir, "big.svg"); err == nil {
		t.Error("an oversized declared icon must be refused")
	}
}

func TestIconFileRefusesADeclaredPathThatIsNotAnImage(t *testing.T) {
	dir := t.TempDir()
	writeIconFile(t, dir, "notes.txt", "read me")

	if _, _, err := IconFile(dir, "notes.txt"); err == nil {
		t.Error("an icon must end in an accepted image extension")
	}
}

func TestLogoContentType(t *testing.T) {
	for ext, want := range map[string]string{
		".svg":  "image/svg+xml",
		".png":  "image/png",
		".webp": "image/webp",
		".gif":  "image/gif",
		".jpg":  "image/jpeg",
		".JPEG": "image/jpeg",
	} {
		if got := LogoContentType(ext); got != want {
			t.Errorf("LogoContentType(%q) = %q, want %q", ext, got, want)
		}
	}
}

func TestEveryLogoExtensionRoundTrips(t *testing.T) {
	dir := t.TempDir()
	for _, ext := range LogoExtensions {
		name := "logo" + ext
		writeIconFile(t, dir, name, name)
		payload, contentType, err := IconFile(dir, name)
		if err != nil {
			t.Fatalf("IconFile(%q): %v", name, err)
		}
		if string(payload) != name {
			t.Errorf("%s payload = %q", name, payload)
		}
		if !strings.HasPrefix(contentType, "image/") {
			t.Errorf("%s content type = %q", name, contentType)
		}
	}
}

func writeIconFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(full, []byte(content), 0o640); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}
