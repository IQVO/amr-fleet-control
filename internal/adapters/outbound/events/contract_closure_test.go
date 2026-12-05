package events

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"gopkg.in/yaml.v3"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// The published contract and the encoder are tied here: the AsyncAPI schemas (required, properties,
// items, type const) are checked against what the encoder writes, and every example validates.

// publishedExamples is one example for each message of the contract: the seven facts of the missions, robots and
// fleet, the analytics message LegAssigned has of its own, and the four facts of the traffic areas. A message added
// or lost fails the examples suite until this and the docs say so.
const publishedExamples = 12

// closureTimeField names the data field that carries the occurrence time of each fact; the envelope time repeats it.
var closureTimeField = map[string]string{"TrafficAreaClosed": "closed_at", "TrafficAreaClosureReverted": "reverted_at",
	"TrafficAreaReopened": "reopened_at", "TrafficAreaClearanceStalled": "stalled_at"}

var closureFacts = []string{"TrafficAreaClosed", "TrafficAreaClosureReverted", "TrafficAreaReopened", "TrafficAreaClearanceStalled"}

func loadContract(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "apis", "asyncapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func at2(m any, keys ...string) any {
	for _, k := range keys {
		mm, ok := m.(map[string]any)
		if !ok {
			return nil
		}
		m = mm[k]
	}
	return m
}

// validator resolves the named schema of components.schemas against the whole contract.
func validator(t *testing.T, doc map[string]any, schema string) *jsonschema.Resolved {
	t.Helper()
	defs, err := json.Marshal(at2(doc, "components", "schemas"))
	if err != nil {
		t.Fatal(err)
	}
	// The contract's references are #/components/schemas/<Name>; the validator reads them as $defs.
	text := strings.ReplaceAll(string(defs), "#/components/schemas/", "#/$defs/")
	root := &jsonschema.Schema{Ref: "#/$defs/" + schema}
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

func asJSON(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEncodedClosureFactsValidateAgainstTheContract(t *testing.T) {
	doc := loadContract(t)
	for _, c := range closureCases() {
		rs := validator(t, doc, c.typ+"Event")
		out := &rec{}
		if err := NewSink(out, func() string { return "7a3c1f10-2222-4333-8444-555555555555" }, "AMR1").Append(context.Background(), c.ev); err != nil {
			t.Fatal(err)
		}
		for k, m := range out.msgs {
			var env any
			if err := json.Unmarshal(m.Value, &env); err != nil {
				t.Fatal(err)
			}
			if err := rs.Validate(env); err != nil {
				t.Errorf("%s row %d: %v", c.typ, k, err)
			}
		}
	}
}

func TestEveryExampleValidatesAgainstItsSchema(t *testing.T) {
	doc := loadContract(t)
	msgs, _ := at2(doc, "components", "messages").(map[string]any)
	checked := 0
	for name, m := range msgs {
		ref, _ := at2(m, "payload", "$ref").(string)
		exs, _ := at2(m, "examples").([]any)
		if ref == "" {
			continue
		}
		schema := ref[len("#/components/schemas/"):]
		rs := validator(t, doc, schema)
		for _, e := range exs {
			p := asJSON(t, at2(e, "payload"))
			if err := rs.Validate(p); err != nil {
				t.Errorf("%s example %v: %v", name, at2(e, "name"), err)
			}
			checked++
		}
	}
	for _, f := range closureFacts {
		if ex, _ := at2(msgs, f, "examples").([]any); len(ex) != 1 {
			t.Errorf("%s: want exactly one example", f)
		}
	}
	if checked != publishedExamples {
		t.Errorf("%d examples checked, want %d, one for each message", checked, publishedExamples)
	}
}

func TestClosureExamplesAreConsistentWithTheirMessage(t *testing.T) {
	doc := loadContract(t)
	for _, f := range closureFacts {
		exs, _ := at2(doc, "components", "messages", f, "examples").([]any)
		if len(exs) != 1 {
			t.Errorf("%s: want exactly one example", f)
			continue
		}
		p := at2(exs[0], "payload")
		if at2(p, "type") != "com.warehouse.wes.amr-fleet-control.trafficarea."+f ||
			at2(p, "dataschema") != "urn:warehouse:amr-fleet-control:events:"+f+":v1" ||
			at2(p, "subject") != at2(p, "data", "area_id") {
			t.Errorf("%s: example envelope %v", f, p)
		}
		if at2(p, "time") != at2(p, "data", closureTimeField[f]) {
			t.Errorf("%s: example envelope time %v is not data.%s %v", f, at2(p, "time"), closureTimeField[f], at2(p, "data", closureTimeField[f]))
		}
	}
}

// fullFacts fills every field, so the encoder's JSON keys are the whole payload.
func fullFacts() map[string]any {
	ids := []string{"H1"}
	rb := []robot.ID{r1}
	return map[string]any{
		"TrafficAreaClosed":           closure.TrafficAreaClosed{FleetID: "F", AreaID: "a", ClosureID: "c", MapVersion: "v", HandoffPointIDs: ids, ClosedAt: at},
		"TrafficAreaClosureReverted":  closure.TrafficAreaClosureReverted{FleetID: "F", AreaID: "a", ClosureID: "c", MapVersion: "v", HandoffPointIDs: ids, RobotsInside: rb, RevertedAt: at},
		"TrafficAreaReopened":         closure.TrafficAreaReopened{FleetID: "F", AreaID: "a", ClosureID: "c", MapVersion: "v", HandoffPointIDs: ids, ReopenedAt: at},
		"TrafficAreaClearanceStalled": closure.TrafficAreaClearanceStalled{FleetID: "F", AreaID: "a", ClosureID: "c", MapVersion: "v", HandoffPointIDs: ids, RobotsInside: rb, StalledAt: at},
	}
}

func strs(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, x := range list {
		s, _ := x.(string)
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func sortedKeys(m map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestClosureSchemasAreTheEncoderOutput(t *testing.T) {
	doc := loadContract(t)
	for f, ev := range fullFacts() {
		o, err := describe("F", ev)
		if err != nil {
			t.Fatal(err)
		}
		fields := asJSON(t, o.data).(map[string]any)
		sch := at2(doc, "components", "schemas", f)
		props, _ := at2(sch, "properties").(map[string]any)
		keys := sortedKeys(fields)
		if !reflect.DeepEqual(strs(at2(sch, "required")), keys) || !reflect.DeepEqual(sortedKeys(props), keys) || at2(sch, "additionalProperties") != false {
			t.Errorf("%s: required %v properties %v, encoder writes %v", f, at2(sch, "required"), sortedKeys(props), keys)
		}
		checkClosureProperties(t, f, props, fields)
		wantType := "com.warehouse.wes.amr-fleet-control.trafficarea." + f
		all, _ := at2(doc, "components", "schemas", f+"Event", "allOf").([]any)
		if len(all) != 2 || at2(all[1], "properties", "type", "const") != wantType || at2(all[1], "properties", "data", "$ref") != "#/components/schemas/"+f {
			t.Errorf("%s: type const or data reference", f)
		}
	}
}

func checkClosureProperties(t *testing.T, f string, props, fields map[string]any) {
	t.Helper()
	for _, k := range []string{"fleet_id", "area_id", "closure_id", "map_version"} {
		if at2(props, k, "minLength") != 1 {
			t.Errorf("%s.%s: minLength = %v, want 1", f, k, at2(props, k, "minLength"))
		}
	}
	if at2(props, "handoff_point_ids", "type") != "array" || at2(props, "handoff_point_ids", "items", "type") != "string" ||
		at2(props, "handoff_point_ids", "items", "minLength") != 1 {
		t.Errorf("%s: handoff_point_ids schema %v", f, props["handoff_point_ids"])
	}
	if _, has := fields["robots_inside"]; has {
		if at2(props, "robots_inside", "type") != "array" || at2(props, "robots_inside", "items", "$ref") != "#/components/schemas/Robot" {
			t.Errorf("%s: robots_inside schema %v", f, props["robots_inside"])
		}
	}
}

func TestEveryClosureFactIsOnBothChannelsWithItsNoConsumerReason(t *testing.T) {
	doc := loadContract(t)
	for _, ch := range []string{"warehouse.amr-fleet-control.events", "warehouse.amr-fleet-control.analytics"} {
		have := map[string]bool{}
		list, _ := at2(doc, "channels", ch, "subscribe", "message", "oneOf").([]any)
		for _, m := range list {
			ref, _ := at2(m, "$ref").(string)
			have[ref] = true
		}
		for _, f := range closureFacts {
			if !have["#/components/messages/"+f] {
				t.Errorf("%s: %s missing", ch, f)
			}
		}
	}
	want := map[string]string{
		"TrafficAreaClosed":           "pending: material-flow-control area restrictions declare this type when that change lands",
		"TrafficAreaClosureReverted":  "pending: material-flow-control area restrictions declare this type when that change lands",
		"TrafficAreaReopened":         "pending: material-flow-control area restrictions declare this type when that change lands",
		"TrafficAreaClearanceStalled": "pending: exception-management opens a case on this type when that change lands",
	}
	for f, reason := range want {
		if got := at2(doc, "components", "messages", f, "x-no-consumer-reason"); got != reason {
			t.Errorf("%s: x-no-consumer-reason = %v", f, got)
		}
	}
}

// The validator must bite: a payload that breaks each kind of rule is refused, so a green
// validation above means something.
func TestTheSchemaValidatorRefusesBrokenClosureFacts(t *testing.T) {
	doc := loadContract(t)
	good := func() map[string]any {
		return map[string]any{"fleet_id": "F", "area_id": "a", "closure_id": "c", "map_version": "v", "handoff_point_ids": []any{"H1"},
			"robots_inside": []any{map[string]any{"manufacturer": "EMU", "serial_number": "R1"}}, "stalled_at": "2026-11-20T08:00:01Z"}
	}
	rs := validator(t, doc, "TrafficAreaClearanceStalled")
	if err := rs.Validate(good()); err != nil {
		t.Fatalf("the control payload must validate: %v", err)
	}
	for name, mutate := range map[string]func(map[string]any){
		"missing required":  func(m map[string]any) { delete(m, "robots_inside") },
		"extra property":    func(m map[string]any) { m["reason"] = "x" },
		"empty id":          func(m map[string]any) { m["area_id"] = "" },
		"null array":        func(m map[string]any) { m["handoff_point_ids"] = nil },
		"empty handoff id":  func(m map[string]any) { m["handoff_point_ids"] = []any{""} },
		"robot without key": func(m map[string]any) { m["robots_inside"] = []any{map[string]any{"manufacturer": "EMU"}} },
	} {
		m := good()
		mutate(m)
		if rs.Validate(m) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
