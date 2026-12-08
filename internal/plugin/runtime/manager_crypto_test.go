package runtime

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/model"
)

// A primitive the host implements but the plugin cannot reach is worthless, so
// this walks the whole trip: the injected name, the ipc api constant, the
// argument decoding, and the value coming back into plugin code.
func TestHostCryptoPrimitivesReachThePlugin(t *testing.T) {
	f := newFixture(t)
	f.install(t, "crypto-check", model.PluginCheck, checkManifest("crypto-check", 5000, `{"type": "object"}`), `
module.exports = {
  check: function () {
    host.kv.set("md5", host.crypto.md5("abc", "hex"));
    host.kv.set("md5Default", host.crypto.md5("abc"));
    host.kv.set("md5Empty", host.crypto.md5("", "hex"));
    var a = host.crypto.randomBytes(16, "hex");
    var b = host.crypto.randomBytes(16, "hex");
    host.kv.set("hexLen", String(a.length));
    host.kv.set("distinct", a === b ? "same" : "distinct");
    host.kv.set("defaultLen", String(host.crypto.randomBytes(12).length));
    try { host.crypto.randomBytes(0); host.kv.set("zero", "accepted"); }
    catch (e) { host.kv.set("zero", "refused"); }
    try { host.crypto.randomBytes(100000); host.kv.set("huge", "accepted"); }
    catch (e) { host.kv.set("huge", "refused"); }
    return { ok: true, latencyMs: 1, message: "measured" };
  }
};`)

	if _, err := f.m.Check(context.Background(), "crypto-check", "127.0.0.1:9", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("Check: %v", err)
	}

	want := map[string]string{
		"md5":        "900150983cd24fb0d6963f7d28e17f72",
		"md5Empty":   "d41d8cd98f00b204e9800998ecf8427e",
		"hexLen":     "32",
		"distinct":   "distinct",
		"defaultLen": "16",
		"zero":       "refused",
		"huge":       "refused",
	}
	for key, expect := range want {
		got, err := f.st.KVGet(context.Background(), "crypto-check", key)
		if err != nil {
			t.Fatalf("KVGet %s: %v", key, err)
		}
		if got != expect {
			t.Errorf("host call result %s = %q, want %q", key, got, expect)
		}
	}

	// The default encoding is base64, and it has to describe the same digest the
	// hex form does, so a plugin can pick whichever its protocol wants.
	defaultEncoding, err := f.st.KVGet(context.Background(), "crypto-check", "md5Default")
	if err != nil {
		t.Fatalf("KVGet md5Default: %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(defaultEncoding)
	if err != nil {
		t.Fatalf("md5 default is not base64: %v", err)
	}
	if got := hex.EncodeToString(raw); got != want["md5"] {
		t.Errorf("md5 default decodes to %s, want %s", got, want["md5"])
	}
}
