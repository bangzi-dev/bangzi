package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// schemaCache memoises compiled plugin config schemas. A plugin's schema only
// changes when the plugin is installed or upgraded, and the cache is keyed by
// the schema bytes so a new version simply misses.
type schemaCache struct {
	mu      sync.Mutex
	entries map[string]*jsonschema.Schema
}

func newSchemaCache() *schemaCache {
	return &schemaCache{entries: make(map[string]*jsonschema.Schema)}
}

func (c *schemaCache) compile(raw json.RawMessage) (*jsonschema.Schema, error) {
	key := string(raw)

	c.mu.Lock()
	cached, ok := c.entries[key]
	c.mu.Unlock()
	if ok {
		return cached, nil
	}

	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("parse config schema: %w", err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("config.schema.json", doc); err != nil {
		return nil, fmt.Errorf("register config schema: %w", err)
	}
	compiled, err := compiler.Compile("config.schema.json")
	if err != nil {
		return nil, fmt.Errorf("compile config schema: %w", err)
	}

	c.mu.Lock()
	c.entries[key] = compiled
	c.mu.Unlock()
	return compiled, nil
}

// validateAgainstSchema checks a plugin configuration document against the
// plugin's declared configSchema. An empty schema accepts anything.
func validateAgainstSchema(schema, config json.RawMessage) error {
	if len(bytes.TrimSpace(schema)) == 0 {
		return nil
	}
	compiled, err := schemas.compile(schema)
	if err != nil {
		return err
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(config))
	if err != nil {
		return fmt.Errorf("parse configuration: %w", err)
	}
	if err := compiled.Validate(instance); err != nil {
		return fmt.Errorf("configuration does not match the plugin schema: %w", err)
	}
	return nil
}

var schemas = newSchemaCache()
