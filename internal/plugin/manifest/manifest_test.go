package manifest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func notifier() Manifest {
	return Manifest{
		ID:             "dingtalk",
		Name:           "DingTalk",
		Version:        "1.2.3",
		HostAPIVersion: "^1.0.0",
		Kind:           model.PluginNotifier,
		Entry:          EntryFile,
		Permissions:    Permissions{Network: []string{"oapi.dingtalk.com"}},
		ConfigSchema:   json.RawMessage(`{"type":"object","required":["token"]}`),
	}
}

func TestValidateAcceptsCompleteNotifier(t *testing.T) {
	m := notifier()
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestValidateEnumLabels(t *testing.T) {
	withSchema := func(schema string) Manifest {
		m := notifier()
		m.ConfigSchema = json.RawMessage(schema)
		return m
	}
	good := withSchema(`{"type":"object","properties":{"mode":{"type":"string","enum":["a","b"],"enumLabels":{"a":"Alpha"}}}}`)
	if err := good.Validate(); err != nil {
		t.Fatalf("valid enumLabels rejected: %v", err)
	}
	rejected := []struct{ name, schema, want string }{
		{"unknown value", `{"type":"object","properties":{"mode":{"type":"string","enum":["a"],"enumLabels":{"b":"Bee"}}}}`, "is not one of the property enum values"},
		{"labels without enum", `{"type":"object","properties":{"mode":{"type":"string","enumLabels":{"a":"Alpha"}}}}`, "requires the property to declare enum values"},
		{"overlong label", `{"type":"object","properties":{"mode":{"type":"string","enum":["a"],"enumLabels":{"a":"` + strings.Repeat("x", 81) + `"}}}}`, "must fit in 80"},
		{"empty label", `{"type":"object","properties":{"mode":{"type":"string","enum":["a"],"enumLabels":{"a":""}}}}`, "must be a non-empty string"},
	}
	for _, tc := range rejected {
		err := withSchema(tc.schema).Validate()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: expected %q, got %v", tc.name, tc.want, err)
		}
	}
}

func TestValidateEnumLabelsWalkerShapes(t *testing.T) {
	withSchema := func(schema string) Manifest {
		m := notifier()
		m.ConfigSchema = json.RawMessage(schema)
		return m
	}
	accepted := []struct{ name, schema string }{
		{"enum value named enumLabels", `{"type":"object","properties":{"mode":{"type":"string","enum":["enumLabels"],"enumLabels":{"enumLabels":"Self"}}}}`},
		{"property named enumLabels", `{"type":"object","properties":{"enumLabels":{"type":"string","enum":["x"],"enumLabels":{"x":"Ex"}}}}`},
		{"enumLabels-shaped default payload", `{"type":"object","properties":{"cfg":{"type":"object","default":{"enumLabels":{"a":"Alpha"}}}}}`},
		{"null and large-number values keyed the JS way", `{"type":"object","properties":{"v":{"enum":[null,100000000000000000000,true],"enumLabels":{"null":"Nothing","100000000000000000000":"Big","true":"Yes"}}}}`},
		{"nested object property", `{"type":"object","properties":{"auth":{"type":"object","properties":{"mode":{"type":"string","enum":["a"],"enumLabels":{"a":"Alpha"}}}}}}`},
		{"fractional number keyed the JS way", `{"type":"object","properties":{"v":{"enum":[1.5],"enumLabels":{"1.5":"OneHalf"}}}}`},
	}
	for _, tc := range accepted {
		if err := withSchema(tc.schema).Validate(); err != nil {
			t.Errorf("%s: rejected: %v", tc.name, err)
		}
	}
	rejected := []struct{ name, schema, want string }{
		{"oneOf subschema checked", `{"type":"object","properties":{"mode":{"oneOf":[{"type":"string","enum":["a"],"enumLabels":{"b":"Bee"}}]}}}`, "is not one of the property enum values (a)"},
		{"whitespace-only label", `{"type":"object","properties":{"mode":{"type":"string","enum":["a"],"enumLabels":{"a":"   "}}}}`, "must be a non-empty string"},
		{"empty label table", `{"type":"object","properties":{"mode":{"type":"string","enum":["a"],"enumLabels":{}}}}`, "is empty"},
		{"non-object label table", `{"type":"object","properties":{"mode":{"type":"string","enum":["a"],"enumLabels":"Alpha"}}}`, "must be an object keyed by enum value"},
	}
	for _, tc := range rejected {
		err := withSchema(tc.schema).Validate()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: expected %q, got %v", tc.name, tc.want, err)
		}
	}
}

func TestValidateConditionalFields(t *testing.T) {
	withSchema := func(schema string) Manifest {
		m := notifier()
		m.ConfigSchema = json.RawMessage(schema)
		return m
	}
	good := withSchema(`{"type":"object","properties":{"mentioning":{"type":"string","enum":["nobody","specify-mobiles"]},"atMobiles":{"type":"array","x-show-when":{"mentioning":"specify-mobiles"},"x-required-when":{"mentioning":"specify-mobiles"}}}}`)
	if err := good.Validate(); err != nil {
		t.Fatalf("valid conditional fields rejected: %v", err)
	}
	rejected := []struct{ name, schema, want string }{
		{"unknown sibling", `{"type":"object","properties":{"atMobiles":{"type":"array","x-show-when":{"nope":"x"}}}}`, "references unknown property"},
		{"value outside enum", `{"type":"object","properties":{"mentioning":{"enum":["nobody"]},"atMobiles":{"type":"array","x-show-when":{"mentioning":"specify-mobiles"}}}}`, "is not one of mentioning enum values"},
		{"multi-key condition", `{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"string"},"atMobiles":{"type":"array","x-show-when":{"a":"1","b":"2"}}}}`, "single-key"},
	}
	for _, tc := range rejected {
		err := withSchema(tc.schema).Validate()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: expected %q, got %v", tc.name, tc.want, err)
		}
	}
}

func TestValidateAcceptsNotifierEndpointFields(t *testing.T) {
	m := notifier()
	m.Permissions.Network = nil
	m.Permissions.EndpointFields = &EndpointFields{Host: "host", Port: "port"}
	// The console renders the first schema example as a field placeholder,
	// so an accepted manifest may carry examples alongside the types.
	m.ConfigSchema = json.RawMessage(`{"type":"object","properties":{"host":{"type":"string","examples":["smtp.example.com"]},"port":{"type":"integer","examples":[587]}}}`)
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	m.Permissions.Network = []string{"api.example.test"}
	if err := m.Validate(); err == nil || !strings.Contains(err.Error(), "cannot be combined") {
		t.Fatalf("expected mutually exclusive permissions, got %v", err)
	}
}

func endpointNotifier(schema string) Manifest {
	m := notifier()
	m.Permissions.Network = nil
	m.Permissions.EndpointFields = &EndpointFields{Host: "host", Port: "port"}
	m.ConfigSchema = json.RawMessage(schema)
	return m
}

func TestValidateEndpointFieldsAgainstConfigSchema(t *testing.T) {
	rejected := []struct {
		name   string
		schema string
	}{
		{"fields absent from schema", `{"type":"object","properties":{"other":{"type":"string"}}}`},
		{"no properties at all", `{"type":"object"}`},
		{"host has wrong type", `{"type":"object","properties":{"host":{"type":"integer"},"port":{"type":"integer"}}}`},
		{"port has wrong type", `{"type":"object","properties":{"host":{"type":"string"},"port":{"type":"string"}}}`},
		{"port is a number not an integer", `{"type":"object","properties":{"host":{"type":"string"},"port":{"type":"number"}}}`},
		{"host is a secret field", `{"type":"object","properties":{"host":{"type":"string","format":"password"},"port":{"type":"integer"}}}`},
		{"port is a secret field", `{"type":"object","properties":{"host":{"type":"string"},"port":{"type":"integer","format":"password"}}}`},
		{"host type is undeclared", `{"type":"object","properties":{"host":{},"port":{"type":"integer"}}}`},
	}
	for _, tc := range rejected {
		m := endpointNotifier(tc.schema)
		err := m.Validate()
		if err == nil || !strings.Contains(err.Error(), "permissions.endpointFields") {
			t.Errorf("%s: expected an endpointFields error, got %v", tc.name, err)
		}
	}

	// A JSON Schema type may be a list of alternatives; the endpoint types
	// only need to be among them.
	accepted := endpointNotifier(`{"type":"object","properties":{"host":{"type":["string","null"]},"port":{"type":["integer","null"]}}}`)
	if err := accepted.Validate(); err != nil {
		t.Fatalf("type lists containing string/integer must be accepted: %v", err)
	}
}

func TestValidateEndpointFieldsRequiresNotifier(t *testing.T) {
	for _, kind := range []model.PluginKind{model.PluginCheck, model.PluginTheme} {
		m := endpointNotifier(`{"type":"object","properties":{"host":{"type":"string"},"port":{"type":"integer"}}}`)
		m.Kind = kind
		if kind == model.PluginTheme {
			// A theme must not carry a configSchema either, but endpointFields
			// on its own is already a rejection reason.
			m.ConfigSchema = nil
		}
		m.Permissions.Network = nil
		err := m.Validate()
		if err == nil || !strings.Contains(err.Error(), "permissions.endpointFields") {
			t.Errorf("kind %q with endpointFields: expected an endpointFields error, got %v", kind, err)
		}
	}
}

func TestValidateEndpointFieldsRejectsBadPropertyNames(t *testing.T) {
	for _, fields := range []*EndpointFields{
		{Host: "", Port: "port"},
		{Host: "host", Port: ""},
		{Host: "host", Port: "host"},
		{Host: "__proto__", Port: "port"},
		{Host: "1host", Port: "port"},
		{Host: "ho-st", Port: "port"},
		{Host: "host", Port: "port "},
		{Host: "host.name", Port: "port"},
	} {
		m := endpointNotifier(`{"type":"object","properties":{"host":{"type":"string"},"port":{"type":"integer"}}}`)
		m.Permissions.EndpointFields = fields
		err := m.Validate()
		if err == nil || !strings.Contains(err.Error(), "permissions.endpointFields") {
			t.Errorf("fields %+v: expected an endpointFields error, got %v", fields, err)
		}
	}
}

func TestValidEndpointHost(t *testing.T) {
	accepted := []string{
		"mail.example.test",
		"mail.example.test.", // a trailing dot is the DNS root, not a different host
		"localhost",
		"a-b.example.test",
		"192.0.2.25",
		"::1",
		"2001:db8::25",
		"xn--mnchen-3ya.example.test",
	}
	for _, host := range accepted {
		if !ValidEndpointHost(host) {
			t.Errorf("%q must be accepted", host)
		}
	}

	rejected := []string{
		"", " ", " mail.example.test", "mail.example.test ",
		"mail..example.test", ".mail.example.test", "mail.example.test..",
		"-mail.example.test", "mail-.example.test",
		"mail_example.test", "mail/example.test", "mail.test:25",
		"user@mail.test", "[::1]", "服务.example.test",
		strings.Repeat("a", 64) + ".test",
		"a." + strings.Repeat("a", 250) + ".test",
	}
	for _, host := range rejected {
		if ValidEndpointHost(host) {
			t.Errorf("%q must be rejected", host)
		}
	}
}

func TestEndpointFieldsResolve(t *testing.T) {
	fields := &EndpointFields{Host: "host", Port: "port"}

	host, port, err := fields.Resolve(json.RawMessage(`{"host":"Mail.Example.Test.","port":587}`))
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if host != "Mail.Example.Test" || port != 587 {
		t.Fatalf("Resolve = %q:%d, want Mail.Example.Test:587 (root dot trimmed)", host, port)
	}

	host, port, err = fields.Resolve(json.RawMessage(`{"host":"2001:db8::25","port":465}`))
	if err != nil || host != "2001:db8::25" || port != 465 {
		t.Fatalf("IPv6 Resolve = %q:%d, %v", host, port, err)
	}

	rejected := []struct {
		name string
		raw  string
	}{
		{"missing host", `{"port":587}`},
		{"missing port", `{"host":"mail.example.test"}`},
		{"host is a number", `{"host":42,"port":587}`},
		{"host has an underscore", `{"host":"mail_smtp.example.test","port":587}`},
		{"host is empty", `{"host":"","port":587}`},
		{"port is a string", `{"host":"mail.example.test","port":"587"}`},
		{"port is fractional", `{"host":"mail.example.test","port":58.7}`},
		{"port is zero", `{"host":"mail.example.test","port":0}`},
		{"port is negative", `{"host":"mail.example.test","port":-1}`},
		{"port is too large", `{"host":"mail.example.test","port":65536}`},
		{"config is not an object", `["mail.example.test",587]`},
		{"config is empty", ``},
	}
	for _, tc := range rejected {
		if _, _, err := fields.Resolve(json.RawMessage(tc.raw)); err == nil {
			t.Errorf("%s: expected an error", tc.name)
		}
	}

	var nilFields *EndpointFields
	if _, _, err := nilFields.Resolve(json.RawMessage(`{"host":"mail.example.test","port":587}`)); err == nil {
		t.Error("a nil EndpointFields must not resolve")
	}

	// The error names both the field and the offending value so the channel
	// form can show the administrator what they typed wrong.
	_, _, err = fields.Resolve(json.RawMessage(`{"host":"bad_host","port":587}`))
	if err == nil || !strings.Contains(err.Error(), `"host"`) || !strings.Contains(err.Error(), "bad_host") {
		t.Fatalf("error should name the field and value, got %v", err)
	}
	_, _, err = fields.Resolve(json.RawMessage(`{"host":"mail.example.test","port":70000}`))
	if err == nil || !strings.Contains(err.Error(), `"port"`) {
		t.Fatalf("port error should name the port field, got %v", err)
	}
}

func TestValidateRejectsBadID(t *testing.T) {
	for _, id := range []string{"", "DingTalk", "-leading", "with space", "under_score", "with.dot"} {
		m := notifier()
		m.ID = id
		err := m.Validate()
		if err == nil {
			t.Fatalf("id %q: expected an error", id)
		}
		if !strings.Contains(err.Error(), "id:") {
			t.Fatalf("id %q: error does not mention the field: %v", id, err)
		}
	}
}

func TestValidateRequiresNetworkForNotifier(t *testing.T) {
	m := notifier()
	m.Kind = model.PluginNotifier
	m.Permissions.Network = nil
	err := m.Validate()
	if err == nil || !strings.Contains(err.Error(), "permissions.network") {
		t.Fatalf("expected a permissions.network error, got %v", err)
	}
}

func TestValidateAllowsCheckWithoutNetwork(t *testing.T) {
	m := notifier()
	m.Kind = model.PluginCheck
	m.Permissions.Network = nil
	if err := m.Validate(); err != nil {
		t.Fatalf("a check plugin reaches the monitor target, not a declared host: %v", err)
	}
}

func TestValidateTimeoutCap(t *testing.T) {
	m := notifier()
	m.TimeoutMs = MaxTimeoutMs
	if err := m.Validate(); err != nil {
		t.Fatalf("timeout at the cap must be accepted: %v", err)
	}

	m.TimeoutMs = MaxTimeoutMs + 1
	err := m.Validate()
	if err == nil || !strings.Contains(err.Error(), "timeoutMs") {
		t.Fatalf("timeout above the cap must be rejected, got %v", err)
	}

	m.TimeoutMs = 0
	if got := m.Timeout().Milliseconds(); got != DefaultTimeoutMs {
		t.Fatalf("default timeout = %dms, want %dms", got, DefaultTimeoutMs)
	}
}

func TestValidateTheme(t *testing.T) {
	theme := Manifest{
		ID:             "midnight",
		Name:           "Midnight",
		Version:        "0.1.0",
		HostAPIVersion: "1.x",
		Kind:           model.PluginTheme,
	}
	if err := theme.Validate(); err != nil {
		t.Fatalf("theme without entry and configSchema must be valid: %v", err)
	}

	withEntry := theme
	withEntry.Entry = EntryFile
	if err := withEntry.Validate(); err == nil || !strings.Contains(err.Error(), "entry") {
		t.Fatalf("theme with an entry must be rejected, got %v", err)
	}

	withSchema := theme
	withSchema.ConfigSchema = json.RawMessage(`{"type":"object"}`)
	if err := withSchema.Validate(); err == nil || !strings.Contains(err.Error(), "configSchema") {
		t.Fatalf("theme with a configSchema must be rejected, got %v", err)
	}
}

func TestHostAPIVersionRange(t *testing.T) {
	// A minor bump must not strand a plugin that was written against the first
	// revision of the API: "^1.0.0" is what every published manifest declares.
	accepted := []string{"^1.0.0", "^" + HostAPIVersion, "1.x", ">=1.0.0 <2.0.0", HostAPIVersion, "~" + HostAPIVersion}
	for _, constraint := range accepted {
		m := notifier()
		m.HostAPIVersion = constraint
		if err := m.Validate(); err != nil {
			t.Errorf("hostApiVersion %q must be accepted: %v", constraint, err)
		}
	}

	rejected := []string{"^2.0.0", "2.x", ">=2.0.0", "0.9.0", "not-a-range", ""}
	for _, constraint := range rejected {
		m := notifier()
		m.HostAPIVersion = constraint
		if err := m.Validate(); err == nil {
			t.Errorf("hostApiVersion %q must be rejected", constraint)
		}
	}
}

func TestNetworkAllowed(t *testing.T) {
	m := Manifest{Permissions: Permissions{Network: []string{"oapi.dingtalk.com", "*.example.com"}}}

	allowed := []string{"oapi.dingtalk.com", "OAPI.DingTalk.com", "oapi.dingtalk.com.", "api.example.com", "a.b.example.com"}
	for _, host := range allowed {
		if !m.NetworkAllowed(host) {
			t.Errorf("%q must be allowed", host)
		}
	}

	denied := []string{
		"evil-oapi.dingtalk.com",
		"oapi.dingtalk.com.evil.test",
		"dingtalk.com",
		"example.com",
		"notexample.com",
		"evil.example.com.attacker.test",
		"",
	}
	for _, host := range denied {
		if m.NetworkAllowed(host) {
			t.Errorf("%q must be denied", host)
		}
	}
}

func TestValidateConfig(t *testing.T) {
	m := notifier()
	if err := m.ValidateConfig(json.RawMessage(`{"token":"abc"}`)); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if err := m.ValidateConfig(json.RawMessage(`{}`)); err == nil {
		t.Fatal("config without the required token must be rejected")
	}
	if err := m.ValidateConfig(json.RawMessage(`not json`)); err == nil {
		t.Fatal("invalid JSON must be rejected")
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	write(FileName, `{"id":"ok","name":"OK","version":"1.0.0","hostApiVersion":"^1.0.0","kind":"theme"}`)
	m, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if m.ID != "ok" || m.Kind != model.PluginTheme {
		t.Fatalf("unexpected manifest: %+v", m)
	}

	write(FileName, `{"id":"ok","kind":"theme","typo":true}`)
	if _, err := Load(dir); err == nil {
		t.Fatal("an unknown field must be rejected")
	}

	write(FileName, strings.Repeat(" ", MaxSizeBytes+1))
	if _, err := Load(dir); err == nil {
		t.Fatal("an oversized manifest must be rejected")
	}
}

func TestLoadIgnoresOnlyDocumentedKeys(t *testing.T) {
	dir := t.TempDir()
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, FileName), []byte(body), 0o600); err != nil {
			t.Fatalf("write manifest: %v", err)
		}
	}

	// A display-only table on a plugin this host predates still loads, with every
	// field the host knows parsed as usual.
	write(`{"id":"old","name":"Old","version":"1.0.0","hostApiVersion":"^1.0.0","kind":"notifier",
		"entry":"index.js","permissions":{"network":["api.example.com"]},
		"configSchema":{"type":"object","properties":{"token":{"type":"string"}}},
		"i18n":{"zh":{"name":"旧插件","config":{"token":{"title":"令牌"}}}}}`)
	m, err := Load(dir)
	if err != nil {
		t.Fatalf("i18n must be tolerated: %v", err)
	}
	if m.ID != "old" || m.Name != "Old" || len(m.Permissions.Network) != 1 || len(m.ConfigSchema) == 0 {
		t.Fatalf("the rest of the manifest was not parsed: %+v", m)
	}

	// Tolerance is key-by-key, not a blanket allowance: a typo that would silently
	// drop a permission has to fail the load even beside an i18n table.
	write(`{"id":"old","kind":"notifier","i18n":{"zh":{"name":"x"}},"permissions":{"netwek":["api.example.com"]}}`)
	if _, err := Load(dir); err == nil {
		t.Fatal("a typo nested in permissions must be rejected")
	}

	// Only i18n is ignorable.
	write(`{"id":"old","kind":"notifier","i18n":{"zh":{}},"translations":{"zh":{}}}`)
	if _, err := Load(dir); err == nil {
		t.Fatal("an unknown field beside i18n must be rejected")
	}
}

func TestValidateRejectsMalformedHostEntry(t *testing.T) {
	for _, entry := range []string{"https://oapi.dingtalk.com", "oapi.dingtalk.com:443", "a/b", "*.*.example.com", " "} {
		m := notifier()
		m.Permissions.Network = []string{entry}
		if err := m.Validate(); err == nil {
			t.Errorf("whitelist entry %q must be rejected", entry)
		}
	}
}
