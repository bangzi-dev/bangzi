package market

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

// The console shows an entry's declared permissions before installation, so
// the field name matters twice: the index author's "permissions" must decode,
// and an entry that declares nothing must not grow an empty list on the way
// out (the client distinguishes "undeclared" from "declared none").
func TestIndexKeepsDeclaredPermissions(t *testing.T) {
	const registry = `{
		"version": 2,
		"plugins": [{
			"id": "dingtalk",
			"name": "DingTalk",
			"version": "1.1.0",
			"permissions": ["oapi.example.com"]
		}, {
			"id": "bark",
			"name": "Bark",
			"version": "1.0.0"
		}]
	}`

	var index Index
	if err := json.Unmarshal([]byte(registry), &index); err != nil {
		t.Fatalf("decode index: %v", err)
	}

	entry, ok := index.Find("dingtalk")
	if !ok {
		t.Fatal("the indexed plugin is missing")
	}
	if want := []string{"oapi.example.com"}; !reflect.DeepEqual(entry.Permissions, want) {
		t.Errorf("permissions = %v, want %v", entry.Permissions, want)
	}

	bark, ok := index.Find("bark")
	if !ok {
		t.Fatal("the second plugin is missing")
	}
	if len(bark.Permissions) != 0 {
		t.Errorf("a plugin that declares nothing must carry none, got %v", bark.Permissions)
	}
	payload, err := json.Marshal(bark)
	if err != nil {
		t.Fatalf("encode entry: %v", err)
	}
	if bytes.Contains(payload, []byte(`"permissions"`)) {
		t.Errorf("an entry with no declaration must omit the key, got %s", payload)
	}
}
