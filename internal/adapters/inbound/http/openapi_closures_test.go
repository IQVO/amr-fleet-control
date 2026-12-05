package http_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	ahttp "github.com/IQVO/amr-fleet-control/internal/adapters/inbound/http"
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
)

var closureOperations = []struct{ method, path, id string }{
	{"POST", "/fleets/{fleetId}/area-closures", "requestAreaClosure"},
	{"GET", "/fleets/{fleetId}/area-closures", "listAreaClosures"},
	{"GET", "/fleets/{fleetId}/area-closures/{closureId}", "getAreaClosure"},
	{"POST", "/fleets/{fleetId}/area-closures/{closureId}/reopening", "reopenAreaClosure"},
}

// The operation ids are the ones material-flow-control's client and the interactions overlay name.
func TestTheClosureOperationsHaveTheirIDsTagAndStatusCodes(t *testing.T) {
	doc := loadSpec(t)
	want := map[string][]string{
		"requestAreaClosure": {"202", "400", "404", "409", "422"},
		"listAreaClosures":   {"200", "400", "404"},
		"getAreaClosure":     {"200", "400", "404"},
		"reopenAreaClosure":  {"200", "400", "404", "409"},
	}
	for _, o := range closureOperations {
		op := operation(doc, o.method, o.path)
		if op == nil || op["operationId"] != o.id {
			t.Fatalf("%s %s = %v, want operationId %s", o.method, o.path, op, o.id)
		}
		if !reflect.DeepEqual(stringsOf(op["tags"]), []string{"closures"}) {
			t.Errorf("%s tags = %v, want [closures]", o.id, op["tags"])
		}
		codes := keysOfMap(at(op, "responses").(map[string]any))
		slices.Sort(codes)
		if !reflect.DeepEqual(codes, want[o.id]) {
			t.Errorf("%s declares %v, want %v", o.id, codes, want[o.id])
		}
	}
	if got := operation(doc, "GET", "/fleets/{fleetId}/area-closures")["x-pagination-exempt"]; got != "view" {
		t.Errorf("listAreaClosures x-pagination-exempt = %v, want view", got)
	}
}

// Each POST of the contract declares the Idempotency-Key header (the guideline's R3), not only the closure ones.
func TestEveryPostDeclaresTheIdempotencyKey(t *testing.T) {
	doc := loadSpec(t)
	posts := 0
	for path, item := range at(doc, "paths").(map[string]any) {
		op, ok := item.(map[string]any)["post"].(map[string]any)
		if !ok {
			continue
		}
		posts++
		found := false
		for _, p := range op["parameters"].([]any) {
			if p.(map[string]any)["$ref"] == "#/components/parameters/IdempotencyKey" {
				found = true
			}
		}
		if !found {
			t.Errorf("POST %s does not declare the Idempotency-Key parameter", path)
		}
	}
	if posts != 4 {
		t.Errorf("the contract has %d POST operations, want 4 (requestLeg, cancelLeg, requestAreaClosure, reopenAreaClosure)", posts)
	}
}

// The numbers the schema carries are the ones the code enforces.
func TestTheClosureRequestBoundsAreTheOnesTheCodeEnforces(t *testing.T) {
	doc := loadSpec(t)
	req := at(doc, "components", "schemas", "AreaClosureRequest").(map[string]any)
	if got := at(req, "properties", "reason", "maxLength"); got != closure.MaxReasonLength {
		t.Errorf("reason maxLength = %v, want closure.MaxReasonLength %d", got, closure.MaxReasonLength)
	}
	if got := at(req, "properties", "reason", "minLength"); got != 1 {
		t.Errorf("reason minLength = %v, want 1", got)
	}
	if got := at(doc, "components", "schemas", "Id", "maxLength"); got != ahttp.MaxIDLen {
		t.Errorf("Id maxLength = %v, want the adapter's %d", got, ahttp.MaxIDLen)
	}
	if got := at(doc, "components", "schemas", "Id", "minLength"); got != 1 {
		t.Errorf("Id minLength = %v, want 1", got)
	}
	if req["additionalProperties"] != false {
		t.Errorf("AreaClosureRequest additionalProperties = %v, want false", req["additionalProperties"])
	}
	if got := stringsOf(req["required"]); !reflect.DeepEqual(got, []string{"closure_id", "area_id", "reason"}) {
		t.Errorf("AreaClosureRequest required = %v", got)
	}
}

// The closure view's required properties are exactly the ones every answer writes; the optional ones are named.
func TestTheAreaClosureSchemaRequiresWhatEveryAnswerWrites(t *testing.T) {
	doc := loadSpec(t)
	c := at(doc, "components", "schemas", "AreaClosure").(map[string]any)
	if got := stringsOf(c["required"]); !reflect.DeepEqual(got, []string{"closure_id", "area_id", "status", "reason", "requested_at", "stalled", "robots_inside"}) {
		t.Errorf("AreaClosure required = %v", got)
	}
	props := keysOfMap(c["properties"].(map[string]any))
	slices.Sort(props)
	if want := []string{"area_id", "cleared_at", "closure_id", "reason", "requested_at", "robots_inside", "stalled", "status"}; !reflect.DeepEqual(props, want) {
		t.Errorf("AreaClosure properties = %v, want %v", props, want)
	}
	if got := stringsOf(at(c, "properties", "status", "enum")); !reflect.DeepEqual(got, []string{"OPEN", "CLEARING", "CLOSED"}) {
		t.Errorf("AreaClosure status enum = %v", got)
	}
}

// The additions to the reads are optional: an older client keeps reading the old answers.
func TestTheClosurePartsOfTheFleetAndRobotReadsAreOptional(t *testing.T) {
	doc := loadSpec(t)
	for _, c := range []struct{ schema, prop string }{{"Area", "closure"}, {"Robot", "waiting_for_area"}} {
		s := at(doc, "components", "schemas", c.schema).(map[string]any)
		if _, ok := at(s, "properties", c.prop).(map[string]any); !ok {
			t.Errorf("%s has no property %s", c.schema, c.prop)
		}
		if slices.Contains(stringsOf(s["required"]), c.prop) {
			t.Errorf("%s.%s is required: the addition would break a client", c.schema, c.prop)
		}
	}
	w := at(doc, "components", "schemas", "WaitingForArea").(map[string]any)
	if got := stringsOf(w["required"]); !reflect.DeepEqual(got, []string{"area_id", "node_id", "since", "closure_id", "closure_status"}) {
		t.Errorf("WaitingForArea required = %v", got)
	}
}

// Every problem the closure routes can answer is named in the text of the response that carries it.
func TestTheClosureProblemsAreNamedInTheResponsesThatCarryThem(t *testing.T) {
	doc := loadSpec(t)
	for _, c := range []struct{ method, path, code, slug string }{
		{"POST", "/fleets/{fleetId}/area-closures", "409", "area-already-closing"},
		{"POST", "/fleets/{fleetId}/area-closures", "409", "idempotency-key-reused"},
		{"POST", "/fleets/{fleetId}/area-closures", "422", "area-not-found"},
		{"POST", "/fleets/{fleetId}/area-closures", "404", "closure-not-found"},
		{"GET", "/fleets/{fleetId}/area-closures/{closureId}", "404", "closure-not-found"},
		{"POST", "/fleets/{fleetId}/area-closures/{closureId}/reopening", "404", "closure-not-found"},
		{"POST", "/fleets/{fleetId}/legs", "422", "area-closed"},
	} {
		text := responseText(doc, operation(doc, c.method, c.path), c.code)
		if !strings.Contains(text, "`"+c.slug+"`") {
			t.Errorf("%s %s %s does not name `%s`: %q", c.method, c.path, c.code, c.slug, text)
		}
	}
	desc := at(doc, "info", "description").(string)
	for _, slug := range []string{"area-not-found", "area-already-closing", "closure-not-found", "area-closed"} {
		if !strings.Contains(desc, "`"+slug+"`") {
			t.Errorf("info.description does not list `%s`", slug)
		}
	}
}
