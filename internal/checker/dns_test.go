package checker

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

// startDNSServer answers every A question with a fixed record.
func startDNSServer(t *testing.T, ip string) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	handler := dns.HandlerFunc(func(w dns.ResponseWriter, m *dns.Msg) {
		resp := new(dns.Msg)
		resp.SetReply(m)
		if len(m.Question) > 0 && m.Question[0].Qtype == dns.TypeA {
			resp.Answer = append(resp.Answer, &dns.A{
				Hdr: dns.RR_Header{Name: m.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60},
				A:   net.ParseIP(ip),
			})
		}
		_ = w.WriteMsg(resp)
	})
	srv := &dns.Server{PacketConn: pc, Handler: handler}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return pc.LocalAddr().String()
}

func dnsCheck(t *testing.T, target string, opts map[string]any) Result {
	t.Helper()
	b, err := json.Marshal(opts)
	if err != nil {
		t.Fatalf("marshal options: %v", err)
	}
	return dnsChecker{}.Check(context.Background(), Request{
		Kind:    "dns",
		Address: target,
		Options: b,
		Timeout: 2 * time.Second,
	})
}

func TestDNSExpectedMatch(t *testing.T) {
	resolver := startDNSServer(t, "93.184.216.34")

	res := dnsCheck(t, "example.com", map[string]any{"resolver": resolver, "expected": "93.184.216.34"})
	if !res.OK {
		t.Fatalf("got msg %q, want success", res.Message)
	}
}

func TestDNSExpectedMismatch(t *testing.T) {
	resolver := startDNSServer(t, "93.184.216.34")

	res := dnsCheck(t, "example.com", map[string]any{"resolver": resolver, "expected": "10.0.0.1"})
	if res.OK {
		t.Fatal("want failure when no answer matches")
	}
	if !strings.Contains(res.Message, "93.184.216.34") {
		t.Fatalf("message %q should report the resolved values", res.Message)
	}
}

func TestDNSNoExpectedRequiresAnswers(t *testing.T) {
	resolver := startDNSServer(t, "93.184.216.34")

	if res := dnsCheck(t, "example.com", map[string]any{"resolver": resolver}); !res.OK {
		t.Fatalf("got msg %q, want success with at least one answer", res.Message)
	}
	if res := dnsCheck(t, "example.com", map[string]any{"resolver": resolver, "recordType": "AAAA"}); res.OK {
		t.Fatal("want failure when the answer section is empty")
	}
}

func TestDNSUnsupportedRecordType(t *testing.T) {
	resolver := startDNSServer(t, "93.184.216.34")
	res := dnsCheck(t, "example.com", map[string]any{"resolver": resolver, "recordType": "ANY"})
	if res.OK {
		t.Fatal("want failure for an unsupported record type")
	}
}

// The system resolver is cached: a fresh entry is served without touching
// /etc/resolv.conf, an expired one is recomputed, and an explicit resolver
// always bypasses the cache.
func TestResolverAddrCache(t *testing.T) {
	systemResolver.mu.Lock()
	systemResolver.addr = "203.0.113.7:53"
	systemResolver.at = time.Now()
	systemResolver.mu.Unlock()
	t.Cleanup(func() {
		systemResolver.mu.Lock()
		systemResolver.addr = ""
		systemResolver.at = time.Time{}
		systemResolver.mu.Unlock()
	})

	if got := resolverAddr(""); got != "203.0.113.7:53" {
		t.Fatalf("resolverAddr with fresh cache = %q, want the cached entry", got)
	}
	if got := resolverAddr("198.51.100.9"); got != "198.51.100.9:53" {
		t.Fatalf("resolverAddr with explicit resolver = %q, want it used verbatim", got)
	}

	systemResolver.mu.Lock()
	systemResolver.at = time.Now().Add(-time.Hour)
	systemResolver.mu.Unlock()
	got := resolverAddr("")
	if got == "203.0.113.7:53" || !strings.HasSuffix(got, ":53") {
		t.Fatalf("expired cache = %q, want a recomputed resolver address", got)
	}
}
