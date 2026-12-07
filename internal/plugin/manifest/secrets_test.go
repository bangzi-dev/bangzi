package manifest

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func TestSecretPathsFindsNestedAndReferencedFields(t *testing.T) {
	schema := json.RawMessage(`{
		"type": "object",
		"properties": {
			"url": {"type": "string"},
			"accessToken": {"type": "string", "format": "password"},
			"auth": {
				"type": "object",
				"properties": {
					"user": {"type": "string"},
					"pass": {"type": "string", "writeOnly": true}
				}
			},
			"tls": {"$ref": "#/$defs/tls"}
		},
		"$defs": {
			"tls": {
				"type": "object",
				"properties": {"key": {"type": "string", "format": "password"}}
			}
		}
	}`)

	got := SecretPaths(schema)
	want := []string{"accessToken", "auth.pass", "tls.key"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SecretPaths = %v, want %v", got, want)
	}
}

func TestSecretPathsIgnoresArraysAndBadSchemas(t *testing.T) {
	if got := SecretPaths(json.RawMessage(`{"properties":{"tokens":{"type":"array","items":{"type":"string","format":"password"}}}}`)); got != nil {
		t.Fatalf("SecretPaths = %v, want nil for a secret inside an array", got)
	}
	if got := SecretPaths(json.RawMessage(`not json`)); got != nil {
		t.Fatalf("SecretPaths = %v, want nil for an unparsable schema", got)
	}
	if got := SecretPaths(nil); got != nil {
		t.Fatalf("SecretPaths = %v, want nil for an empty schema", got)
	}
}

func TestSecretPathsStopsAtRecursiveReference(t *testing.T) {
	schema := json.RawMessage(`{
		"type": "object",
		"properties": {"node": {"$ref": "#/$defs/node"}},
		"$defs": {"node": {"type": "object", "properties": {"secret": {"format": "password"}, "child": {"$ref": "#/$defs/node"}}}}
	}`)
	if got := SecretPaths(schema); !reflect.DeepEqual(got, []string{"node.secret"}) {
		t.Fatalf("SecretPaths = %v, want [node.secret]", got)
	}
}

func TestValidateRejectsSecretInsideArray(t *testing.T) {
	m := notifier()
	m.ConfigSchema = json.RawMessage(`{"type":"object","properties":{"tokens":{"type":"array","items":{"type":"object","properties":{"value":{"type":"string","format":"password"}}}}}}`)
	err := m.Validate()
	if err == nil || !strings.Contains(err.Error(), "secret fields inside arrays") {
		t.Fatalf("Validate = %v, want a secret-inside-array error", err)
	}
}

func TestValidateAcceptsSecretInObject(t *testing.T) {
	m := notifier()
	m.Kind = model.PluginCheck
	m.Permissions = Permissions{}
	m.ConfigSchema = json.RawMessage(`{"type":"object","properties":{"password":{"type":"string","format":"password"}}}`)
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestTakePathsRemovesOnlyPresentPaths(t *testing.T) {
	doc := map[string]any{
		"url":  "https://example.com",
		"auth": map[string]any{"user": "ops", "pass": "hunter2"},
		"port": float64(6379),
	}
	public, found := TakePaths(doc, []string{"auth.pass", "accessToken", "auth.user.missing"})

	if !reflect.DeepEqual(found, map[string]any{"auth.pass": "hunter2"}) {
		t.Fatalf("found = %v, want only auth.pass", found)
	}
	want := map[string]any{"url": "https://example.com", "auth": map[string]any{"user": "ops"}, "port": float64(6379)}
	if !reflect.DeepEqual(public, want) {
		t.Fatalf("public = %v, want %v", public, want)
	}
}

func TestTakePathsKeepsNonObjectParents(t *testing.T) {
	doc := map[string]any{"auth": "not-an-object"}
	public, found := TakePaths(doc, []string{"auth.pass"})
	if len(found) != 0 {
		t.Fatalf("found = %v, want nothing", found)
	}
	if !reflect.DeepEqual(public, doc) {
		t.Fatalf("public = %v, want the document untouched", public)
	}
}

func TestMergeSecretsRoundTrip(t *testing.T) {
	doc := map[string]any{"url": "https://example.com", "auth": map[string]any{"user": "ops"}}
	merged := MergeSecrets(doc, map[string]string{"auth.pass": "hunter2", "accessToken": "t-1"})

	want := map[string]any{
		"url":         "https://example.com",
		"auth":        map[string]any{"user": "ops", "pass": "hunter2"},
		"accessToken": "t-1",
	}
	if !reflect.DeepEqual(merged, want) {
		t.Fatalf("MergeSecrets = %v, want %v", merged, want)
	}
}

func TestMergeSecretsCreatesMissingParents(t *testing.T) {
	merged := MergeSecrets(nil, map[string]string{"a.b.c": "v"})
	if !reflect.DeepEqual(merged, map[string]any{"a": map[string]any{"b": map[string]any{"c": "v"}}}) {
		t.Fatalf("MergeSecrets = %v", merged)
	}
}
