package checker

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// statusExpectation is the set of HTTP status codes a check accepts.
//
// The web form submits a single string such as "200", "200-299" or
// "200,204", while the API also accepts a JSON array of codes, so both shapes
// decode into the same value.
type statusExpectation struct {
	set    bool
	ranges [][2]int
}

func (e *statusExpectation) UnmarshalJSON(raw []byte) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}

	switch trimmed[0] {
	case '[':
		var codes []int
		if err := json.Unmarshal(raw, &codes); err != nil {
			return fmt.Errorf("expectedStatus: %w", err)
		}
		for _, code := range codes {
			e.add(code, code)
		}
		return nil
	case '"':
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return fmt.Errorf("expectedStatus: %w", err)
		}
		return e.parseText(text)
	default:
		var code int
		if err := json.Unmarshal(raw, &code); err != nil {
			return fmt.Errorf("expectedStatus: %w", err)
		}
		e.add(code, code)
		return nil
	}
}

func (e *statusExpectation) parseText(text string) error {
	for _, token := range strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	}) {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		low, high, found := strings.Cut(token, "-")
		if !found {
			code, err := strconv.Atoi(token)
			if err != nil {
				return fmt.Errorf("expectedStatus: %q is not a status code", token)
			}
			e.add(code, code)
			continue
		}
		from, err := strconv.Atoi(strings.TrimSpace(low))
		if err != nil {
			return fmt.Errorf("expectedStatus: %q is not a status range", token)
		}
		to, err := strconv.Atoi(strings.TrimSpace(high))
		if err != nil {
			return fmt.Errorf("expectedStatus: %q is not a status range", token)
		}
		if to < from {
			return fmt.Errorf("expectedStatus: range %q is inverted", token)
		}
		e.add(from, to)
	}
	return nil
}

func (e *statusExpectation) add(from, to int) {
	e.set = true
	e.ranges = append(e.ranges, [2]int{from, to})
}

// matches reports whether a status code is acceptable. An unset expectation
// accepts any 2xx, which is what an operator who configured nothing expects.
func (e statusExpectation) matches(code int) bool {
	if !e.set {
		return code >= 200 && code <= 299
	}
	for _, r := range e.ranges {
		if code >= r[0] && code <= r[1] {
			return true
		}
	}
	return false
}

func (e statusExpectation) label() string {
	if !e.set {
		return "2xx"
	}
	parts := make([]string, 0, len(e.ranges))
	for _, r := range e.ranges {
		if r[0] == r[1] {
			parts = append(parts, strconv.Itoa(r[0]))
			continue
		}
		parts = append(parts, fmt.Sprintf("%d-%d", r[0], r[1]))
	}
	return strings.Join(parts, ", ")
}
