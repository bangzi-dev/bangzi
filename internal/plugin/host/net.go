package host

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
)

const (
	// MaxSessionBytes caps the total bytes a plugin may read and the total it may write over one host.net session.
	MaxSessionBytes = 1 << 20
	// MaxReadChunk bounds a single host.net.read request.
	MaxReadChunk = 64 << 10
	// DefaultNetTimeoutMs applies when a plugin omits timeoutMs.
	DefaultNetTimeoutMs = 5000
	// MaxNetTimeoutMs bounds any single network operation.
	MaxNetTimeoutMs = 30000
	// MaxConnectionsPerCall is the number of live connections one plugin call may hold.
	MaxConnectionsPerCall = 1
	// MaxConnectsPerCall bounds how many connections one call may open in
	// total, so closing and reopening cannot turn the live limit into an
	// unbounded number of dials.
	MaxConnectsPerCall = 32
)

// ErrSessionClosed is returned once a handle is closed or the call ended.
var ErrSessionClosed = errors.New("host: network session closed")

// NetConnectOptions describes a host.net.connect request.
type NetConnectOptions struct {
	Host      string `json:"host"`
	Port      int    `json:"port"`
	TimeoutMs int    `json:"timeoutMs"`
	// TLS upgrades before a single protocol byte is sent, which is what an
	// implicit-TLS service wants. A protocol that negotiates TLS in band —
	// MySQL and PostgreSQL among them — has to send its own request first and
	// then call NetStartTLS, because the host cannot know those bytes.
	TLS bool `json:"tls"`
}

// NetStartTLSOptions describes a host.net.starttls request for one handle.
type NetStartTLSOptions struct {
	// ServerName is the identity the peer certificate is checked against. It
	// defaults to the host the connection was dialled to, which is wrong exactly
	// when an operator monitors an address while the server presents a name.
	ServerName string `json:"serverName"`
	// RootPEM is a PEM bundle the chain must build to. Setting it replaces the
	// system trust store, so a private certificate authority works without
	// installing it on the machine that runs the monitor.
	RootPEM string `json:"rootPem"`
	// SkipVerify encrypts without checking the certificate, which is what a
	// server with a self-signed certificate and no distribution channel for its
	// CA leaves a monitor with. It is named to be uncomfortable in a manifest.
	SkipVerify bool `json:"skipVerify"`
	TimeoutMs  int  `json:"timeoutMs"`
}

// NetTLSInfo reports what an upgrade negotiated, so a check can say more than
// "tls: yes" when the operator is debugging a handshake.
type NetTLSInfo struct {
	Version  string `json:"version"`
	Cipher   string `json:"cipher"`
	Verified bool   `json:"verified"`
}

// NetUDPOptions describes a single-send-single-receive UDP exchange.
type NetUDPOptions struct {
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Send         string `json:"send"`
	ReadMaxBytes int    `json:"readMaxBytes"`
	TimeoutMs    int    `json:"timeoutMs"`
}

// NetUDPResult is the datagram received in answer to a NetUDP send.
type NetUDPResult struct {
	Data  string `json:"data"`
	Bytes int    `json:"bytes"`
}

// endpointAddresses resolves an endpoint-scoped destination to the IP
// addresses the dialer may use. The configured host is resolved here, at
// authorization time, and the caller dials those addresses directly: handing
// the dialer the hostname instead would resolve it a second time, and the
// second answer is under no obligation to match the first. A plugin may
// name the configured host (every resolved address is then dialable) or one
// specific resolved address, in any textual form.
func (c *Capabilities) endpointAddresses(ctx context.Context, host string, port int) ([]string, error) {
	if c.EndpointFields == nil {
		return []string{host}, nil
	}
	if c.EndpointHost == "" || c.EndpointPort < 1 || c.EndpointPort > 65535 || port != c.EndpointPort {
		return nil, fmt.Errorf("%w: destination is outside the configured endpoint", ErrNotPermitted)
	}
	resolved, err := net.DefaultResolver.LookupHost(ctx, c.EndpointHost)
	if err != nil || len(resolved) == 0 {
		if err == nil {
			err = errors.New("host resolved to no addresses")
		}
		return nil, fmt.Errorf("%w: resolve configured endpoint host %q: %w", ErrNotPermitted, c.EndpointHost, err)
	}
	if sameEndpointName(host, c.EndpointHost) {
		return resolved, nil
	}
	if ip := net.ParseIP(host); ip != nil {
		for _, addr := range resolved {
			if resolvedIP := net.ParseIP(addr); resolvedIP != nil && resolvedIP.Equal(ip) {
				return []string{addr}, nil
			}
		}
	}
	return nil, fmt.Errorf("%w: host %q is outside the configured endpoint", ErrNotPermitted, host)
}

func sameEndpointName(a, b string) bool {
	return strings.EqualFold(strings.TrimSuffix(a, "."), strings.TrimSuffix(b, "."))
}

// netTargetAllowed decides whether a plugin may open a connection.
//
// A check plugin is pinned to the monitor target: it may connect to that
// host and port, or to an address that host resolves to on that port, and to
// nothing else. Pinning the port as well matters because a plugin that could
// reach any port on the target host could probe services the operator never
// asked it to touch. Every other plugin is held to its manifest whitelist.
func (c *Capabilities) netTargetAllowed(ctx context.Context, host string, port int) error {
	if c.EndpointFields != nil {
		_, err := c.endpointAddresses(ctx, host, port)
		return err
	}
	if c.NetAllowed != "" {
		if c.NetAllowedPort != 0 && port != c.NetAllowedPort {
			return fmt.Errorf("%w: port %d is not the monitor target port %d", ErrNotPermitted, port, c.NetAllowedPort)
		}
		if strings.EqualFold(host, c.NetAllowed) {
			return nil
		}
		if addrs, err := net.DefaultResolver.LookupHost(ctx, c.NetAllowed); err == nil {
			for _, addr := range addrs {
				if strings.EqualFold(addr, host) {
					return nil
				}
			}
		}
		return fmt.Errorf("%w: host %q is not the monitor target %q", ErrNotPermitted, host, c.NetAllowed)
	}
	if len(c.Network) == 0 {
		return fmt.Errorf("%w: plugin has no network permission", ErrNotPermitted)
	}
	if !manifest.Allowed(c.Network, host) {
		return fmt.Errorf("%w: host %q is not in the plugin whitelist", ErrNotPermitted, host)
	}
	return nil
}

// trackedConn is one live socket plus the two facts about it that a later
// hostcall cannot recover from the socket itself: the name a TLS handshake
// should check the peer certificate against, and whether TLS is already
// running on it.
type trackedConn struct {
	conn   net.Conn
	host   string
	secure bool
}

type netSession struct {
	mu       sync.Mutex
	deadline time.Time
	conns    map[string]*trackedConn
	nextID   uint64
	connects int
	read     int
	written  int
	closed   bool
}

// Close force-closes every connection of the call, whether or not the plugin called close().
func (c *Capabilities) Close() {
	s := c.session
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for id, tracked := range s.conns {
		tracked.conn.Close()
		delete(s.conns, id)
	}
}

func (c *Capabilities) net() *netSession {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session == nil {
		deadline := c.Deadline
		if deadline.IsZero() {
			deadline = time.Now().Add(MaxNetTimeoutMs * time.Millisecond)
		}
		c.session = &netSession{deadline: deadline, conns: map[string]*trackedConn{}}
	}
	return c.session
}

// NetConnect opens one TCP connection and returns its handle id; the socket stays on the host.
func (c *Capabilities) NetConnect(ctx context.Context, opts NetConnectOptions) (string, error) {
	addrHosts := []string{opts.Host}
	if c.EndpointFields != nil {
		// Dial the addresses resolved during authorization, never the
		// hostname itself: see endpointAddresses.
		var err error
		addrHosts, err = c.endpointAddresses(ctx, opts.Host, opts.Port)
		if err != nil {
			return "", err
		}
	} else if err := c.netTargetAllowed(ctx, opts.Host, opts.Port); err != nil {
		return "", err
	}
	if opts.Port <= 0 || opts.Port > 65535 {
		return "", fmt.Errorf("host: invalid port %d", opts.Port)
	}

	s := c.net()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", ErrSessionClosed
	}
	if len(s.conns) >= MaxConnectionsPerCall {
		return "", fmt.Errorf("%w: only %d connection per call is allowed", ErrNotPermitted, MaxConnectionsPerCall)
	}
	if s.connects >= MaxConnectsPerCall {
		return "", fmt.Errorf("%w: only %d connections per call are allowed", ErrNotPermitted, MaxConnectsPerCall)
	}

	timeout := opts.timeout()
	deadline := s.deadline
	if d := time.Now().Add(timeout); d.Before(deadline) {
		deadline = d
	}
	dialCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	// An endpoint host may resolve to several addresses (A and AAAA); try
	// each pinned address until one completes the connection, TLS included.
	var d net.Dialer
	var lastAddr string
	var lastErr error
	for _, addrHost := range addrHosts {
		addr := net.JoinHostPort(addrHost, fmt.Sprint(opts.Port))
		lastAddr = addr
		conn, err := d.DialContext(dialCtx, "tcp", addr)
		if err != nil {
			lastErr = err
			continue
		}
		tracked := &trackedConn{conn: conn, host: opts.Host}
		if opts.TLS {
			// Implicit TLS: the handshake happens before the plugin touches the
			// socket, which is right for a service that speaks TLS from the first
			// byte. A protocol that negotiates TLS in band cannot be served from
			// here, because the host does not know those request bytes; it calls
			// NetStartTLS after writing them instead. The ServerName is the
			// name the plugin dialled, not the pinned IP.
			tlsConn := tls.Client(conn, &tls.Config{ServerName: opts.Host, MinVersion: tls.VersionTLS12})
			if err := tlsConn.HandshakeContext(dialCtx); err != nil {
				conn.Close()
				lastErr = fmt.Errorf("tls handshake with %s: %w", addr, err)
				continue
			}
			tracked.conn = tlsConn
			tracked.secure = true
		}
		if err := tracked.conn.SetDeadline(s.deadline); err != nil {
			tracked.conn.Close()
			lastErr = fmt.Errorf("set deadline: %w", err)
			continue
		}

		s.connects++
		s.nextID++
		id := fmt.Sprintf("h%d", s.nextID)
		s.conns[id] = tracked
		return id, nil
	}
	return "", fmt.Errorf("host: connect %s: %w", lastAddr, lastErr)
}

// NetRead reads at most n bytes from a handle. eof reports a clean end of stream, in which case data is empty.
func (c *Capabilities) NetRead(ctx context.Context, handle string, n, timeoutMs int) (data []byte, eof bool, err error) {
	s := c.net()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, false, ErrSessionClosed
	}
	tracked, ok := s.conns[handle]
	remaining := MaxSessionBytes - s.read
	s.mu.Unlock()
	if !ok {
		return nil, false, fmt.Errorf("host: unknown network handle %q", handle)
	}
	if n <= 0 {
		return nil, false, errors.New("host: read length must be positive")
	}
	if n > MaxReadChunk {
		n = MaxReadChunk
	}
	if remaining <= 0 {
		return nil, false, fmt.Errorf("%w: read budget of %d bytes is exhausted", ErrNotPermitted, MaxSessionBytes)
	}
	if n > remaining {
		n = remaining
	}

	if err := c.applyDeadline(tracked.conn, s, timeoutMs); err != nil {
		return nil, false, err
	}
	buf := make([]byte, n)
	got, err := tracked.conn.Read(buf)
	if got > 0 {
		s.mu.Lock()
		s.read += got
		s.mu.Unlock()
		return buf[:got], false, nil
	}
	if err == nil {
		return nil, false, nil
	}
	if isEOF(err) {
		return nil, true, nil
	}
	if ctx.Err() != nil {
		return nil, false, fmt.Errorf("host: read: %w", ctx.Err())
	}
	return nil, false, fmt.Errorf("host: read: %w", err)
}

// NetWrite writes data to a handle and returns the number of bytes written.
func (c *Capabilities) NetWrite(ctx context.Context, handle string, data []byte, timeoutMs int) (int, error) {
	s := c.net()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0, ErrSessionClosed
	}
	tracked, ok := s.conns[handle]
	remaining := MaxSessionBytes - s.written
	s.mu.Unlock()
	if !ok {
		return 0, fmt.Errorf("host: unknown network handle %q", handle)
	}
	if len(data) > remaining {
		return 0, fmt.Errorf("%w: write budget of %d bytes is exceeded", ErrNotPermitted, MaxSessionBytes)
	}

	if err := c.applyDeadline(tracked.conn, s, timeoutMs); err != nil {
		return 0, err
	}
	n, err := tracked.conn.Write(data)
	s.mu.Lock()
	s.written += n
	s.mu.Unlock()
	if err != nil {
		return n, fmt.Errorf("host: write: %w", err)
	}
	return n, nil
}

// NetClose releases a handle. Closing twice is not an error.
func (c *Capabilities) NetClose(handle string) error {
	s := c.net()
	s.mu.Lock()
	defer s.mu.Unlock()
	tracked, ok := s.conns[handle]
	if !ok {
		return nil
	}
	delete(s.conns, handle)
	if err := tracked.conn.Close(); err != nil {
		return fmt.Errorf("host: close: %w", err)
	}
	return nil
}

// NetStartTLS upgrades a connection the plugin already opened, at the moment the
// plugin asks. MySQL and PostgreSQL both negotiate TLS in band: the client
// writes a request, the server answers with a single byte, and only then does
// the handshake begin. Leaving that request in the plugin is what lets one
// primitive serve both of them, and the protocols after them, without the host
// learning any protocol at all.
func (c *Capabilities) NetStartTLS(ctx context.Context, handle string, opts NetStartTLSOptions) (NetTLSInfo, error) {
	s := c.net()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return NetTLSInfo{}, ErrSessionClosed
	}
	tracked, ok := s.conns[handle]
	deadline := s.deadline
	s.mu.Unlock()
	if !ok {
		return NetTLSInfo{}, fmt.Errorf("host: unknown network handle %q", handle)
	}
	if tracked.secure {
		return NetTLSInfo{}, fmt.Errorf("host: connection %s already carries TLS", handle)
	}

	cfg, err := c.tlsConfig(opts, tracked.host)
	if err != nil {
		return NetTLSInfo{}, err
	}
	if opts.SkipVerify {
		// The trace an operator needs when a check says "encrypted": this
		// monitor proved the peer can do TLS, not which peer it is.
		c.Log("warn", fmt.Sprintf("host.net.starttls: %s upgraded without certificate verification", handle))
	}
	if err := c.applyDeadline(tracked.conn, s, opts.TimeoutMs); err != nil {
		return NetTLSInfo{}, err
	}
	handshakeCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	tlsConn := tls.Client(tracked.conn, cfg)
	if err := tlsConn.HandshakeContext(handshakeCtx); err != nil {
		// There is nothing to step back to: the peer switched to TLS when it
		// agreed, so the plaintext socket is not usable again even though this
		// side failed. Dropping the handle keeps a plugin from reading TLS
		// records as if they were still protocol bytes.
		tracked.conn.Close()
		s.mu.Lock()
		delete(s.conns, handle)
		s.mu.Unlock()
		return NetTLSInfo{}, fmt.Errorf("host: starttls handshake: %w", err)
	}
	s.mu.Lock()
	tracked.conn = tlsConn
	tracked.secure = true
	s.mu.Unlock()

	state := tlsConn.ConnectionState()
	return NetTLSInfo{
		Version:  tlsVersionName(state.Version),
		Cipher:   tls.CipherSuiteName(state.CipherSuite),
		Verified: len(state.VerifiedChains) > 0,
	}, nil
}

// tlsConfig builds the client config of one upgrade. An empty server name is
// refused rather than defaulted, because a handshake with no name to check
// verifies nothing while still claiming to.
func (c *Capabilities) tlsConfig(opts NetStartTLSOptions, dialledHost string) (*tls.Config, error) {
	serverName := opts.ServerName
	if serverName == "" {
		serverName = dialledHost
	}
	if serverName == "" && !opts.SkipVerify {
		return nil, errors.New("host: starttls needs a serverName to verify against, or skipVerify")
	}
	cfg := &tls.Config{ServerName: serverName, MinVersion: tls.VersionTLS12}
	if opts.RootPEM != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(opts.RootPEM)) {
			return nil, errors.New("host: rootPem contains no usable certificate")
		}
		cfg.RootCAs = pool
	}
	if opts.SkipVerify {
		cfg.InsecureSkipVerify = true
	}
	return cfg, nil
}

// tlsVersionName renders what the handshake negotiated, because a check message
// that reports 0x0303 tells the operator nothing.
func tlsVersionName(version uint16) string {
	switch version {
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS13:
		return "TLS 1.3"
	default:
		return fmt.Sprintf("TLS 0x%04x", version)
	}
}

// NetUDP sends one datagram and waits for one answer.
func (c *Capabilities) NetUDP(ctx context.Context, opts NetUDPOptions) (NetUDPResult, error) {
	if c.EndpointFields != nil {
		return NetUDPResult{}, fmt.Errorf("%w: UDP is unavailable to endpoint-scoped plugins", ErrNotPermitted)
	}
	if err := c.netTargetAllowed(ctx, opts.Host, opts.Port); err != nil {
		return NetUDPResult{}, err
	}
	if opts.Port <= 0 || opts.Port > 65535 {
		return NetUDPResult{}, fmt.Errorf("host: invalid port %d", opts.Port)
	}
	payload, err := base64.StdEncoding.DecodeString(opts.Send)
	if err != nil {
		return NetUDPResult{}, fmt.Errorf("host: send payload is not base64: %w", err)
	}
	if len(payload) > MaxSessionBytes {
		return NetUDPResult{}, fmt.Errorf("%w: send payload exceeds %d bytes", ErrNotPermitted, MaxSessionBytes)
	}
	readMax := opts.ReadMaxBytes
	if readMax <= 0 || readMax > MaxSessionBytes {
		readMax = MaxSessionBytes
	}

	s := c.net()
	timeout := opts.timeout()
	deadline := s.deadline
	if d := time.Now().Add(timeout); d.Before(deadline) {
		deadline = d
	}
	dialCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	addr := net.JoinHostPort(opts.Host, fmt.Sprint(opts.Port))
	var d net.Dialer
	conn, err := d.DialContext(dialCtx, "udp", addr)
	if err != nil {
		return NetUDPResult{}, fmt.Errorf("host: udp dial %s: %w", addr, err)
	}
	defer conn.Close()

	if err := conn.SetDeadline(deadline); err != nil {
		return NetUDPResult{}, fmt.Errorf("host: udp deadline: %w", err)
	}
	if _, err := conn.Write(payload); err != nil {
		return NetUDPResult{}, fmt.Errorf("host: udp write: %w", err)
	}
	buf := make([]byte, readMax)
	n, err := conn.Read(buf)
	if err != nil {
		return NetUDPResult{}, fmt.Errorf("host: udp read: %w", err)
	}
	return NetUDPResult{Data: base64.StdEncoding.EncodeToString(buf[:n]), Bytes: n}, nil
}

func (c *Capabilities) applyDeadline(conn net.Conn, s *netSession, timeoutMs int) error {
	deadline := s.deadline
	if timeoutMs > 0 {
		if d := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond); d.Before(deadline) {
			deadline = d
		}
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return fmt.Errorf("host: set deadline: %w", err)
	}
	return nil
}

func (o NetConnectOptions) timeout() time.Duration { return clampTimeout(o.TimeoutMs) }

func (o NetUDPOptions) timeout() time.Duration { return clampTimeout(o.TimeoutMs) }

func clampTimeout(ms int) time.Duration {
	if ms <= 0 {
		ms = DefaultNetTimeoutMs
	}
	if ms > MaxNetTimeoutMs {
		ms = MaxNetTimeoutMs
	}
	return time.Duration(ms) * time.Millisecond
}

func isEOF(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed)
}
