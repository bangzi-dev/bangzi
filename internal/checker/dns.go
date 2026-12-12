package checker

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

type dnsChecker struct{}

type dnsOptions struct {
	RecordType string `json:"recordType"`
	Resolver   string `json:"resolver"`
	Expected   string `json:"expected"`
	// ExpectedValue is the name the web form submits; both are accepted so an
	// operator editing through the API and one editing through the UI agree.
	ExpectedValue string `json:"expectedValue"`
}

func (o dnsOptions) expected() string {
	if strings.TrimSpace(o.Expected) != "" {
		return o.Expected
	}
	return o.ExpectedValue
}

var dnsRecordTypes = map[string]uint16{
	"A":     dns.TypeA,
	"AAAA":  dns.TypeAAAA,
	"CNAME": dns.TypeCNAME,
	"MX":    dns.TypeMX,
	"TXT":   dns.TypeTXT,
	"NS":    dns.TypeNS,
	"SOA":   dns.TypeSOA,
	"SRV":   dns.TypeSRV,
	"CAA":   dns.TypeCAA,
	"PTR":   dns.TypePTR,
}

func (dnsChecker) Check(ctx context.Context, req Request) Result {
	start := time.Now()
	ctx, cancel := withTimeout(ctx, req)
	defer cancel()

	var opts dnsOptions
	if err := decodeOptions(req.Options, &opts); err != nil {
		return failNow(start, "dns: invalid options: %v", err)
	}

	name := strings.ToUpper(strings.TrimSpace(opts.RecordType))
	if name == "" {
		name = "A"
	}
	qtype, ok := dnsRecordTypes[name]
	if !ok {
		return failNow(start, "dns: unsupported record type %q", opts.RecordType)
	}

	query := new(dns.Msg)
	query.SetQuestion(dns.Fqdn(strings.TrimSpace(req.Address)), qtype)
	client := &dns.Client{}
	resp, _, err := client.ExchangeContext(ctx, query, resolverAddr(opts.Resolver))
	if err != nil {
		if isTimeout(ctx, err) {
			return failNow(start, "dns: %s", timeoutMessage(req))
		}
		return failNow(start, "dns query for %s %s failed: %v", name, req.Address, err)
	}
	latency := time.Since(start)

	if resp.Rcode != dns.RcodeSuccess {
		return failure(start, latency, nil, "dns: %s %s returned %s", name, req.Address, dns.RcodeToString[resp.Rcode])
	}

	values := answerValues(resp.Answer)
	if len(values) == 0 {
		return failure(start, latency, nil, "dns: no %s answer for %s", name, req.Address)
	}
	if opts.expected() == "" {
		return success(start, latency, nil)
	}
	for _, v := range values {
		if strings.EqualFold(normalizeName(v), normalizeName(opts.expected())) {
			return success(start, latency, nil)
		}
	}
	return failure(start, latency, nil, "dns: no %s record matching %q; got [%s]", name, opts.expected(), strings.Join(values, ", "))
}

// normalizeName drops the trailing root dot so name comparisons are not dot-sensitive.
func normalizeName(s string) string {
	return strings.TrimSuffix(strings.TrimSpace(s), ".")
}

// systemResolver caches the /etc/resolv.conf-derived server address for a
// few minutes. The file was previously re-read and re-parsed on every DNS
// check (and stat-failed on every check on platforms without it); resolver
// changes are rare and a five-minute-stale answer costs one check.
var systemResolver struct {
	mu   sync.Mutex
	addr string
	at   time.Time
}

const systemResolverTTL = 5 * time.Minute

func resolverAddr(resolver string) string {
	if r := strings.TrimSpace(resolver); r != "" {
		return withDefaultPort(r)
	}
	systemResolver.mu.Lock()
	defer systemResolver.mu.Unlock()
	if systemResolver.addr != "" && time.Since(systemResolver.at) < systemResolverTTL {
		return systemResolver.addr
	}
	addr := "8.8.8.8:53"
	if cfg, err := dns.ClientConfigFromFile("/etc/resolv.conf"); err == nil && len(cfg.Servers) > 0 {
		addr = withDefaultPort(cfg.Servers[0])
	}
	systemResolver.addr = addr
	systemResolver.at = time.Now()
	return addr
}

func withDefaultPort(addr string) string {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return net.JoinHostPort(addr, "53")
	}
	return addr
}

// answerValues extracts the comparable value of every answer record.
func answerValues(answers []dns.RR) []string {
	values := make([]string, 0, len(answers))
	for _, rr := range answers {
		switch rec := rr.(type) {
		case *dns.A:
			values = append(values, rec.A.String())
		case *dns.AAAA:
			values = append(values, rec.AAAA.String())
		case *dns.CNAME:
			values = append(values, rec.Target)
		case *dns.NS:
			values = append(values, rec.Ns)
		case *dns.PTR:
			values = append(values, rec.Ptr)
		case *dns.MX:
			values = append(values, rec.Mx)
		case *dns.SRV:
			values = append(values, rec.Target)
		case *dns.SOA:
			values = append(values, rec.Ns)
		case *dns.CAA:
			values = append(values, rec.Value)
		case *dns.TXT:
			values = append(values, rec.Txt...)
			values = append(values, strings.Join(rec.Txt, ""))
		default:
			values = append(values, fmt.Sprint(rr))
		}
	}
	return values
}
