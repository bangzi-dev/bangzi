package server

import (
	"net/http"
	"strings"
	"testing"
)

// A channel for an endpoint-scoped plugin is validated against the endpoint
// the manifest declares, on top of the config schema: the host must be a
// usable endpoint host and the port an integer in range.
func TestChannelEndpointValidation(t *testing.T) {
	s, _ := newSecretTestServer(t, testKey())

	accepted := []string{
		`{"name":"mail","type":"plugin","pluginId":"smtp-notifier","config":{"host":"mail.example.test","port":587}}`,
		`{"name":"mail","type":"plugin","pluginId":"smtp-notifier","config":{"host":"mail.example.test.","port":587}}`,
		`{"name":"mail","type":"plugin","pluginId":"smtp-notifier","config":{"host":"192.0.2.25","port":465}}`,
		`{"name":"mail","type":"plugin","pluginId":"smtp-notifier","config":{"host":"2001:db8::25","port":465}}`,
	}
	for _, body := range accepted {
		rec := do(t, s.handleCreateChannel, http.MethodPost, "/api/v1/channels", body)
		if rec.Code != http.StatusCreated {
			t.Errorf("valid endpoint config %s: status %d body %s", body, rec.Code, rec.Body.String())
		}
	}

	rejected := []struct {
		name  string
		body  string
		field string
		value string
	}{
		{"underscore host", `{"name":"mail","type":"plugin","pluginId":"smtp-notifier","config":{"host":"mail_smtp.example.test","port":587}}`, "host", "mail_smtp.example.test"},
		{"host with port", `{"name":"mail","type":"plugin","pluginId":"smtp-notifier","config":{"host":"mail.example.test:587","port":587}}`, "host", "mail.example.test:587"},
		{"empty host", `{"name":"mail","type":"plugin","pluginId":"smtp-notifier","config":{"host":"","port":587}}`, "host", ""},
		{"missing host", `{"name":"mail","type":"plugin","pluginId":"smtp-notifier","config":{"port":587}}`, "host", ""},
		{"missing port", `{"name":"mail","type":"plugin","pluginId":"smtp-notifier","config":{"host":"mail.example.test"}}`, "port", ""},
	}
	for _, tc := range rejected {
		rec := do(t, s.handleCreateChannel, http.MethodPost, "/api/v1/channels", tc.body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d body %s, want 400", tc.name, rec.Code, rec.Body.String())
			continue
		}
		// The message must tell the administrator which field is wrong and,
		// where they entered a value, show it back.
		if !strings.Contains(rec.Body.String(), tc.field) {
			t.Errorf("%s: error %q should name the %s field", tc.name, rec.Body.String(), tc.field)
		}
		if tc.value != "" && !strings.Contains(rec.Body.String(), tc.value) {
			t.Errorf("%s: error %q should mention %q", tc.name, rec.Body.String(), tc.value)
		}
	}
}
