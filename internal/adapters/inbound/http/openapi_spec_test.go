package http_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The published REST contract (apis/openapi.yaml) and the handlers are tied in both directions by the tests that
// load it here: what the handlers write validates against the schema the operation declares, and what the schema
// names is what the handlers write. The repo has no generated client or fuzzer, so this is the check.

func loadSpec(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "apis", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// at walks keys through nested maps; nil when a key is missing.
func at(m any, keys ...string) any {
	for _, k := range keys {
		mm, ok := m.(map[string]any)
		if !ok {
			return nil
		}
		m = mm[k]
	}
	return m
}

// operation is the YAML operation of a method and path, nil when the contract has none.
func operation(doc map[string]any, method, path string) map[string]any {
	op, _ := at(doc, "paths", path, strings.ToLower(method)).(map[string]any)
	return op
}

// responseText is the description of the operation's response for the code, after resolving a shared response.
func responseText(doc map[string]any, op map[string]any, code string) string {
	r, _ := at(op, "responses", code).(map[string]any)
	if ref, ok := r["$ref"].(string); ok {
		r, _ = at(doc, "components", "responses", ref[strings.LastIndex(ref, "/")+1:]).(map[string]any)
	}
	s, _ := r["description"].(string)
	return s
}

func keysOfMap(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func stringsOf(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, e := range list {
		s, _ := e.(string)
		out = append(out, s)
	}
	return out
}
