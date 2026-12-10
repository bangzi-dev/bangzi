// Package host implements the capabilities a plugin worker may ask the host to execute.
package host

import (
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/store"
	"github.com/bangzi-dev/bangzi/internal/textutil"
)

const (
	// MaxHTTPBodyBytes bounds both the request and the response body of one host.http call.
	MaxHTTPBodyBytes = 1 << 20
	// DefaultSleepMaxMs caps host.sleep when Capabilities.SleepMaxMs is zero.
	DefaultSleepMaxMs = 5000
	// MaxLogMessageBytes keeps a chatty plugin from filling the log volume.
	MaxLogMessageBytes = 8 << 10
	// MaxKVValueBytes bounds one stored KV value.
	MaxKVValueBytes = 1 << 20
	// MaxRandomBytes bounds one crypto.randomBytes call. Every protocol nonce,
	// salt or key wants far less; the cap is there so a broken plugin cannot ask
	// the host for a gigabyte.
	MaxRandomBytes = 1024
)

// ErrNotPermitted is wrapped by every denial caused by a missing permission.
var ErrNotPermitted = errors.New("host: operation not permitted")

// Capabilities is the permission envelope of exactly one plugin call and must not be shared.
type Capabilities struct {
	// PluginID is the namespace for config and KV access and never comes from plugin input.
	PluginID string
	// Network is the hostname whitelist copied from the plugin manifest.
	Network []string
	// NetAllowed is the host a check plugin may reach, taken from the monitor
	// target rather than from the manifest: a check plugin has to talk to
	// whatever the operator configured, which no manifest can enumerate.
	NetAllowed string
	// NetAllowedPort is the port of that target. Zero means the monitor target
	// carried no port, in which case only the host is pinned.
	NetAllowedPort int
	// EndpointFields authorizes TCP only to the configured host:port.
	EndpointFields *manifest.EndpointFields
	EndpointHost   string
	EndpointPort   int
	// Store backs config and KV access.
	Store *store.Store
	// HTTPClient performs host.http requests; nil means a default client.
	HTTPClient *http.Client
	// Logger receives host.log output.
	Logger *slog.Logger
	// Deadline is the overall budget of the call.
	Deadline time.Time
	// SleepMaxMs caps a single host.sleep.
	SleepMaxMs int

	mu      sync.Mutex
	session *netSession
}

// HTTPResponse is the result of a host.http request.
type HTTPResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

// HTTPOptions is the second argument of host.http.get and host.http.post.
type HTTPOptions struct {
	Headers   map[string]string `json:"headers"`
	Body      string            `json:"body"`
	TimeoutMs int               `json:"timeoutMs"`
}

// HTTPGet performs a GET against a whitelisted host.
func (c *Capabilities) HTTPGet(ctx context.Context, rawURL string, opts HTTPOptions) (HTTPResponse, error) {
	return c.do(ctx, http.MethodGet, rawURL, opts)
}

// HTTPPost performs a POST against a whitelisted host.
func (c *Capabilities) HTTPPost(ctx context.Context, rawURL string, opts HTTPOptions) (HTTPResponse, error) {
	return c.do(ctx, http.MethodPost, rawURL, opts)
}

func (c *Capabilities) do(ctx context.Context, method, rawURL string, opts HTTPOptions) (HTTPResponse, error) {
	target, err := c.checkTarget(rawURL)
	if err != nil {
		return HTTPResponse{}, err
	}
	body := opts.Body
	if len(body) > MaxHTTPBodyBytes {
		return HTTPResponse{}, fmt.Errorf("host: request body exceeds %d bytes", MaxHTTPBodyBytes)
	}

	ctx, cancel := c.withDeadline(ctx)
	defer cancel()
	if opts.TimeoutMs > 0 {
		// A per-request timeout still counts against the call budget, so it can
		// only ever shorten the deadline the host already set.
		requestCtx, requestCancel := context.WithTimeout(ctx, time.Duration(opts.TimeoutMs)*time.Millisecond)
		defer requestCancel()
		ctx = requestCtx
	}

	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), reader)
	if err != nil {
		return HTTPResponse{}, fmt.Errorf("host: build request: %w", err)
	}
	for k, v := range opts.Headers {
		if strings.ContainsAny(v, "\r\n") {
			return HTTPResponse{}, fmt.Errorf("host: header %q contains a line break", k)
		}
		req.Header.Set(k, v)
	}

	client := c.HTTPClient
	if client == nil {
		client = &http.Client{}
	}
	// A redirect is a destination the plugin never named, so it faces the same whitelist check.
	guarded := *client
	if guarded.CheckRedirect == nil {
		guarded.CheckRedirect = func(r *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("host: too many redirects")
			}
			_, err := c.checkTarget(r.URL.String())
			return err
		}
	}
	resp, err := guarded.Do(req)
	if err != nil {
		return HTTPResponse{}, fmt.Errorf("host: %s %s: %w", method, target.Redacted(), err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxHTTPBodyBytes+1))
	if err != nil {
		return HTTPResponse{}, fmt.Errorf("host: read response: %w", err)
	}
	if len(raw) > MaxHTTPBodyBytes {
		return HTTPResponse{}, fmt.Errorf("host: response body exceeds %d bytes", MaxHTTPBodyBytes)
	}
	out := HTTPResponse{Status: resp.StatusCode, Headers: make(map[string]string, len(resp.Header))}
	for k, vs := range resp.Header {
		out.Headers[k] = strings.Join(vs, ", ")
	}
	out.Body = string(raw)
	return out, nil
}

// checkTarget rejects any URL the plugin may not reach, before a connection is attempted.
func (c *Capabilities) checkTarget(rawURL string) (*url.URL, error) {
	if c.EndpointFields != nil {
		return nil, fmt.Errorf("%w: HTTP is unavailable to endpoint-scoped plugins", ErrNotPermitted)
	}
	if len(c.Network) == 0 {
		return nil, fmt.Errorf("%w: plugin has no network permission", ErrNotPermitted)
	}
	target, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("host: invalid url: %w", err)
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return nil, fmt.Errorf("%w: scheme %q is not http or https", ErrNotPermitted, target.Scheme)
	}
	if !manifest.Allowed(c.Network, target.Hostname()) {
		return nil, fmt.Errorf("%w: host %q is not in the plugin whitelist", ErrNotPermitted, target.Hostname())
	}
	return target, nil
}

// byteString converts a plugin-supplied string into the bytes the host hashes.
//
// The plugin API defines these inputs as byte strings: one UTF-16 code unit
// per byte, so protocol code can sign and hash arbitrary binary data, which is
// what makes base64decode output usable directly. A code unit above 255 has no
// byte to stand for, so it is refused rather than cut down to its low byte:
// a digest over bytes the plugin never passed is worse than an error.
func byteString(s string) ([]byte, error) {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0xFF {
			return nil, fmt.Errorf("host: input is not a byte string: code unit U+%04X is above 255", r)
		}
		out = append(out, byte(r))
	}
	return out, nil
}

// latin1String is the inverse of byteString: one code unit per byte.
func latin1String(raw []byte) string {
	runes := make([]rune, len(raw))
	for i, b := range raw {
		runes[i] = rune(b)
	}
	return string(runes)
}

// encodeDigest renders a digest in the encoding the plugin asked for, which is
// base64 unless it says hex.
func encodeDigest(sum []byte, encoding string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "", "base64":
		return base64.StdEncoding.EncodeToString(sum), nil
	case "hex":
		return hex.EncodeToString(sum), nil
	default:
		return "", fmt.Errorf("host: unsupported encoding %q", encoding)
	}
}

// HMACSHA256 returns the HMAC-SHA256 of data under key.
func (c *Capabilities) HMACSHA256(key, data, encoding string) (string, error) {
	keyBytes, err := byteString(key)
	if err != nil {
		return "", err
	}
	dataBytes, err := byteString(data)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, keyBytes)
	mac.Write(dataBytes)
	return encodeDigest(mac.Sum(nil), encoding)
}

// SHA256 returns the SHA-256 of data.
func (c *Capabilities) SHA256(data, encoding string) (string, error) {
	raw, err := byteString(data)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return encodeDigest(sum[:], encoding)
}

// SHA1 returns the SHA-1 of data. It exists only for legacy protocols such as
// MySQL native authentication.
func (c *Capabilities) SHA1(data, encoding string) (string, error) {
	raw, err := byteString(data)
	if err != nil {
		return "", err
	}
	sum := sha1.Sum(raw)
	return encodeDigest(sum[:], encoding)
}

// MD5 returns the MD5 of data, for legacy protocols such as PostgreSQL's md5
// password authentication. It is broken as a hash and must never be used to
// sign anything; it is exposed so that a plugin talks to a reviewed
// implementation instead of carrying its own.
func (c *Capabilities) MD5(data, encoding string) (string, error) {
	raw, err := byteString(data)
	if err != nil {
		return "", err
	}
	sum := md5.Sum(raw)
	return encodeDigest(sum[:], encoding)
}

// RandomBytes returns n bytes from the host's randomness source, rendered like a
// digest. A plugin sandbox has no entropy of its own, and Math.random is neither
// unpredictable nor seeded per process, so a nonce or salt assembled from it is
// not one.
func (c *Capabilities) RandomBytes(n int, encoding string) (string, error) {
	if n <= 0 || n > MaxRandomBytes {
		return "", fmt.Errorf("host: random length must be between 1 and %d bytes, got %d", MaxRandomBytes, n)
	}
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("host: random bytes: %w", err)
	}
	return encodeDigest(raw, encoding)
}

// RSAEncrypt encrypts data with an RSA public key under OAEP and renders the
// result like a digest. A monitor has to complete the handshakes its targets
// demand — MySQL's caching_sha2_password full authentication encrypts the
// password with a public key the server hands out mid-conversation — and a
// plugin that carried its own RSA implementation would carry an unaudited one.
//
// The key is whatever PEM the peer sent: PKIX ("BEGIN PUBLIC KEY") for current
// MySQL, PKCS1 ("BEGIN RSA PUBLIC KEY") for older servers, so both parse. The
// hash is named by the caller rather than defaulted to the best choice,
// because a protocol that checks SHA-1 is not a protocol that can be upgraded
// by picking something better here.
func (c *Capabilities) RSAEncrypt(keyPEM, data, hash, encoding string) (string, error) {
	digest, err := oaepHash(hash)
	if err != nil {
		return "", err
	}
	key, err := parseRSAPublicKey(keyPEM)
	if err != nil {
		return "", err
	}
	raw, err := byteString(data)
	if err != nil {
		return "", err
	}
	// The label is empty because that is what the protocols using this primitive
	// encrypt with; a non-nil label would silently produce undecryptable bytes.
	sum, err := rsa.EncryptOAEP(digest.New(), rand.Reader, key, raw, nil)
	if err != nil {
		return "", fmt.Errorf("host: rsa encrypt: %w", err)
	}
	return encodeDigest(sum, encoding)
}

// oaepHash resolves the digest name a plugin asked for, defaulting to the one
// that is safe when the caller has no protocol to satisfy.
func oaepHash(name string) (crypto.Hash, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "sha256":
		return crypto.SHA256, nil
	case "sha1":
		return crypto.SHA1, nil
	default:
		return 0, fmt.Errorf("host: unsupported rsa oaep hash %q, expected \"sha1\" or \"sha256\"", name)
	}
}

// parseRSAPublicKey reads a PEM public key in either of the two shapes a server
// may hand out.
func parseRSAPublicKey(keyPEM string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(keyPEM))
	if block == nil {
		return nil, errors.New("host: rsa public key contains no PEM block")
	}
	var parsed any
	var err error
	switch block.Type {
	case "PUBLIC KEY":
		parsed, err = x509.ParsePKIXPublicKey(block.Bytes)
	case "RSA PUBLIC KEY":
		parsed, err = x509.ParsePKCS1PublicKey(block.Bytes)
	default:
		return nil, fmt.Errorf("host: unsupported PEM type %q in rsa public key", block.Type)
	}
	if err != nil {
		return nil, fmt.Errorf("host: parse rsa public key: %w", err)
	}
	key, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("host: key is a %T, not an RSA public key", parsed)
	}
	return key, nil
}

// Base64Encode encodes the bytes of a byte string with standard base64.
func (c *Capabilities) Base64Encode(data string) (string, error) {
	raw, err := byteString(data)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

// Base64Decode decodes standard base64 into a byte string.
func (c *Capabilities) Base64Decode(data string) (string, error) {
	if len(data) > MaxHTTPBodyBytes {
		return "", fmt.Errorf("host: base64 input exceeds %d bytes", MaxHTTPBodyBytes)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", fmt.Errorf("host: base64 decode: %w", err)
	}
	return latin1String(raw), nil
}

// URLEncode percent-encodes data for use in a query string.
func (c *Capabilities) URLEncode(data string) (string, error) { return encodeURIComponent(data) }

// encodeURIComponent follows the JavaScript function of the same name, which
// is what plugin authors expect from host.crypto.urlEncode: everything except
// the unreserved set and !~*'() is percent-encoded, and a space is %20 rather
// than the + that form encoding would produce.
func encodeURIComponent(data string) (string, error) {
	const unreserved = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.!~*'()"
	raw, err := byteString(data)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, b := range raw {
		if strings.IndexByte(unreserved, b) >= 0 {
			out.WriteByte(b)
			continue
		}
		fmt.Fprintf(&out, "%%%02X", b)
	}
	return out.String(), nil
}

// ConfigGet reads one configuration value of the calling plugin. A missing key yields an empty string.
func (c *Capabilities) ConfigGet(ctx context.Context, key string) (string, error) {
	if c.Store == nil {
		return "", errors.New("host: no store configured")
	}
	v, err := c.Store.GetPluginConfig(ctx, c.PluginID, key)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("host: config get: %w", err)
	}
	return v, nil
}

// KVGet reads one KV entry of the calling plugin. A missing key yields an empty string.
func (c *Capabilities) KVGet(ctx context.Context, key string) (string, error) {
	if c.Store == nil {
		return "", errors.New("host: no store configured")
	}
	v, err := c.Store.KVGet(ctx, c.PluginID, key)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("host: kv get: %w", err)
	}
	return v, nil
}

// KVSet writes one KV entry into the calling plugin's namespace.
func (c *Capabilities) KVSet(ctx context.Context, key, value string) error {
	if c.Store == nil {
		return errors.New("host: no store configured")
	}
	if len(value) > MaxKVValueBytes {
		return fmt.Errorf("host: kv value exceeds %d bytes", MaxKVValueBytes)
	}
	if err := c.Store.KVSet(ctx, c.PluginID, key, value); err != nil {
		return fmt.Errorf("host: kv set: %w", err)
	}
	return nil
}

// KVDel removes one KV entry from the calling plugin's namespace.
func (c *Capabilities) KVDel(ctx context.Context, key string) error {
	if c.Store == nil {
		return errors.New("host: no store configured")
	}
	if err := c.Store.KVDel(ctx, c.PluginID, key); err != nil {
		return fmt.Errorf("host: kv del: %w", err)
	}
	return nil
}

// Log forwards a plugin message to the host logger.
func (c *Capabilities) Log(level, message string) {
	if c.Logger == nil {
		return
	}
	message = textutil.Truncate(message, MaxLogMessageBytes)
	attr := slog.String("plugin", c.PluginID)
	switch level {
	case "warn":
		c.Logger.Warn(message, attr)
	case "error":
		c.Logger.Error(message, attr)
	default:
		c.Logger.Info(message, attr)
	}
}

// Now returns the current host time in Unix milliseconds.
func (c *Capabilities) Now() int64 { return time.Now().UnixMilli() }

// Sleep pauses for at most SleepMaxMs and never past the call deadline.
func (c *Capabilities) Sleep(ctx context.Context, ms int) error {
	if ms < 0 {
		return errors.New("host: sleep duration must not be negative")
	}
	max := c.SleepMaxMs
	if max <= 0 {
		max = DefaultSleepMaxMs
	}
	if ms > max {
		return fmt.Errorf("%w: sleep of %dms exceeds the cap of %dms", ErrNotPermitted, ms, max)
	}
	if ms == 0 {
		return nil
	}
	ctx, cancel := c.withDeadline(ctx)
	defer cancel()

	timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("host: sleep interrupted: %w", ctx.Err())
	}
}

func (c *Capabilities) withDeadline(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.Deadline.IsZero() {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, c.Deadline)
}
