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
