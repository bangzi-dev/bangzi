package secrets

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func TestRedactorMasksMessagesAndAttributes(t *testing.T) {
	var out bytes.Buffer
	redactor := NewRedactor()
	redactor.Add("hunter2", "short")
	logger := slog.New(redactor.Handler(slog.NewJSONHandler(&out, nil)))

	logger.Warn("connecting with password hunter2", "token", "prefix-hunter2-suffix", "attempts", 2)

	line := out.String()
	if strings.Contains(line, "hunter2") {
		t.Fatalf("secret leaked: %s", line)
	}
	if !strings.Contains(line, mask) || !strings.Contains(line, `"attempts":2`) {
		t.Fatalf("unexpected output: %s", line)
	}
	if strings.Contains(line, "short") {
		t.Fatalf("a value shorter than the minimum must not be masked: %s", line)
	}
}

func TestRedactorMasksTheLongestValueFirst(t *testing.T) {
	redactor := NewRedactor()
	redactor.Add("secret", "secret-value")
	if got := redactor.String("token=secret-value"); got != "token="+mask {
		t.Fatalf("got %q", got)
	}
}

func TestRedactorMasksGroupAttributes(t *testing.T) {
	var out bytes.Buffer
	redactor := NewRedactor()
	redactor.Add("hunter2")
	logger := slog.New(redactor.Handler(slog.NewJSONHandler(&out, nil)))

	logger.Info("call", slog.Group("config", "password", "hunter2"))

	if strings.Contains(out.String(), "hunter2") {
		t.Fatalf("secret leaked: %s", out.String())
	}
}

func TestConfigValuesCollectsSecretValuesOnly(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"host":{"type":"string"},"password":{"type":"string","format":"password"},"auth":{"type":"object","properties":{"pass":{"type":"string","writeOnly":true}}}}}`)
	config := json.RawMessage(`{"host":"127.0.0.1","password":"hunter2","auth":{"pass":"s3cret","user":"ops"}}`)

	values := ConfigValues(schema, config)
	if len(values) != 2 {
		t.Fatalf("values = %v", values)
	}
	joined := strings.Join(values, ",")
	if !strings.Contains(joined, "hunter2") || !strings.Contains(joined, "s3cret") || strings.Contains(joined, "127.0.0.1") {
		t.Fatalf("values = %v", values)
	}

	if got := ConfigValues(schema, json.RawMessage(`not json`)); got != nil {
		t.Fatalf("invalid config = %v", got)
	}
	if got := ConfigValues(nil, config); got != nil {
		t.Fatalf("no schema = %v", got)
	}
}
