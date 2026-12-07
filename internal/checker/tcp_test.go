package checker

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestTCPSuccess(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	res := tcpChecker{}.Check(context.Background(), Request{
		Kind:    "tcp",
		Address: ln.Addr().String(),
		Timeout: 2 * time.Second,
	})
	if !res.OK || res.Message != "" {
		t.Fatalf("got OK=%v msg=%q, want success", res.OK, res.Message)
	}
	if res.StatusCode != nil {
		t.Fatalf("StatusCode = %v, want nil", *res.StatusCode)
	}
}

func TestTCPRefused(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	res := tcpChecker{}.Check(context.Background(), Request{
		Kind:    "tcp",
		Address: addr,
		Timeout: 2 * time.Second,
	})
	if res.OK {
		t.Fatal("want failure against a closed port")
	}
	if res.Message == "" {
		t.Fatal("failure message must include the underlying error")
	}
}
