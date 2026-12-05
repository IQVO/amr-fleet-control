package http_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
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

// schemaValidator resolves the named schema of components.schemas against the whole document.
func schemaValidator(t *testing.T, doc map[string]any, schema string) *jsonschema.Resolved {
	t.Helper()
	defs, err := json.Marshal(at(doc, "components", "schemas"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(defs), "#/components/schemas/", "#/$defs/")
	root := &jsonschema.Schema{}
	if err := json.Unmarshal([]byte(`{"$defs":`+text+`}`), root); err != nil {
		t.Fatal(err)
	}
	root.Ref = "#/$defs/" + schema
	rs, err := root.Resolve(nil)
	if err != nil {
		t.Fatalf("resolve %s: %v", schema, err)
	}
	return rs
}

// operation is the YAML operation of a method and path, nil when the contract has none.
func operation(doc map[string]any, method, path string) map[string]any {
	op, _ := at(doc, "paths", path, strings.ToLower(method)).(map[string]any)
	return op
}

// responseSchema is the name of the schema the operation declares for the status code, "" when it declares none
// by reference. Problem answers resolve through components.responses.
func responseSchema(doc map[string]any, op map[string]any, code string) string {
	r, _ := at(op, "responses", code).(map[string]any)
	if ref, ok := r["$ref"].(string); ok {
		r, _ = at(doc, "components", "responses", ref[strings.LastIndex(ref, "/")+1:]).(map[string]any)
	}
	for _, media := range []string{"application/json", "application/problem+json"} {
		if ref, ok := at(r, "content", media, "schema", "$ref").(string); ok {
			return ref[strings.LastIndex(ref, "/")+1:]
		}
	}
	return ""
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

func upper(s string) string { return strings.ToUpper(s) }

func sortStrings(s []string) { slices.Sort(s) }
