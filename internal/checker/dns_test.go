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
