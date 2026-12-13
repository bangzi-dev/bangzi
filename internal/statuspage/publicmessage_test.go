package statuspage

import (
	"strings"
	"testing"
)

// The messages below are shaped like the ones the checkers actually
// produce: a *url.Error prints the whole URL (query included), a dial
// error prints the resolved IP and port, DNS and ICMP messages spell
// the address out, and a domain warning names only the host.
func TestPublicMessageScrubsCheckAddresses(t *testing.T) {
	cases := []struct {
		name    string
		target  string
		message string
		absent  []string
	}{
		{
			name:    "http url error",
			target:  "http://192.0.2.5:8080/internal/healthz?token=s3cr3t",
			message: `Get "http://192.0.2.5:8080/internal/healthz?token=s3cr3t": dial tcp 192.0.2.5:8080: connect: connection refused`,
			absent:  []string{"192.0.2.5", "8080", "s3cr3t", "healthz"},
		},
		{
			name:    "tcp connect",
			target:  "192.0.2.8:5432",
			message: "tcp connect to 192.0.2.8:5432 failed: dial tcp 192.0.2.8:5432: connect: connection refused",
			absent:  []string{"192.0.2.8", "5432"},
		},
		{
			name:    "dns failure",
			target:  "db.internal.example",
			message: "dns query for A db.internal.example failed: dial udp 192.0.2.53:53: connect: connection refused",
			absent:  []string{"db.internal.example", "192.0.2.53"},
		},
		{
			name:    "dns rcode",
			target:  "db.internal.example",
			message: "dns: A db.internal.example returned SERVFAIL",
			absent:  []string{"db.internal.example"},
		},
		{
			name:    "icmp resolved ip",
			target:  "router.lan",
			message: "icmp: sending echo request to 192.0.2.3 failed: write udp 192.0.2.3: operation not permitted",
			absent:  []string{"192.0.2.3", "router.lan"},
		},
		{
			name:    "icmp unresolvable",
			target:  "router.lan",
			message: `icmp: cannot resolve "router.lan": no such host`,
			absent:  []string{"router.lan"},
		},
		{
			name:    "domain expiry warning",
			target:  "https://example.com/",
			message: "http: domain example.com registration expires in 3 day(s) on 2027-01-04, below the 30 day threshold",
			absent:  []string{"example.com"},
		},
		{
			name:    "ipv6 dial",
			target:  "https://[fd00::1234]/health",
			message: "dial tcp [fd00::1234]:443: connect: connection refused",
			absent:  []string{"fd00"},
		},
		{
			name:    "plugin echoes push target",
			target:  "https://hooks.internal.example/push/abc123token",
			message: "push failed for https://hooks.internal.example/push/abc123token: upstream 500",
			absent:  []string{"abc123token", "hooks.internal.example"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := publicMessage(tc.message, tc.target)
			for _, leaked := range tc.absent {
				if strings.Contains(got, leaked) {
					t.Errorf("public message %q still contains %q", got, leaked)
				}
			}
			if !strings.Contains(got, redactedAddress) {
				t.Errorf("public message %q has no redaction marker", got)
			}
		})
	}
}

func TestPublicMessageLeavesSafeMessagesAlone(t *testing.T) {
	for _, message := range []string{
		"http: unexpected status 503 (expected 2xx)",
		"check timed out after 10s",
		`http: keyword "ok" not found in response body`,
		"connection refused",
		"http: TLS certificate expires in 3 day(s), below the 7 day threshold",
	} {
		if got := publicMessage(message, "https://api.example.com"); got != message {
			t.Errorf("safe message changed: %q -> %q", message, got)
		}
	}
	if got := publicMessage("", "https://api.example.com"); got != "" {
		t.Errorf("empty message changed: %q", got)
	}
}
