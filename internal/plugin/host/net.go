package host

import (
	"context"
	"crypto/tls"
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
	TLS       bool   `json:"tls"`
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

// netTargetAllowed decides whether a plugin may open a connection.
//
// A check plugin is pinned to the monitor target: it may connect to that
// host and port, or to an address that host resolves to on that port, and to
// nothing else. Pinning the port as well matters because a plugin that could
// reach any port on the target host could probe services the operator never
// asked it to touch. Every other plugin is held to its manifest whitelist.
func (c *Capabilities) netTargetAllowed(ctx context.Context, host string, port int) error {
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

type netSession struct {
	mu       sync.Mutex
	deadline time.Time
	conns    map[string]net.Conn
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
	for id, conn := range s.conns {
		conn.Close()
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
		c.session = &netSession{deadline: deadline, conns: map[string]net.Conn{}}
	}
	return c.session
}

// NetConnect opens one TCP connection and returns its handle id; the socket stays on the host.
func (c *Capabilities) NetConnect(ctx context.Context, opts NetConnectOptions) (string, error) {
	if err := c.netTargetAllowed(ctx, opts.Host, opts.Port); err != nil {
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

	addr := net.JoinHostPort(opts.Host, fmt.Sprint(opts.Port))
	var d net.Dialer
	conn, err := d.DialContext(dialCtx, "tcp", addr)
	if err != nil {
		return "", fmt.Errorf("host: connect %s: %w", addr, err)
	}
	if opts.TLS {
		// A mid-session STARTTLS upgrade is not offered: the handshake happens here and the plugin only ever sees plaintext.
		tlsConn := tls.Client(conn, &tls.Config{ServerName: opts.Host, MinVersion: tls.VersionTLS12})
		if err := tlsConn.HandshakeContext(dialCtx); err != nil {
			conn.Close()
			return "", fmt.Errorf("host: tls handshake with %s: %w", addr, err)
		}
		conn = tlsConn
	}
	if err := conn.SetDeadline(s.deadline); err != nil {
		conn.Close()
		return "", fmt.Errorf("host: set deadline: %w", err)
	}

	s.connects++
	s.nextID++
	id := fmt.Sprintf("h%d", s.nextID)
	s.conns[id] = conn
	return id, nil
}

// NetRead reads at most n bytes from a handle. eof reports a clean end of stream, in which case data is empty.
func (c *Capabilities) NetRead(ctx context.Context, handle string, n, timeoutMs int) (data []byte, eof bool, err error) {
	s := c.net()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, false, ErrSessionClosed
	}
	conn, ok := s.conns[handle]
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

	if err := c.applyDeadline(conn, s, timeoutMs); err != nil {
		return nil, false, err
	}
	buf := make([]byte, n)
	got, err := conn.Read(buf)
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
	conn, ok := s.conns[handle]
	remaining := MaxSessionBytes - s.written
	s.mu.Unlock()
	if !ok {
		return 0, fmt.Errorf("host: unknown network handle %q", handle)
	}
	if len(data) > remaining {
		return 0, fmt.Errorf("%w: write budget of %d bytes is exceeded", ErrNotPermitted, MaxSessionBytes)
	}

	if err := c.applyDeadline(conn, s, timeoutMs); err != nil {
		return 0, err
	}
	n, err := conn.Write(data)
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
	conn, ok := s.conns[handle]
	if !ok {
		return nil
	}
	delete(s.conns, handle)
	if err := conn.Close(); err != nil {
		return fmt.Errorf("host: close: %w", err)
	}
	return nil
}

// NetUDP sends one datagram and waits for one answer.
func (c *Capabilities) NetUDP(ctx context.Context, opts NetUDPOptions) (NetUDPResult, error) {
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
