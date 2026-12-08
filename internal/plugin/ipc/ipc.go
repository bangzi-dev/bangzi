// Package ipc defines the newline-delimited JSON protocol between the host and a plugin worker.
package ipc

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

// Message types sent by the host to a worker.
const (
	TypeLoad     = "load"
	TypeCall     = "call"
	TypeShutdown = "shutdown"
)

// Message types sent by a worker to the host.
const (
	TypeResult   = "result"
	TypeError    = "error"
	TypeHostCall = "hostcall"
)

// Message types answering a hostcall.
const (
	TypeHostResult = "hostresult"
	TypeHostError  = "hosterror"
)

// Host capability names live here because both peers must agree on them.
const (
	APIHTTPGet  = "http.get"
	APIHTTPPost = "http.post"

	APIHMACSHA256   = "crypto.hmacsha256"
	APISHA256       = "crypto.sha256"
	APISHA1         = "crypto.sha1"
	APIMD5          = "crypto.md5"
	APIRandomBytes  = "crypto.randombytes"
	APIRSAEncrypt   = "crypto.rsaencrypt"
	APIBase64Encode = "crypto.base64encode"
	APIBase64Decode = "crypto.base64decode"
	APIURLEncode    = "crypto.urlencode"
	APIConfigGet    = "config.get"
	APIKVGet        = "kv.get"
	APIKVSet        = "kv.set"
	APIKVDel        = "kv.del"
	APILogInfo      = "log.info"
	APILogWarn      = "log.warn"
	APILogError     = "log.error"
	APINow          = "util.now"
	APISleep        = "sleep"
	APINetConnect   = "net.connect"
	APINetRead      = "net.read"
	APINetStartTLS  = "net.starttls"
	APINetWrite     = "net.write"
	APINetClose     = "net.close"
	APINetUDP       = "net.udp"
)

// MaxLineBytes bounds one envelope so a hostile or broken peer cannot make the other side allocate without limit.
const MaxLineBytes = 16 << 20

// Envelope is one protocol message. Fields that do not belong to a message type are omitted.
type Envelope struct {
	ID   uint64 `json:"id"`
	Type string `json:"type"`

	// Manifest and Entry are set on load.
	Manifest json.RawMessage `json:"manifest,omitempty"`
	Entry    string          `json:"entry,omitempty"`

	// Fn and Args are set on call; Args is a JSON object.
	Fn   string          `json:"fn,omitempty"`
	Args json.RawMessage `json:"args,omitempty"`

	// API and Args are set on hostcall; there Args is a JSON array.
	API string `json:"api,omitempty"`

	// OK, Value and Message are set on result, error, hostresult and hosterror.
	OK      bool            `json:"ok,omitempty"`
	Value   json.RawMessage `json:"value,omitempty"`
	Message string          `json:"message,omitempty"`
}

// Conn is a bidirectional envelope stream; Send and Recv are each single-goroutine.
type Conn struct {
	mu  sync.Mutex
	w   *bufio.Writer
	enc *json.Encoder

	rmu sync.Mutex
	sc  *bufio.Scanner
}

// NewConn wraps a reader and a writer pair.
func NewConn(r io.Reader, w io.Writer) *Conn {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), MaxLineBytes)
	bw := bufio.NewWriter(w)
	enc := json.NewEncoder(bw)
	// A trailing newline is what frames one message.
	enc.SetEscapeHTML(false)
	return &Conn{w: bw, enc: enc, sc: sc}
}

// Send writes one envelope as a single line.
func (c *Conn) Send(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.enc.Encode(v); err != nil {
		return fmt.Errorf("ipc: send: %w", err)
	}
	if err := c.w.Flush(); err != nil {
		return fmt.Errorf("ipc: flush: %w", err)
	}
	return nil
}

// Recv reads the next envelope.
func (c *Conn) Recv() (Envelope, error) {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	for c.sc.Scan() {
		line := c.sc.Bytes()
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var env Envelope
		if err := json.Unmarshal(line, &env); err != nil {
			return Envelope{}, fmt.Errorf("ipc: decode envelope: %w", err)
		}
		return env, nil
	}
	if err := c.sc.Err(); err != nil {
		return Envelope{}, fmt.Errorf("ipc: recv: %w", err)
	}
	return Envelope{}, io.EOF
}

// SendLoad asks the worker to compile and initialise a plugin.
func (c *Conn) SendLoad(id uint64, man any, entry string) error {
	manifest, err := raw(man)
	if err != nil {
		return err
	}
	return c.Send(Envelope{ID: id, Type: TypeLoad, Manifest: manifest, Entry: entry})
}

// SendCall asks the worker to invoke one exported function.
func (c *Conn) SendCall(id uint64, fn string, args any) error {
	payload, err := raw(args)
	if err != nil {
		return err
	}
	return c.Send(Envelope{ID: id, Type: TypeCall, Fn: fn, Args: payload})
}

// SendShutdown asks the worker to exit cleanly.
func (c *Conn) SendShutdown(id uint64) error {
	return c.Send(Envelope{ID: id, Type: TypeShutdown})
}

// SendResult answers a load or call request.
func (c *Conn) SendResult(id uint64, value any) error {
	payload, err := raw(value)
	if err != nil {
		return err
	}
	return c.Send(Envelope{ID: id, Type: TypeResult, OK: true, Value: payload})
}

// SendError answers a load or call request with a failure.
func (c *Conn) SendError(id uint64, message string) error {
	return c.Send(Envelope{ID: id, Type: TypeError, Message: message})
}

// SendHostCall asks the host to execute one capability.
func (c *Conn) SendHostCall(id uint64, api string, args any) error {
	payload, err := raw(args)
	if err != nil {
		return err
	}
	return c.Send(Envelope{ID: id, Type: TypeHostCall, API: api, Args: payload})
}

// SendHostResult answers a hostcall.
func (c *Conn) SendHostResult(id uint64, value any) error {
	payload, err := raw(value)
	if err != nil {
		return err
	}
	return c.Send(Envelope{ID: id, Type: TypeHostResult, OK: true, Value: payload})
}

// SendHostError answers a hostcall with a failure.
func (c *Conn) SendHostError(id uint64, message string) error {
	return c.Send(Envelope{ID: id, Type: TypeHostError, Message: message})
}

// raw renders a payload for an envelope. A value that cannot be marshalled is
// an error rather than a silent null, which the peer would read as a real
// answer.
func raw(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	if already, ok := v.(json.RawMessage); ok {
		return already, nil
	}
	encoded, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("ipc: encode payload: %w", err)
	}
	return encoded, nil
}
