package secrets

import (
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/config"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	key := make([]byte, KeySize)
	for i := range key {
		key[i] = byte(i)
	}
	return key
}

func TestCipherRoundTrip(t *testing.T) {
	c, err := NewCipher(testKey(t))
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	sealed, err := c.Encrypt("hunter2", []byte("monitor|1|password"))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if strings.Contains(sealed, "hunter2") {
		t.Fatal("ciphertext leaks the plaintext")
	}
	opened, err := c.Decrypt(sealed, []byte("monitor|1|password"))
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if opened != "hunter2" {
		t.Fatalf("Decrypt = %q, want hunter2", opened)
	}
}

func TestCipherRejectsWrongAADAndTampering(t *testing.T) {
	c, err := NewCipher(testKey(t))
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	sealed, err := c.Encrypt("hunter2", []byte("monitor|1|password"))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if _, err := c.Decrypt(sealed, []byte("channel|1|password")); err == nil {
		t.Fatal("Decrypt with a different aad: expected an error")
	}

	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	raw[len(raw)-1] ^= 0xff
	if _, err := c.Decrypt(base64.StdEncoding.EncodeToString(raw), []byte("monitor|1|password")); err == nil {
		t.Fatal("Decrypt of a tampered ciphertext: expected an error")
	}
	if _, err := c.Decrypt("not base64!", nil); err == nil {
		t.Fatal("Decrypt of garbage: expected an error")
	}
}

func TestNewCipherRejectsShortKey(t *testing.T) {
	if _, err := NewCipher(make([]byte, 16)); err == nil {
		t.Fatal("NewCipher with a 16-byte key: expected an error")
	}
}

func TestLoadKeyFromEnvironment(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir(), SecretKey: base64.StdEncoding.EncodeToString(testKey(t))}
	key, err := LoadKey(cfg)
	if err != nil {
		t.Fatalf("LoadKey: %v", err)
	}
	if string(key) != string(testKey(t)) {
		t.Fatal("LoadKey did not return the configured key")
	}
	if _, err := os.Stat(cfg.SecretKeyPath()); !os.IsNotExist(err) {
		t.Fatal("an explicit key must not create a key file")
	}
}

func TestLoadKeyAcceptsHexAndRejectsBadLength(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir(), SecretKey: hex.EncodeToString(testKey(t))}
	if _, err := LoadKey(cfg); err != nil {
		t.Fatalf("LoadKey with hex: %v", err)
	}
	cfg.SecretKey = "too-short"
	if _, err := LoadKey(cfg); err == nil {
		t.Fatal("LoadKey with a short key: expected an error")
	}
}

func TestLoadKeyCreatesAndReusesKeyFile(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir}

	first, err := LoadKey(cfg)
	if err != nil {
		t.Fatalf("LoadKey: %v", err)
	}
	if len(first) != KeySize {
		t.Fatalf("key length = %d, want %d", len(first), KeySize)
	}

	info, err := os.Stat(filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatalf("stat key file: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("key file mode = %v, want 0600", mode)
	}

	second, err := LoadKey(cfg)
	if err != nil {
		t.Fatalf("LoadKey again: %v", err)
	}
	if string(second) != string(first) {
		t.Fatal("the key file must be reused, not regenerated")
	}
}

func TestLoadKeyRejectsCorruptKeyFile(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir}
	if err := os.WriteFile(cfg.SecretKeyPath(), []byte("nonsense"), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	if _, err := LoadKey(cfg); err == nil {
		t.Fatal("LoadKey with a corrupt key file: expected an error")
	}
}
