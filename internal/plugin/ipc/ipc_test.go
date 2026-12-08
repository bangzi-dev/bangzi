package ipc

import (
	"io"
	"strings"
	"testing"
)

func TestConnRoundTrip(t *testing.T) {
	hostIn, workerOut := io.Pipe()
	workerIn, hostOut := io.Pipe()

	host := NewConn(hostIn, hostOut)
	worker := NewConn(workerIn, workerOut)

	go func() {
		for {
			env, err := worker.Recv()
			if err != nil {
				return
			}
			switch env.Type {
			case TypeLoad:
				worker.SendResult(env.ID, map[string]any{"exports": []string{"notify"}})
			case TypeHostCall:
				worker.SendHostError(env.ID, "denied")
			}
		}
	}()

	if err := host.SendLoad(1, map[string]string{"id": "x"}, "/tmp/index.js"); err != nil {
		t.Fatalf("SendLoad: %v", err)
	}
	env, err := host.Recv()
	if err != nil {
		t.Fatalf("Recv: %v", err)
	}
	if env.ID != 1 || env.Type != TypeResult || !env.OK || string(env.Value) != `{"exports":["notify"]}` {
		t.Fatalf("unexpected reply: %+v", env)
	}

	if err := host.SendHostCall(2, APIHTTPPost, []any{"https://x.test", nil, "body"}); err != nil {
		t.Fatalf("SendHostCall: %v", err)
	}
	env, err = host.Recv()
	if err != nil {
		t.Fatalf("Recv: %v", err)
	}
	if env.ID != 2 || env.Type != TypeHostError || env.Message != "denied" {
		t.Fatalf("unexpected reply: %+v", env)
	}
}

func TestRecvSkipsBlankLinesAndReportsEOF(t *testing.T) {
	conn := NewConn(strings.NewReader("\n{\"id\":3,\"type\":\"shutdown\"}\n"), io.Discard)

	env, err := conn.Recv()
	if err != nil {
		t.Fatalf("Recv: %v", err)
	}
	if env.ID != 3 || env.Type != TypeShutdown {
		t.Fatalf("unexpected envelope: %+v", env)
	}
	if _, err := conn.Recv(); err != io.EOF {
		t.Fatalf("expected io.EOF, got %v", err)
	}
}

func TestRecvRejectsOversizedLine(t *testing.T) {
	huge := strings.Repeat("a", MaxLineBytes+16)
	conn := NewConn(strings.NewReader(huge), io.Discard)
	if _, err := conn.Recv(); err == nil {
		t.Fatal("an oversized line must be rejected")
	}
}

// A payload that cannot be marshalled used to become a successful "null",
// which is a wrong answer a plugin would act on.
func TestSendReportsAPayloadThatCannotBeMarshalled(t *testing.T) {
	unmarshalable := map[string]any{"fn": func() {}}

	cases := map[string]func(*Conn) error{
		"load":       func(c *Conn) error { return c.SendLoad(1, unmarshalable, "index.js") },
		"call":       func(c *Conn) error { return c.SendCall(1, "notify", unmarshalable) },
		"result":     func(c *Conn) error { return c.SendResult(1, unmarshalable) },
		"hostcall":   func(c *Conn) error { return c.SendHostCall(1, APIHTTPPost, unmarshalable) },
		"hostresult": func(c *Conn) error { return c.SendHostResult(1, unmarshalable) },
	}

	for name, send := range cases {
		var out strings.Builder
		conn := NewConn(strings.NewReader(""), &out)
		if err := send(conn); err == nil {
			t.Errorf("%s: a payload that cannot be marshalled must fail the send", name)
			continue
		}
		if out.Len() != 0 {
			t.Errorf("%s: nothing may be written for a payload that cannot be marshalled, got %q", name, out.String())
		}
	}
}
