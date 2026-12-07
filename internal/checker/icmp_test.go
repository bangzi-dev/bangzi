package checker

import (
	"context"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/icmp"
)

func TestICMPPingLoopback(t *testing.T) {
	conn, err := icmp.ListenPacket("udp4", "0.0.0.0")
	if err != nil {
		t.Skipf("unprivileged ICMP socket unavailable: %v", err)
	}
	_ = conn.Close()

	res := icmpChecker{}.Check(context.Background(), Request{
		Kind:    "icmp",
		Address: "127.0.0.1",
		Timeout: 2 * time.Second,
	})
	if !res.OK {
		t.Fatalf("got msg %q, want a successful loopback ping", res.Message)
	}
	if res.LatencyMs < 0 {
		t.Fatalf("LatencyMs = %d, want >= 0", res.LatencyMs)
	}
}

func TestICMPUnresolvableHost(t *testing.T) {
	res := icmpChecker{}.Check(context.Background(), Request{
		Kind:    "icmp",
		Address: "no-such-host.invalid",
		Timeout: time.Second,
	})
	if res.OK || res.Message == "" {
		t.Fatalf("got OK=%v msg=%q, want a resolve failure", res.OK, res.Message)
	}
}

func TestICMPIPv6OnlyTarget(t *testing.T) {
	res := icmpChecker{}.Check(context.Background(), Request{
		Kind:    "icmp",
		Address: "::1",
		Timeout: time.Second,
	})
	if res.OK {
		t.Fatal("want failure for an IPv6-only target")
	}
	if !strings.Contains(res.Message, "IPv6") {
		t.Fatalf("message %q should explain the IPv6 limitation", res.Message)
	}
}
