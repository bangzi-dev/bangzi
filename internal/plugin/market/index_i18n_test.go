package market

import (
	"bytes"
	"encoding/json"
	"testing"
)

// Nothing in the host reads the table, so the only thing that can go wrong is the
// field name: an index decoded under a key an author does not write loses every
// localized label on the market page, in silence.
func TestIndexKeepsLocalizedLabels(t *testing.T) {
	const registry = `{
		"version": 1,
		"plugins": [{
			"id": "dingtalk",
			"name": "DingTalk Group Robot",
			"version": "1.1.0",
			"i18n": {"zh": {"name": "钉钉群机器人", "config": {"secret": {"title": "加签密钥"}}}}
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
	for _, want := range []string{`"zh"`, `"钉钉群机器人"`, `"加签密钥"`} {
		if !bytes.Contains(entry.I18n, []byte(want)) {
			t.Errorf("i18n lost %s, decoded as %s", want, entry.I18n)
		}
	}

	// A plugin with no table must not acquire one on the way through: the console
	// distinguishes an absent field from an empty object.
	bark, ok := index.Find("bark")
	if !ok {
		t.Fatal("the second plugin is missing")
	}
	if len(bark.I18n) != 0 {
		t.Errorf("a plugin without a table must carry none, got %s", bark.I18n)
	}
	payload, err := json.Marshal(bark)
	if err != nil {
		t.Fatalf("encode entry: %v", err)
	}
	if bytes.Contains(payload, []byte("i18n")) {
		t.Errorf("an entry with no table must omit the key, got %s", payload)
	}
}
