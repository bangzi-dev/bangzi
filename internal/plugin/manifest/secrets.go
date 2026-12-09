package manifest

import (
	"encoding/json"
	"slices"
	"strings"
)

// A configuration field is secret when its schema marks it with
// format "password" or writeOnly. The host keeps those values out of the
// configuration document and stores them encrypted instead, so every place
// that needs to know which paths are secret asks here.

// SecretPaths returns the dotted paths of the secret fields in a configSchema.
// Paths match the ones the web form uses ("auth.pass"), so the host and the
// browser agree on what a secret is. Fields inside arrays are not collected;
// Validate rejects them because reindexing would make a stored path ambiguous.
func SecretPaths(schema json.RawMessage) []string {
	w := newSecretWalker(schema)
	if w == nil {
		return nil
	}
	slices.Sort(w.paths)
	return w.paths
}

// secretPathsUnderArrays lists secret fields the schema declares inside an
// array, which the host cannot map onto stable storage keys.
func secretPathsUnderArrays(schema json.RawMessage) []string {
	w := newSecretWalker(schema)
	if w == nil {
		return nil
	}
	slices.Sort(w.underArray)
	return w.underArray
}

// TakePaths removes the given paths from doc and returns what was there. A
// path that is absent, or whose parent is not an object, is left alone. The
// caller decides what an empty string or a null means.
func TakePaths(doc map[string]any, paths []string) (map[string]any, map[string]any) {
	found := make(map[string]any, len(paths))
	for _, path := range paths {
		segments := strings.Split(path, ".")
		parent := doc
		for _, segment := range segments[:len(segments)-1] {
			next, ok := parent[segment].(map[string]any)
			if !ok {
				parent = nil
				break
			}
			parent = next
		}
		if parent == nil {
			continue
		}
		leaf := segments[len(segments)-1]
		value, ok := parent[leaf]
		if !ok {
			continue
		}
		delete(parent, leaf)
		found[path] = value
	}
	return doc, found
}

// MergeSecrets writes string values back at their dotted paths, creating
// intermediate objects when a path is missing.
func MergeSecrets(doc map[string]any, values map[string]string) map[string]any {
	if doc == nil {
		doc = map[string]any{}
	}
	for path, value := range values {
		segments := strings.Split(path, ".")
		parent := doc
		for _, segment := range segments[:len(segments)-1] {
			next, ok := parent[segment].(map[string]any)
			if !ok {
				next = map[string]any{}
				parent[segment] = next
			}
			parent = next
		}
		parent[segments[len(segments)-1]] = value
	}
	return doc
}

type secretWalker struct {
	root       map[string]any
	paths      []string
	underArray []string
	visited    map[string]bool
}

func newSecretWalker(schema json.RawMessage) *secretWalker {
	var root map[string]any
	if err := json.Unmarshal(schema, &root); err != nil {
		return nil
	}
	w := &secretWalker{root: root, visited: map[string]bool{}}
	w.walk(root, "", false)
	return w
}

func (w *secretWalker) walk(node any, path string, underArray bool) {
	obj, ok := node.(map[string]any)
	if !ok {
		return
	}
	if ref, ok := obj["$ref"].(string); ok && strings.HasPrefix(ref, "#/") {
		if w.visited[ref] {
			return
		}
		if resolved, ok := w.resolve(ref); ok {
			w.visited[ref] = true
			w.walk(resolved, path, underArray)
			delete(w.visited, ref)
		}
	}
	if isSecretSchema(obj) {
		if underArray {
			w.underArray = append(w.underArray, path)
		} else {
			w.paths = append(w.paths, path)
		}
		return
	}
	properties, _ := obj["properties"].(map[string]any)
	for name, child := range properties {
		childPath := name
		if path != "" {
			childPath = path + "." + name
		}
		w.walk(child, childPath, underArray)
	}
	if items, ok := obj["items"]; ok {
		w.walk(items, path, true)
	}
}

func (w *secretWalker) resolve(ref string) (any, bool) {
	var node any = w.root
	for _, segment := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		obj, ok := node.(map[string]any)
		if !ok {
			return nil, false
		}
		node, ok = obj[segment]
		if !ok {
			return nil, false
		}
	}
	return node, true
}

func isSecretSchema(obj map[string]any) bool {
	if format, ok := obj["format"].(string); ok && format == "password" {
		return true
	}
	writeOnly, _ := obj["writeOnly"].(bool)
	return writeOnly
}
