package manifest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strings"
)

// ValidEndpointHost reports whether host can name an endpoint-scoped
// plugin's configured server: an IP literal (v4 or v6) or a DNS hostname
// made of letter/digit/hyphen labels. A trailing root dot is accepted, as
// the whitelist matcher accepts it. Anything that could smuggle a scheme,
// port, path or userinfo into a dial address is refused.
func ValidEndpointHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	host = strings.TrimSuffix(host, ".")
	if host == "" || strings.TrimSpace(host) != host || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

// normalizeEndpointHost drops the DNS root dot so a configured
// "mail.example.test." and a configured "mail.example.test" are one host.
func normalizeEndpointHost(host string) string {
	return strings.TrimSuffix(host, ".")
}

// Resolve reads the configured endpoint host and port out of a plugin
// configuration document. It is the single implementation behind channel
// validation at save time and capability setup at call time, so the two
// paths can never drift apart on what counts as a usable endpoint.
func (f *EndpointFields) Resolve(raw json.RawMessage) (string, int, error) {
	if f == nil {
		return "", 0, fmt.Errorf("manifest: endpoint fields are not declared")
	}
	var config map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimSpace(raw), &config); err != nil {
		return "", 0, fmt.Errorf("manifest: decode endpoint configuration: %w", err)
	}

	var host string
	rawHost, hasHost := config[f.Host]
	if !hasHost || json.Unmarshal(rawHost, &host) != nil || !ValidEndpointHost(host) {
		// Show the value the administrator entered when it is a string, so
		// the channel form can say what is wrong with what they typed.
		value := ""
		if hasHost {
			_ = json.Unmarshal(rawHost, &value)
		}
		return "", 0, fmt.Errorf("manifest: endpoint host field %q has invalid value %q", f.Host, value)
	}

	var port int
	rawPort, hasPort := config[f.Port]
	if !hasPort || json.Unmarshal(rawPort, &port) != nil || port < 1 || port > 65535 {
		return "", 0, fmt.Errorf("manifest: endpoint port field %q must be an integer between 1 and 65535", f.Port)
	}
	return normalizeEndpointHost(host), port, nil
}

// schemaProperty is the slice of a JSON Schema property the endpoint rules
// read: its declared type(s) and whether the host treats it as a secret.
type schemaProperty struct {
	Type   json.RawMessage `json:"type"`
	Format string          `json:"format"`
}

func (p schemaProperty) hasType(want string) bool {
	var one string
	if err := json.Unmarshal(p.Type, &one); err == nil {
		return one == want
	}
	var many []string
	if err := json.Unmarshal(p.Type, &many); err == nil {
		return slices.Contains(many, want)
	}
	return false
}

// endpointSchemaProblem cross-checks the declared endpoint fields against
// the config schema: the host field must be a declared non-secret string
// property and the port field a declared non-secret integer property, so a
// manifest cannot point the endpoint at a field of the wrong shape (which
// would fail obscurely at call time) or at a secret. An empty result means
// the declaration is usable; a malformed schema yields an empty result
// here because compileSchema already reports it.
func endpointSchemaProblem(raw json.RawMessage, f *EndpointFields) string {
	if len(bytes.TrimSpace(raw)) == 0 {
		return "requires a configSchema declaring the endpoint fields"
	}
	var doc struct {
		Properties map[string]schemaProperty `json:"properties"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	hostProp, ok := doc.Properties[f.Host]
	if !ok || !hostProp.hasType("string") || hostProp.Format == "password" {
		return fmt.Sprintf("host field %q must be declared in configSchema as a non-secret string property", f.Host)
	}
	portProp, ok := doc.Properties[f.Port]
	if !ok || !portProp.hasType("integer") || portProp.Format == "password" {
		return fmt.Sprintf("port field %q must be declared in configSchema as a non-secret integer property", f.Port)
	}
	return ""
}
