// Package manifest parses and validates the manifest.json of a plugin.
package manifest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/bangzi-dev/bangzi/internal/model"
)

const (
	// FileName is the manifest file inside a plugin directory.
	FileName = "manifest.json"
	// EntryFile is the only entry point a plugin may declare, so no plugin-controlled path is ever resolved.
	EntryFile = "index.js"
	// HostAPIVersion is the host API version this build implements. A new host
	// API is a minor bump: every published plugin declares "^1.0.0", which stays
	// satisfied, while a plugin that pinned an exact minor would stop loading.
	// 1.2.0 added host.net conn.startTls and host.crypto.rsaEncrypt.
	// 1.3.0 added permissions.endpointFields (TCP to an operator-configured endpoint).
	HostAPIVersion = "1.3.0"
	// DefaultTimeoutMs applies when a manifest omits timeoutMs.
	DefaultTimeoutMs = 10000
	// MaxTimeoutMs is the hard ceiling for one plugin call.
	MaxTimeoutMs = 30000
	// MaxSizeBytes bounds the manifest read so a hostile file cannot exhaust the host.
	MaxSizeBytes = 1 << 20
)

// MaxIDBytes bounds a plugin id. The id is used as a directory name, so an
// installation that accepted a longer one would be invisible to the scan that
// rebuilds the plugin list.
const MaxIDBytes = 64

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Permissions lists the host capabilities a plugin asks for.
type Permissions struct {
	// Network is the hostname whitelist; an empty list denies all egress.
	Network        []string        `json:"network"`
	EndpointFields *EndpointFields `json:"endpointFields,omitempty"`
}

type EndpointFields struct {
	Host string `json:"host"`
	Port string `json:"port"`
}

// Manifest is the parsed manifest.json of a plugin.
type Manifest struct {
	ID             string           `json:"id"`
	Name           string           `json:"name"`
	Version        string           `json:"version"`
	HostAPIVersion string           `json:"hostApiVersion"`
	Kind           model.PluginKind `json:"kind"`
	Description    string           `json:"description,omitempty"`
	Author         string           `json:"author,omitempty"`
	Homepage       string           `json:"homepage,omitempty"`
	// Icon is a package-relative path to the plugin's icon, e.g. "icon.svg".
	// A plugin that omits it and ships a root icon.<ext> (or the legacy
	// logo.<ext>) is still shown with that file, which is why a notifier or
	// check needs no manifest change to carry its icon.
	Icon         string          `json:"icon,omitempty"`
	Entry        string          `json:"entry,omitempty"`
	Permissions  Permissions     `json:"permissions"`
	ConfigSchema json.RawMessage `json:"configSchema,omitempty"`
	TimeoutMs    int             `json:"timeoutMs,omitempty"`
}

var configPropertyPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

func validConfigProperty(name string) bool { return configPropertyPattern.MatchString(name) }

// FieldError is one validation problem, addressed by its manifest field.
type FieldError struct {
	Field   string
	Problem string
}

func (e FieldError) Error() string { return e.Field + ": " + e.Problem }

// ignorableFields lists the manifest keys the contract defines as display metadata.
// A host that does not implement one can skip it and still run the plugin exactly as
// its author meant, so such a key is tolerated instead of refused.
//
// That is also the rule for adding to it: a key belongs here only when its absence
// has a defined fallback. Anything that changes what a plugin may do — a permission,
// an entry, a timeout, a capability — has to be parsed by the struct or fail the
// load, because ignoring one would install a plugin that does not mean what it says.
//
// i18n is the first member: the console reads the table out of the manifest bytes it
// already receives, so the host neither models it nor validates it, and a build that
// predates the field shows the English root fields instead of refusing the plugin.
var ignorableFields = map[string]struct{}{
	"i18n": {},
}

// decode parses manifest bytes, refusing every field the host does not know except
// those ignorableFields declares safe to skip.
//
// The strictness is deliberate — an unknown field is nearly always a typo that would
// otherwise silently disable a permission or a timeout — and it is kept by removing
// the ignorable keys and decoding what remains, rather than by loosening the decoder.
// That way a typo nested inside permissions still fails the load.
func decode(raw []byte) (Manifest, error) {
	body := raw
	if doc := topLevel(raw); hasIgnorable(doc) {
		kept := make(map[string]json.RawMessage, len(doc))
		for key, value := range doc {
			if _, skip := ignorableFields[key]; !skip {
				kept[key] = value
			}
		}
		var err error
		if body, err = json.Marshal(kept); err != nil {
			return Manifest{}, fmt.Errorf("manifest: %s: %w", FileName, err)
		}
	}

	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("manifest: parse %s: %w", FileName, err)
	}
	return m, nil
}

// topLevel reports the keys of a JSON object, or nil for anything that is not one, so
// the struct decoder stays the one that says what the file actually is.
func topLevel(raw []byte) map[string]json.RawMessage {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	return doc
}

func hasIgnorable(doc map[string]json.RawMessage) bool {
	for key := range doc {
		if _, ok := ignorableFields[key]; ok {
			return true
		}
	}
	return false
}

// ValidID reports whether id can be used as a plugin directory name. Callers
// that build a path from an id that came from outside the host need this
// before they touch the filesystem.
func ValidID(id string) bool {
	if id == "" || len(id) > MaxIDBytes {
		return false
	}
	return idPattern.MatchString(id)
}

// Load reads and parses dir/manifest.json without validating it; dir always comes from the host.
func Load(dir string) (Manifest, error) {
	path := filepath.Join(dir, FileName)
	f, err := os.Open(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("manifest: open %s: %w", path, err)
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, MaxSizeBytes+1))
	if err != nil {
		return Manifest{}, fmt.Errorf("manifest: read %s: %w", path, err)
	}
	if len(raw) > MaxSizeBytes {
		return Manifest{}, fmt.Errorf("manifest: %s exceeds %d bytes", FileName, MaxSizeBytes)
	}

	return decode(raw)
}

// Validate reports every field that violates the manifest contract.
func (m Manifest) Validate() error {
	var errs []error
	add := func(field, problem string) { errs = append(errs, FieldError{Field: field, Problem: problem}) }

	if m.ID == "" {
		add("id", "is required")
	} else if !ValidID(m.ID) {
		add("id", fmt.Sprintf("%q must match %s and be at most %d bytes", m.ID, idPattern, MaxIDBytes))
	}
	if m.Name == "" {
		add("name", "is required")
	}
	if m.Version == "" {
		add("version", "is required")
	} else if _, err := semver.StrictNewVersion(m.Version); err != nil {
		add("version", fmt.Sprintf("%q is not a semver version: %v", m.Version, err))
	}
	if m.HostAPIVersion == "" {
		add("hostApiVersion", "is required")
	} else if err := checkHostAPI(m.HostAPIVersion); err != nil {
		add("hostApiVersion", err.Error())
	}

	switch m.Kind {
	case model.PluginNotifier, model.PluginCheck:
		if m.Entry == "" {
			add("entry", fmt.Sprintf("is required for kind %q", m.Kind))
		} else if m.Entry != EntryFile {
			add("entry", fmt.Sprintf("must be %q, got %q", EntryFile, m.Entry))
		}
		// A notifier calls a fixed third-party API, so it must declare the
		// hosts. A check plugin instead talks to whatever the operator
		// configured as the monitor target, which no manifest can enumerate;
		// the host restricts those connections to that target instead.
		if m.Kind == model.PluginNotifier && len(m.Permissions.Network) == 0 && m.Permissions.EndpointFields == nil {
			add("permissions.network", fmt.Sprintf("must list at least one hostname for kind %q or declare endpointFields", m.Kind))
		}
		if len(m.ConfigSchema) == 0 {
			add("configSchema", fmt.Sprintf("is required for kind %q", m.Kind))
		} else if _, err := compileSchema(m.ConfigSchema); err != nil {
			add("configSchema", err.Error())
		} else {
			// enumLabels are display-only option labels; a label for a value
			// the enum does not declare can only be a typo and would drop in
			// silence at render time, so it fails the load like secrets do.
			// Independent of the secret check below: Validate reports every
			// violation, not just the first kind it finds.
			if problems := enumLabelProblems(m.ConfigSchema); len(problems) > 0 {
				add("configSchema", strings.Join(problems, "; "))
			}
			if problems := conditionalFieldProblems(m.ConfigSchema); len(problems) > 0 {
				add("configSchema", strings.Join(problems, "; "))
			}
			if paths := secretPathsUnderArrays(m.ConfigSchema); len(paths) > 0 {
				// A stored secret is addressed by its dotted path, which has no
				// stable meaning once array items are reordered or removed.
				add("configSchema", fmt.Sprintf("secret fields inside arrays are not supported: %s", strings.Join(paths, ", ")))
			}
		}
	case model.PluginTheme:
		if m.Entry != "" {
			add("entry", fmt.Sprintf("must be absent for kind %q", m.Kind))
		}
		if len(m.ConfigSchema) > 0 {
			add("configSchema", fmt.Sprintf("must be absent for kind %q", m.Kind))
		}
		if len(m.Permissions.Network) > 0 {
			add("permissions.network", fmt.Sprintf("must be empty for kind %q", m.Kind))
		}
	case "":
		add("kind", "is required")
	default:
		add("kind", fmt.Sprintf("%q must be one of notifier, check, theme", m.Kind))
	}

	// Endpoint-scoped access is checked outside the kind switch so no kind
	// can slip past it: only a notifier may declare it, never combined with
	// the static whitelist, and the named fields must be declared in the
	// config schema with the shapes Resolve reads.
	if m.Permissions.EndpointFields != nil {
		f := m.Permissions.EndpointFields
		if len(m.Permissions.Network) > 0 {
			add("permissions.endpointFields", "cannot be combined with permissions.network")
		}
		if m.Kind != model.PluginNotifier || !validConfigProperty(f.Host) || !validConfigProperty(f.Port) || f.Host == f.Port {
			add("permissions.endpointFields", "requires a notifier and distinct top-level config property names")
		} else if problem := endpointSchemaProblem(m.ConfigSchema, f); problem != "" {
			add("permissions.endpointFields", problem)
		}
	}

	for _, entry := range m.Permissions.Network {
		if err := validateHostEntry(entry); err != nil {
			add("permissions.network", err.Error())
		}
	}

	switch {
	case m.TimeoutMs < 0:
		add("timeoutMs", "must not be negative")
	case m.TimeoutMs > MaxTimeoutMs:
		add("timeoutMs", fmt.Sprintf("%d exceeds the hard cap of %d", m.TimeoutMs, MaxTimeoutMs))
	}

	if err := ValidateIconPath(m.Icon); err != nil {
		add("icon", err.Error())
	}

	if len(errs) > 0 {
		return fmt.Errorf("manifest: invalid: %w", errors.Join(errs...))
	}
	return nil
}

// ValidateConfig checks a plugin configuration document against configSchema, if any.
func (m Manifest) ValidateConfig(raw json.RawMessage) error {
	if len(m.ConfigSchema) == 0 {
		return nil
	}
	sch, err := compileSchema(m.ConfigSchema)
	if err != nil {
		return fmt.Errorf("manifest: configSchema: %w", err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("{}")
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("manifest: config is not valid JSON: %w", err)
	}
	if err := sch.Validate(inst); err != nil {
		return fmt.Errorf("manifest: config does not match configSchema: %w", err)
	}
	return nil
}

// NetworkAllowed matches exactly, or on a label boundary for "*.example.com", so evil-oapi.dingtalk.com never matches oapi.dingtalk.com.
func (m Manifest) NetworkAllowed(host string) bool {
	return Allowed(m.Permissions.Network, host)
}

// Allowed applies the whitelist matching rules to a bare hostname list.
func Allowed(whitelist []string, host string) bool {
	host = normalizeHost(host)
	if host == "" {
		return false
	}
	for _, entry := range whitelist {
		entry = normalizeHost(entry)
		if entry == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(entry, "*."); ok {
			if rest != "" && strings.HasSuffix(host, "."+rest) && len(host) > len(rest)+1 {
				return true
			}
			continue
		}
		if host == entry {
			return true
		}
	}
	return false
}

// Timeout is the effective per-call budget of the plugin.
func (m Manifest) Timeout() time.Duration {
	ms := m.TimeoutMs
	if ms <= 0 {
		ms = DefaultTimeoutMs
	}
	if ms > MaxTimeoutMs {
		ms = MaxTimeoutMs
	}
	return time.Duration(ms) * time.Millisecond
}

func checkHostAPI(constraint string) error {
	c, err := semver.NewConstraint(constraint)
	if err != nil {
		return fmt.Errorf("%q is not a semver range: %v", constraint, err)
	}
	host, err := semver.NewVersion(HostAPIVersion)
	if err != nil {
		return fmt.Errorf("host api version %q is invalid: %v", HostAPIVersion, err)
	}
	if !c.Check(host) {
		return fmt.Errorf("%q does not accept host api version %s", constraint, HostAPIVersion)
	}
	return nil
}

func compileSchema(raw json.RawMessage) (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("not valid JSON: %w", err)
	}
	if _, ok := doc.(map[string]any); !ok {
		return nil, errors.New("must be a JSON object")
	}
	// A fixed resource name keeps a plugin-supplied $ref away from the network and the filesystem.
	const res = "config.schema.json"
	c := jsonschema.NewCompiler()
	if err := c.AddResource(res, doc); err != nil {
		return nil, err
	}
	sch, err := c.Compile(res)
	if err != nil {
		return nil, fmt.Errorf("not a valid JSON Schema: %w", err)
	}
	return sch, nil
}

// maxEnumLabelLength bounds one option label: a dropdown entry, not a sentence.
const maxEnumLabelLength = 80

// enumLabelProblems reports every malformed enumLabels table in the schema.
// Stored enum values are configuration data and never change; labels only
// rename how an option reads, in the schema's own language or a locale's.
// The walk follows schema structure (properties, items, combinators, $defs)
// and never descends into data payloads (default, const, examples, enum
// values) or into the enumLabels table itself, so an enum value or property
// literally named "enumLabels" is an ordinary value, not a false positive.
func enumLabelProblems(raw json.RawMessage) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil
	}
	var problems []string
	var walk func(node any, where string)
	walk = func(node any, where string) {
		obj, ok := node.(map[string]any)
		if !ok {
			return
		}
		if labels, present := obj["enumLabels"]; present {
			problems = append(problems, enumLabelsProblem(labels, obj, where)...)
		}
		if props, ok := obj["properties"].(map[string]any); ok {
			for _, name := range sortedKeys(props) {
				walk(props[name], where+".properties."+name)
			}
		}
		if patterns, ok := obj["patternProperties"].(map[string]any); ok {
			for _, name := range sortedKeys(patterns) {
				walk(patterns[name], where+".patternProperties."+name)
			}
		}
		if items, ok := obj["items"]; ok {
			walk(items, where+".items")
		}
		if extra, ok := obj["additionalProperties"]; ok {
			walk(extra, where+".additionalProperties")
		}
		for _, key := range []string{"allOf", "anyOf", "oneOf", "prefixItems"} {
			if list, ok := obj[key].([]any); ok {
				for i, child := range list {
					walk(child, fmt.Sprintf("%s.%s[%d]", where, key, i))
				}
			}
		}
		for _, key := range []string{"$defs", "definitions"} {
			if defs, ok := obj[key].(map[string]any); ok {
				for _, name := range sortedKeys(defs) {
					walk(defs[name], where+"."+key+"."+name)
				}
			}
		}
		if not, ok := obj["not"]; ok {
			walk(not, where+".not")
		}
	}
	walk(doc, "")
	for i := range problems {
		problems[i] = strings.TrimPrefix(problems[i], ".")
	}
	if len(problems) > 1 {
		sort.Strings(problems)
	}
	return problems
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// enumValueKey canonicalizes one enum value the way the console looks labels
// up (JavaScript String(value)): null is "null", integral numbers render
// without an exponent, and booleans are "true"/"false". Using fmt.Sprint on
// the decoded forms ("<nil>", "1e+20") would validate against keys the
// console can never produce.
func enumValueKey(value any) string {
	switch v := value.(type) {
	case nil:
		return "null"
	case bool:
		if v {
			return "true"
		}
		return "false"
	case json.Number:
		if f, err := v.Float64(); err == nil {
			if f == math.Trunc(f) && math.Abs(f) < 1e21 {
				return strconv.FormatFloat(f, 'f', 0, 64)
			}
			return strconv.FormatFloat(f, 'g', -1, 64)
		}
		return v.String()
	case string:
		return v
	default:
		return fmt.Sprint(v)
	}
}

func enumLabelsProblem(labels any, property map[string]any, where string) []string {
	at := where + ".enumLabels"
	table, ok := labels.(map[string]any)
	if !ok {
		return []string{at + " must be an object keyed by enum value"}
	}
	if len(table) == 0 {
		return []string{at + " is empty: omit it until a label is translated"}
	}
	rawEnum, ok := property["enum"].([]any)
	if !ok {
		return []string{at + " requires the property to declare enum values"}
	}
	declared := make(map[string]bool, len(rawEnum))
	declaredList := make([]string, 0, len(rawEnum))
	for _, value := range rawEnum {
		key := enumValueKey(value)
		declared[key] = true
		declaredList = append(declaredList, key)
	}
	var problems []string
	for _, key := range sortedKeys(table) {
		value := table[key]
		if !declared[key] {
			problems = append(problems, at+"."+key+" is not one of the property enum values ("+strings.Join(declaredList, ", ")+")")
		}
		text, ok := value.(string)
		if !ok || strings.TrimSpace(text) == "" {
			problems = append(problems, at+"."+key+" must be a non-empty string")
		} else if n := len([]rune(text)); n > maxEnumLabelLength {
			problems = append(problems, fmt.Sprintf("%s.%s is %d characters; an option label must fit in %d", at, key, n, maxEnumLabelLength))
		}
	}
	return problems
}

// conditionalFieldProblems checks x-show-when / x-required-when references on
// top-level properties: each must be a single-key {sibling: value} object
// naming a declared sibling property, and when that sibling declares enum
// values the required value must be one of them.
func conditionalFieldProblems(raw json.RawMessage) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc struct {
		Properties map[string]map[string]any `json:"properties"`
	}
	if err := dec.Decode(&doc); err != nil || doc.Properties == nil {
		return nil
	}
	var problems []string
	for _, property := range sortedKeysAny(doc.Properties) {
		def := doc.Properties[property]
		for _, keyword := range []string{"x-show-when", "x-required-when"} {
			rawCondition, present := def[keyword]
			if !present {
				continue
			}
			at := "properties." + property + "." + keyword
			condition, ok := rawCondition.(map[string]any)
			if !ok || len(condition) != 1 {
				problems = append(problems, at+" must be a single-key {sibling: value} object")
				continue
			}
			for key, value := range condition {
				sibling, known := doc.Properties[key]
				if !known {
					problems = append(problems, at+" references unknown property \""+key+"\"")
					continue
				}
				text, ok := value.(string)
				if !ok {
					problems = append(problems, at+" value must be a string")
					continue
				}
				if rawEnum, isEnum := sibling["enum"].([]any); isEnum {
					found := false
					var declared []string
					for _, item := range rawEnum {
						k := enumValueKey(item)
						declared = append(declared, k)
						if k == text {
							found = true
						}
					}
					if !found {
						problems = append(problems, at+" value \""+text+"\" is not one of "+key+" enum values ("+strings.Join(declared, ", ")+")")
					}
				}
			}
		}
	}
	if len(problems) > 1 {
		sort.Strings(problems)
	}
	return problems
}

func sortedKeysAny(m map[string]map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func validateHostEntry(entry string) error {
	if entry == "" {
		return errors.New("must not contain an empty hostname")
	}
	if entry != strings.TrimSpace(entry) {
		return fmt.Errorf("%q must not be padded with whitespace", entry)
	}
	host := entry
	if rest, ok := strings.CutPrefix(entry, "*."); ok {
		if rest == "" || strings.Contains(rest, "*") {
			return fmt.Errorf("%q must use a single leading wildcard label", entry)
		}
		host = rest
	}
	if strings.ContainsAny(host, "/:@?# \t") || strings.Contains(host, "*") {
		return fmt.Errorf("%q must be a bare hostname without scheme, port or path", entry)
	}
	return nil
}

func normalizeHost(host string) string {
	host = strings.TrimSpace(strings.ToLower(host))
	// A trailing dot denotes the DNS root and must not change the identity.
	return strings.TrimSuffix(host, ".")
}
