package host

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
)

// echoListener accepts connections and echoes everything back.
func echoListener(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				io.Copy(conn, conn)
			}()
		}
	}()
	return ln
}

func testCaps(t *testing.T, network []string) *Capabilities {
	t.Helper()
	return &Capabilities{
		PluginID:   "test",
		Network:    network,
		Deadline:   time.Now().Add(10 * time.Second),
		SleepMaxMs: 1000,
	}
}

func endpointCaps(host string, port int) *Capabilities {
	return &Capabilities{
		PluginID:       "test",
		EndpointFields: &manifest.EndpointFields{Host: "host", Port: "port"},
		EndpointHost:   host,
		EndpointPort:   port,
		Deadline:       time.Now().Add(10 * time.Second),
	}
}

func TestEndpointPermissionPinsTCPHostAndPort(t *testing.T) {
	caps := endpointCaps("localhost", 587)
	if err := caps.netTargetAllowed(context.Background(), "localhost", 587); err != nil {
		t.Fatalf("configured endpoint rejected: %v", err)
	}
	if err := caps.netTargetAllowed(context.Background(), "localhost", 465); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("different port was allowed: %v", err)
	}
	if err := caps.netTargetAllowed(context.Background(), "evil.example.test", 587); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("different host was allowed: %v", err)
	}
	if _, err := caps.checkTarget("https://localhost/"); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("HTTP was allowed: %v", err)
	}
	if _, err := caps.NetUDP(context.Background(), NetUDPOptions{Host: "localhost", Port: 587, Send: ""}); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("UDP was allowed: %v", err)
	}
}

// The pinning guarantee: when a plugin names the configured hostname, the
// addresses handed to the dialer are the IPs resolved at authorization time,
// never the hostname itself (which would be resolved a second time, at dial
// time, with no check on what it then returns).
func TestEndpointAddressesArePinnedIPs(t *testing.T) {
	caps := endpointCaps("localhost", 587)
	for _, name := range []string{"localhost", "LOCALHOST", "localhost."} {
		addrs, err := caps.endpointAddresses(context.Background(), name, 587)
		if err != nil {
			t.Fatalf("%q: %v", name, err)
		}
		if len(addrs) == 0 {
			t.Fatalf("%q: no addresses", name)
		}
		for _, addr := range addrs {
			if net.ParseIP(addr) == nil {
				t.Fatalf("%q: dial address %q is not a pinned IP", name, addr)
			}
		}
	}

	// An IP literal that is one of the endpoint's addresses pins to itself.
	byIP := endpointCaps("127.0.0.1", 587)
	addrs, err := byIP.endpointAddresses(context.Background(), "127.0.0.1", 587)
	if err != nil || len(addrs) != 1 || addrs[0] != "127.0.0.1" {
		t.Fatalf("IP endpoint = %v, %v", addrs, err)
	}
	if _, err := byIP.endpointAddresses(context.Background(), "127.0.0.2", 587); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("neighbouring IP was allowed: %v", err)
	}

	// The same IPv6 address in a different textual form is the same address.
	v6 := endpointCaps("::1", 465)
	addrs, err = v6.endpointAddresses(context.Background(), "0:0:0:0:0:0:0:1", 465)
	if err != nil || len(addrs) != 1 || addrs[0] != "::1" {
		t.Fatalf("IPv6 endpoint = %v, %v", addrs, err)
	}
}

func TestEndpointNetConnectViaResolvedHostname(t *testing.T) {
	ln := echoListener(t)
	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port := 0
	fmtSscan(portStr, &port)

	caps := endpointCaps("localhost", port)
	defer caps.Close()
	handle, err := caps.NetConnect(context.Background(), NetConnectOptions{Host: "localhost", Port: port, TimeoutMs: 3000})
	if err != nil {
		t.Fatalf("NetConnect via resolved hostname: %v", err)
	}
	if _, err := caps.NetWrite(context.Background(), handle, []byte("ping"), 2000); err != nil {
		t.Fatalf("NetWrite: %v", err)
	}
	data, _, err := caps.NetRead(context.Background(), handle, 4, 2000)
	if err != nil || string(data) != "ping" {
		t.Fatalf("NetRead = %q, %v", data, err)
	}
}

func TestEndpointNetConnectRejectsWrongDestination(t *testing.T) {
	caps := endpointCaps("localhost", 587)
	defer caps.Close()
	for _, opts := range []NetConnectOptions{
		{Host: "localhost", Port: 465},
		{Host: "evil.example.test", Port: 587},
	} {
		if _, err := caps.NetConnect(context.Background(), opts); !errors.Is(err, ErrNotPermitted) {
			t.Errorf("%+v: expected ErrNotPermitted, got %v", opts, err)
		}
	}
}

func TestNetRoundTrip(t *testing.T) {
	ln := echoListener(t)
	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port := 0
	if _, err := fmtSscan(portStr, &port); err != nil {
		t.Fatalf("parse port: %v", err)
	}

	caps := testCaps(t, []string{host})
	defer caps.Close()

	handle, err := caps.NetConnect(context.Background(), NetConnectOptions{Host: host, Port: port, TimeoutMs: 2000})
	if err != nil {
		t.Fatalf("NetConnect: %v", err)
	}
	if handle == "" {
		t.Fatal("NetConnect returned an empty handle")
	}

	if n, err := caps.NetWrite(context.Background(), handle, []byte("ping"), 2000); err != nil || n != 4 {
		t.Fatalf("NetWrite = %d, %v", n, err)
	}
	data, eof, err := caps.NetRead(context.Background(), handle, 4, 2000)
	if err != nil || eof || string(data) != "ping" {
		t.Fatalf("NetRead = %q, eof=%v, err=%v", data, eof, err)
	}

	if err := caps.NetClose(handle); err != nil {
		t.Fatalf("NetClose: %v", err)
	}
	if _, _, err := caps.NetRead(context.Background(), handle, 1, 100); err == nil {
		t.Fatal("reading a closed handle must fail")
	}
}

func TestNetRejectsHostOutsideWhitelist(t *testing.T) {
	caps := testCaps(t, []string{"oapi.dingtalk.com"})
	defer caps.Close()

	_, err := caps.NetConnect(context.Background(), NetConnectOptions{Host: "evil-oapi.dingtalk.com", Port: 80})
	if !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("NetConnect to a non-whitelisted host: %v", err)
	}
	_, err = caps.NetConnect(context.Background(), NetConnectOptions{Host: "127.0.0.1", Port: 80})
	if !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("NetConnect to an unlisted address: %v", err)
	}
}

func TestNetAllowsOneConnectionPerCall(t *testing.T) {
	ln := echoListener(t)
	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port := 0
	fmtSscan(portStr, &port)

	caps := testCaps(t, []string{host})
	defer caps.Close()

	if _, err := caps.NetConnect(context.Background(), NetConnectOptions{Host: host, Port: port}); err != nil {
		t.Fatalf("first NetConnect: %v", err)
	}
	if _, err := caps.NetConnect(context.Background(), NetConnectOptions{Host: host, Port: port}); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("second NetConnect must be denied, got %v", err)
	}
}

func TestNetByteCaps(t *testing.T) {
	ln := echoListener(t)
	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port := 0
	fmtSscan(portStr, &port)

	caps := testCaps(t, []string{host})
	defer caps.Close()

	handle, err := caps.NetConnect(context.Background(), NetConnectOptions{Host: host, Port: port})
	if err != nil {
		t.Fatalf("NetConnect: %v", err)
	}

	chunk := make([]byte, 64<<10)
	written := 0
	for written < MaxSessionBytes {
		if _, err := caps.NetWrite(context.Background(), handle, chunk, 2000); err != nil {
			t.Fatalf("NetWrite at %d bytes: %v", written, err)
		}
		written += len(chunk)
	}
	if _, err := caps.NetWrite(context.Background(), handle, []byte("x"), 2000); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("writing past the cap must be denied, got %v", err)
	}

	read := 0
	for read < MaxSessionBytes {
		data, eof, err := caps.NetRead(context.Background(), handle, len(chunk), 2000)
		if err != nil {
			t.Fatalf("NetRead at %d bytes: %v", read, err)
		}
		if eof {
			t.Fatal("unexpected EOF before the cap")
		}
		read += len(data)
	}
	if _, _, err := caps.NetRead(context.Background(), handle, 1, 2000); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("reading past the cap must be denied, got %v", err)
	}
}

func TestNetCloseForcesConnectionShut(t *testing.T) {
	ln := echoListener(t)
	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port := 0
	fmtSscan(portStr, &port)

	caps := testCaps(t, []string{host})
	handle, err := caps.NetConnect(context.Background(), NetConnectOptions{Host: host, Port: port})
	if err != nil {
		t.Fatalf("NetConnect: %v", err)
	}
	caps.Close()

	if _, _, err := caps.NetRead(context.Background(), handle, 1, 100); !errors.Is(err, ErrSessionClosed) {
		t.Fatalf("read after the call ended: %v", err)
	}
	if _, err := caps.NetConnect(context.Background(), NetConnectOptions{Host: host, Port: port}); !errors.Is(err, ErrSessionClosed) {
		t.Fatalf("connect after the call ended: %v", err)
	}
}

func TestHTTPRejectsHostOutsideWhitelist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	caps := testCaps(t, []string{"oapi.dingtalk.com"})
	if _, err := caps.HTTPPost(context.Background(), srv.URL, HTTPOptions{Body: "payload"}); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("POST to a non-whitelisted host: %v", err)
	}
	if _, err := caps.HTTPGet(context.Background(), srv.URL, HTTPOptions{}); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("GET to a non-whitelisted host: %v", err)
	}
	if _, err := caps.HTTPPost(context.Background(), "file:///etc/passwd", HTTPOptions{}); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("non-http scheme: %v", err)
	}

	noNetwork := testCaps(t, nil)
	if _, err := noNetwork.HTTPGet(context.Background(), srv.URL, HTTPOptions{}); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("plugin without network permission: %v", err)
	}
}

func TestHTTPAcceptsWhitelistedHost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Seen", r.Method)
		w.Write([]byte("echo:" + string(body)))
	}))
	defer srv.Close()

	host := strings.TrimPrefix(srv.URL, "http://")
	if idx := strings.LastIndex(host, ":"); idx > 0 {
		host = host[:idx]
	}

	caps := testCaps(t, []string{host})
	resp, err := caps.HTTPPost(context.Background(), srv.URL, HTTPOptions{
		Headers: map[string]string{"Content-Type": "text/plain"},
		Body:    "hi",
	})
	if err != nil {
		t.Fatalf("HTTPPost: %v", err)
	}
	if resp.Status != 200 || resp.Body != "echo:hi" || resp.Headers["X-Seen"] != "POST" {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestSleepCap(t *testing.T) {
	caps := testCaps(t, nil)
	caps.SleepMaxMs = 50
	if err := caps.Sleep(context.Background(), 10); err != nil {
		t.Fatalf("Sleep: %v", err)
	}
	if err := caps.Sleep(context.Background(), 5000); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("sleep above the cap: %v", err)
	}
	if err := caps.Sleep(context.Background(), -1); err == nil {
		t.Fatal("negative sleep must fail")
	}
}

func TestCryptoHelpers(t *testing.T) {
	caps := testCaps(t, nil)

	hexSHA256, err := caps.SHA256("abc", "hex")
	if err != nil || hexSHA256 != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("SHA256 hex = %s, %v", hexSHA256, err)
	}
	hexSHA1, err := caps.SHA1("abc", "hex")
	if err != nil || hexSHA1 != "a9993e364706816aba3e25717850c26c9cd0d89d" {
		t.Fatalf("SHA1 hex = %s, %v", hexSHA1, err)
	}
	hexMD5, err := caps.MD5("abc", "hex")
	if err != nil || hexMD5 != "900150983cd24fb0d6963f7d28e17f72" {
		t.Fatalf("MD5 hex = %s, %v", hexMD5, err)
	}
	if got, err := caps.MD5("", "hex"); err != nil || got != "d41d8cd98f00b204e9800998ecf8427e" {
		t.Fatalf("MD5 of the empty string = %s, %v", got, err)
	}
	hexMAC, err := caps.HMACSHA256("key", "The quick brown fox jumps over the lazy dog", "hex")
	if err != nil || hexMAC != "f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8" {
		t.Fatalf("HMACSHA256 hex = %s, %v", hexMAC, err)
	}

	// Base64 is the documented default when no encoding is given.
	base64MAC, err := caps.HMACSHA256("key", "The quick brown fox jumps over the lazy dog", "")
	if err != nil {
		t.Fatalf("HMACSHA256 default: %v", err)
	}
	expectedMAC, err := caps.HMACSHA256("key", "The quick brown fox jumps over the lazy dog", "base64")
	if err != nil || base64MAC != expectedMAC {
		t.Fatalf("default encoding must be base64: %q vs %q", base64MAC, expectedMAC)
	}

	if _, err := caps.SHA256("abc", "rot13"); err == nil {
		t.Fatal("an unsupported encoding must be rejected")
	}
	if got, err := caps.Base64Encode("hello"); err != nil || got != "aGVsbG8=" {
		t.Fatalf("Base64Encode = %s, %v", got, err)
	}
	decoded, err := caps.Base64Decode("aGVsbG8=")
	if err != nil || decoded != "hello" {
		t.Fatalf("Base64Decode = %q, %v", decoded, err)
	}
	if _, err := caps.Base64Decode("!!!"); err == nil {
		t.Fatal("invalid base64 must fail")
	}
	// encodeURIComponent semantics: a space is %20 and a plus is escaped, so a
	// base64 signature survives being placed in a query string.
	if got, err := caps.URLEncode("a b&c+d"); err != nil || got != "a%20b%26c%2Bd" {
		t.Fatalf("URLEncode = %s, %v", got, err)
	}
	if got, err := caps.URLEncode("aZ0-_.!~*'()"); err != nil || got != "aZ0-_.!~*'()" {
		t.Fatalf("URLEncode must leave the unreserved set alone, got %s, %v", got, err)
	}
}

// A sandboxed plugin has no entropy of its own, so the host supplies it. The
// output contract matters: a nonce built from these bytes goes straight into a
// protocol field, so the default rendering must stay printable and free of the
// comma and colon that RFC 5802 forbids in a SCRAM nonce.
func TestRandomBytes(t *testing.T) {
	caps := testCaps(t, nil)

	for _, n := range []int{-1, 0, MaxRandomBytes + 1} {
		if _, err := caps.RandomBytes(n, "hex"); err == nil {
			t.Errorf("RandomBytes(%d) must be refused", n)
		}
	}
	if _, err := caps.RandomBytes(16, "rot13"); err == nil {
		t.Error("an unsupported encoding must be rejected")
	}

	if got, err := caps.RandomBytes(MaxRandomBytes, "base64"); err != nil {
		t.Fatalf("the cap itself must be reachable: %v", err)
	} else if raw, derr := base64.StdEncoding.DecodeString(got); derr != nil || len(raw) != MaxRandomBytes {
		t.Fatalf("RandomBytes(%d) decoded to %d bytes: %v", MaxRandomBytes, len(raw), derr)
	}

	hexOut, err := caps.RandomBytes(24, "hex")
	if err != nil {
		t.Fatalf("RandomBytes: %v", err)
	}
	if raw, herr := hex.DecodeString(hexOut); herr != nil || len(raw) != 24 {
		t.Fatalf("hex output = %q decodes to %d bytes: %v", hexOut, len(raw), herr)
	}
	// Base64 is the default, as it is for every other digest.
	if b64, err := caps.RandomBytes(24, ""); err != nil {
		t.Fatalf("RandomBytes default encoding: %v", err)
	} else if raw, derr := base64.StdEncoding.DecodeString(b64); derr != nil || len(raw) != 24 {
		t.Fatalf("base64 output = %q decodes to %d bytes: %v", b64, len(raw), derr)
	}

	const base64Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/="
	seen := make(map[string]bool, 64)
	for i := 0; i < 64; i++ {
		nonce, err := caps.RandomBytes(16, "base64")
		if err != nil {
			t.Fatalf("RandomBytes: %v", err)
		}
		if seen[nonce] {
			t.Fatal("two calls returned the same bytes")
		}
		seen[nonce] = true
		for _, r := range nonce {
			if strings.IndexByte(base64Alphabet, byte(r)) < 0 {
				t.Fatalf("nonce %q cannot be embedded in a protocol field", nonce)
			}
		}
	}
}

func fmtSscan(s string, out *int) (int, error) {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, errors.New("not a port")
		}
		n = n*10 + int(r-'0')
	}
	*out = n
	return 1, nil
}

// A plugin that closes its connection and opens another one, which is what a
// retry or a reconnect looks like, must not be refused.
func TestNetAllowsReconnectingAfterClose(t *testing.T) {
	ln := echoListener(t)
	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port := 0
	fmtSscan(portStr, &port)

	caps := testCaps(t, []string{host})
	defer caps.Close()

	for attempt := 1; attempt <= 3; attempt++ {
		handle, err := caps.NetConnect(context.Background(), NetConnectOptions{Host: host, Port: port})
		if err != nil {
			t.Fatalf("connect %d after closing the previous one: %v", attempt, err)
		}
		if err := caps.NetClose(handle); err != nil {
			t.Fatalf("close %d: %v", attempt, err)
		}
	}
}

func TestNetCapsTheTotalNumberOfConnects(t *testing.T) {
	ln := echoListener(t)
	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port := 0
	fmtSscan(portStr, &port)

	caps := testCaps(t, []string{host})
	defer caps.Close()

	for attempt := 1; attempt <= MaxConnectsPerCall; attempt++ {
		handle, err := caps.NetConnect(context.Background(), NetConnectOptions{Host: host, Port: port})
		if err != nil {
			t.Fatalf("connect %d: %v", attempt, err)
		}
		if err := caps.NetClose(handle); err != nil {
			t.Fatalf("close %d: %v", attempt, err)
		}
	}
	if _, err := caps.NetConnect(context.Background(), NetConnectOptions{Host: host, Port: port}); !errors.Is(err, ErrNotPermitted) {
		t.Fatalf("a call must not open an unbounded number of connections, got %v", err)
	}
}

// The crypto helpers take byte strings: one code unit per byte. A code unit
// above 255 used to be cut down to its low byte, so a signature or a digest
// was computed over something the plugin never passed.
func TestCryptoRejectsInputThatIsNotAByteString(t *testing.T) {
	caps := testCaps(t, []string{"allowed.test"})

	if _, err := caps.SHA256("price: 5€", "hex"); err == nil {
		t.Error("SHA256 must refuse a code unit above 255")
	}
	if _, err := caps.SHA1("price: 5€", "hex"); err == nil {
		t.Error("SHA1 must refuse a code unit above 255")
	}
	if _, err := caps.MD5("price: 5€", "hex"); err == nil {
		t.Error("MD5 must refuse a code unit above 255")
	}
	if _, err := caps.HMACSHA256("key", "price: 5€", "hex"); err == nil {
		t.Error("HMACSHA256 must refuse a code unit above 255")
	}
	if _, err := caps.HMACSHA256("k€y", "data", "hex"); err == nil {
		t.Error("HMACSHA256 must refuse a key that is not a byte string")
	}
	if _, err := caps.Base64Encode("price: 5€"); err == nil {
		t.Error("Base64Encode must refuse a code unit above 255")
	}
	if _, err := caps.URLEncode("price: 5€"); err == nil {
		t.Error("URLEncode must refuse a code unit above 255")
	}
}

// Every byte value has to survive the byte-string round trip, because that is
// what base64decode hands back to a plugin.
func TestByteStringRoundTripsEveryByte(t *testing.T) {
	caps := testCaps(t, []string{"allowed.test"})

	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	encoded := base64.StdEncoding.EncodeToString(all)
	decoded, err := caps.Base64Decode(encoded)
	if err != nil {
		t.Fatalf("Base64Decode: %v", err)
	}
	reencoded, err := caps.Base64Encode(decoded)
	if err != nil {
		t.Fatalf("Base64Encode: %v", err)
	}
	if reencoded != encoded {
		t.Fatalf("round trip changed the bytes: %s", reencoded)
	}
}

// captureHandler keeps the message exactly as the plugin sent it, which the
// text handler would otherwise escape.
type captureHandler struct{ messages []string }

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *captureHandler) Handle(_ context.Context, record slog.Record) error {
	h.messages = append(h.messages, record.Message)
	return nil
}

func (h *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func (h *captureHandler) WithGroup(string) slog.Handler { return h }

// A cut at a byte offset can land inside a rune, which would put invalid
// UTF-8 into the log.
func TestLogTruncationKeepsTheTextValidUTF8(t *testing.T) {
	handler := &captureHandler{}
	caps := testCaps(t, nil)
	caps.Logger = slog.New(handler)

	caps.Log("info", strings.Repeat("日", MaxLogMessageBytes))

	if len(handler.messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(handler.messages))
	}
	logged := handler.messages[0]
	if !utf8.ValidString(logged) {
		t.Fatal("a truncated log message must stay valid UTF-8")
	}
	if want := strings.Repeat("日", MaxLogMessageBytes/3); logged != want {
		t.Fatalf("logged %d bytes, want the %d-byte prefix", len(logged), len(want))
	}
}
