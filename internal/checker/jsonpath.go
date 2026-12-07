package checker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// evalJSONPath resolves a dot-notation path with numeric array indices against
// a decoded JSON document; an optional leading "$." is accepted.
func evalJSONPath(doc any, path string) (any, error) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(path), "$")
	trimmed = strings.TrimPrefix(trimmed, ".")
	if trimmed == "" {
		return doc, nil
	}

	cur := doc
	for _, seg := range strings.Split(trimmed, ".") {
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[seg]
			if !ok {
				return nil, fmt.Errorf("key %q not found", seg)
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, fmt.Errorf("index %q out of range (array has %d elements)", seg, len(node))
			}
			cur = node[idx]
		default:
			return nil, fmt.Errorf("segment %q cannot be applied to a scalar", seg)
		}
	}
	return cur, nil
}

// decodeJSON preserves numbers as text so comparisons match the JSON source.
func decodeJSON(body []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func jsonValueString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case json.Number:
		return t.String()
	case nil:
		return "null"
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return fmt.Sprintf("%v", t)
		}
		return string(b)
	}
}
