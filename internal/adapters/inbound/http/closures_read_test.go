package http_test

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	ahttp "github.com/IQVO/amr-fleet-control/internal/adapters/inbound/http"
)

// closedFleet is the fixture of the read tests: A1 CLEARING (R1 inside), A2 CLOSED, R3 waiting at A1, R2 waiting
// for the robot R1.
func closedFleet(t *testing.T) *closureAPI {
	t.Helper()
	a := newClosureAPI(t)
	a.moveTo("R1", "A1b")
	a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-1", "A1", "maintenance"), "k1")
	a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-2", "A2", "floor work"), "k2")
	a.tick()
	a.wait("R3", "A1a", "area:A1")
	a.wait("R2", "A1a", "EMU/R1")
	return a
}

func closedView(id, area, reason string) map[string]any {
	v := clearingView(id, area)
	v["status"], v["reason"], v["cleared_at"] = "CLOSED", reason, "2026-11-20T08:00:00Z"
	return v
}

func TestReopeningAnswers200WithTheOpenClosureAndLeavesTheOtherAlone(t *testing.T) {
	a := closedFleet(t)
	rec, got := a.expect(http.StatusOK, "POST", pathReopen, "/fleets/AMR1/area-closures/cl-1/reopening", "", "k3")
	want := clearingView("cl-1", "A1")
	want["status"] = "OPEN"
	if !reflect.DeepEqual(got, want) || rec.Header().Get("Location") != "" || rec.Header().Get("Idempotency-Replayed") != "" {
		t.Fatalf("reopening = %v Location %q, want %v", got, rec.Header().Get("Location"), want)
	}
	if _, other := a.expect(http.StatusOK, "GET", pathClosure, "/fleets/AMR1/area-closures/cl-2", "", ""); !reflect.DeepEqual(other, closedView("cl-2", "A2", "floor work")) {
		t.Fatalf("the other closure = %v", other)
	}
	again, replay := a.expect(http.StatusOK, "POST", pathReopen, "/fleets/AMR1/area-closures/cl-1/reopening", "", "k3")
	if again.Header().Get("Idempotency-Replayed") != "true" || !reflect.DeepEqual(replay, want) {
		t.Fatalf("replay = %v replayed %q", replay, again.Header().Get("Idempotency-Replayed"))
	}
	fresh, open := a.expect(http.StatusOK, "POST", pathReopen, "/fleets/AMR1/area-closures/cl-1/reopening", "", "k4")
	if !reflect.DeepEqual(open, want) || fresh.Header().Get("Idempotency-Replayed") != "" {
		t.Fatalf("reopening an OPEN closure = %v", open)
	}
}

func TestAReopeningIgnoresABodyAndAnUnknownClosureIs404(t *testing.T) {
	a := closedFleet(t)
	if _, got := a.expect(http.StatusOK, "POST", pathReopen, "/fleets/AMR1/area-closures/cl-2/reopening", `not json at all`, "k3"); got["status"] != "OPEN" || got["closure_id"] != "cl-2" {
		t.Fatalf("a body sent anyway = %v", got)
	}
	_, got := a.expect(http.StatusNotFound, "POST", pathReopen, "/fleets/AMR1/area-closures/cl-9/reopening", "", "k4")
	problemIs(t, got, 404, "closure-not-found", "Closure not found", "closure not found: cl-9")
	if _, other := a.expect(http.StatusOK, "GET", pathClosure, "/fleets/AMR1/area-closures/cl-1", "", ""); other["status"] != "CLEARING" {
		t.Fatalf("the other closure = %v", other)
	}
}

func TestOneClosureIs200OrClosureNotFound(t *testing.T) {
	a := closedFleet(t)
	_, got := a.expect(http.StatusOK, "GET", pathClosure, "/fleets/AMR1/area-closures/cl-1", "", "")
	if want := clearingView("cl-1", "A1", "R1"); !reflect.DeepEqual(got, want) {
		t.Fatalf("cl-1 = %v, want %v", got, want)
	}
	_, got = a.expect(http.StatusOK, "GET", pathClosure, "/fleets/AMR1/area-closures/cl-2", "", "")
	if want := closedView("cl-2", "A2", "floor work"); !reflect.DeepEqual(got, want) {
		t.Fatalf("cl-2 = %v, want %v", got, want)
	}
	_, got = a.expect(http.StatusNotFound, "GET", pathClosure, "/fleets/AMR1/area-closures/A1", "", "")
	problemIs(t, got, 404, "closure-not-found", "Closure not found", "closure not found: A1")
}

// The list holds every row in area id order, an OPEN one too, and is [] (never null) with none.
func TestTheListHoldsEveryRowInAreaOrderAndIsEmptyWithNone(t *testing.T) {
	a := newClosureAPI(t)
	rec, empty := a.expect(http.StatusOK, "GET", pathClosures, "/fleets/AMR1/area-closures", "", "")
	if rec.Body.String() != "{\"items\":[]}\n" || !reflect.DeepEqual(empty, map[string]any{"items": []any{}}) {
		t.Fatalf("no closure = %q", rec.Body)
	}
	a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-2", "A2", "floor work"), "k2")
	a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-1", "A1", "maintenance"), "k1")
	a.tick()
	a.expect(http.StatusOK, "POST", pathReopen, "/fleets/AMR1/area-closures/cl-1/reopening", "", "k3")
	_, got := a.expect(http.StatusOK, "GET", pathClosures, "/fleets/AMR1/area-closures", "", "")
	open := closedView("cl-1", "A1", "maintenance")
	open["status"] = "OPEN"
	want := map[string]any{"items": []any{open, closedView("cl-2", "A2", "floor work")}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("list = %v\nwant %v", got, want)
	}
}

// A leg whose pickup or drop is in a closing area is refused with area-closed, RETRYABLE (the key is released).
func TestALegIntoAClosingAreaIs422AreaClosedWithTheHandoffPoint(t *testing.T) {
	a := newClosureAPI(t)
	a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-1", "A1", "maintenance"), "k1")
	for name, c := range map[string]struct{ body, detail string }{
		"drop":   {`{"container_id":"C1","from_handoff_point_id":"OUT","to_handoff_point_id":"H1A"}`, "a handoff point of the leg is in a closing area: H1A is in closing area A1"},
		"pickup": {`{"container_id":"C2","from_handoff_point_id":"H1B","to_handoff_point_id":"OUT2"}`, "a handoff point of the leg is in a closing area: H1B is in closing area A1"},
	} {
		_, got := a.expect(http.StatusUnprocessableEntity, "POST", "/fleets/{fleetId}/legs", "/fleets/AMR1/legs", c.body, "leg-"+name)
		problemIs(t, got, 422, "area-closed", "A handoff point of the leg is in a closing area", c.detail)
	}
	a.expect(http.StatusOK, "POST", pathReopen, "/fleets/AMR1/area-closures/cl-1/reopening", "", "k2")
	rec, _ := a.expect(http.StatusAccepted, "POST", "/fleets/{fleetId}/legs", "/fleets/AMR1/legs", `{"container_id":"C1","from_handoff_point_id":"OUT","to_handoff_point_id":"H1A"}`, "leg-drop")
	if rec.Header().Get("Idempotency-Replayed") != "" {
		t.Fatal("the key of the refused leg was not released: the retry replayed")
	}
}

// The fleet read shows each closing area with its closure (the holders of the area stay its robots_inside), none for an
// open one, and the waiting robots; the answers validate against the contract in both directions.
func TestTheFleetReadShowsTheClosuresAndTheRobotWaitingAtAClosedArea(t *testing.T) {
	a := closedFleet(t)
	_, f := a.expect(http.StatusOK, "GET", "/fleets/{fleetId}", "/fleets/AMR1", "", "")
	areas := f["areas"].([]any)
	a1, a2 := areas[0].(map[string]any), areas[1].(map[string]any)
	if !reflect.DeepEqual(a1["closure"], clearingView("cl-1", "A1", "R1")) || !reflect.DeepEqual(a2["closure"], closedView("cl-2", "A2", "floor work")) {
		t.Fatalf("closures = %v / %v", a1["closure"], a2["closure"])
	}
	if !reflect.DeepEqual(a1["robots_inside"], []any{map[string]any{"manufacturer": "EMU", "serial_number": "R1"}}) || !reflect.DeepEqual(a2["robots_inside"], []any{}) {
		t.Fatalf("robots_inside = %v / %v", a1["robots_inside"], a2["robots_inside"])
	}
	robots := f["robots"].([]any)
	wantWait := map[string]any{"area_id": "A1", "node_id": "A1a", "since": "2026-11-20T08:00:00Z", "closure_id": "cl-1", "closure_status": "CLEARING"}
	if _, has := robots[0].(map[string]any)["waiting_for_area"]; has {
		t.Fatalf("R1 waits for nothing: %v", robots[0])
	}
	if _, has := robots[1].(map[string]any)["waiting_for_area"]; has {
		t.Fatalf("R2 waits for a robot: %v", robots[1])
	}
	if !reflect.DeepEqual(robots[2].(map[string]any)["waiting_for_area"], wantWait) {
		t.Fatalf("R3 = %v, want waiting_for_area %v", robots[2], wantWait)
	}
	_, r3 := a.expect(http.StatusOK, "GET", "/fleets/{fleetId}/robots/{manufacturer}/{serialNumber}", "/fleets/AMR1/robots/EMU/R3", "", "")
	if !reflect.DeepEqual(r3["waiting_for_area"], wantWait) {
		t.Fatalf("GET R3 = %v", r3)
	}
}

// An OPEN area carries no closure key (absent, not null), and the wait for it shows nothing.
func TestAnOpenAreaHasNoClosureKeyAndItsWaitShowsNothing(t *testing.T) {
	a := closedFleet(t)
	a.expect(http.StatusOK, "POST", pathReopen, "/fleets/AMR1/area-closures/cl-1/reopening", "", "k3")
	_, f := a.expect(http.StatusOK, "GET", "/fleets/{fleetId}", "/fleets/AMR1", "", "")
	a1, a2 := f["areas"].([]any)[0].(map[string]any), f["areas"].([]any)[1].(map[string]any)
	if _, has := a1["closure"]; has {
		t.Fatalf("A1 is open: %v", a1)
	}
	if _, has := a2["closure"]; !has {
		t.Fatalf("A2 is closed: %v", a2)
	}
	if _, has := f["robots"].([]any)[2].(map[string]any)["waiting_for_area"]; has {
		t.Fatalf("R3's wait is for an open area: %v", f["robots"].([]any)[2])
	}
}

// The router has exactly the routes the contract declares: a route added without the contract, or the reverse, fails.
func TestTheRouteTableIsThePathsAndMethodsOfTheContract(t *testing.T) {
	var got, want []string
	router := ahttp.NewRouter(&ahttp.Server{}, discardLogger).(chi.Routes)
	if err := chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		got = append(got, method+" "+route)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	doc := loadSpec(t)
	for path, item := range at(doc, "paths").(map[string]any) {
		for _, m := range []string{"get", "post", "put", "patch", "delete"} {
			if _, ok := item.(map[string]any)[m]; ok {
				want = append(want, upper(m)+" "+path)
			}
		}
	}
	sortStrings(got)
	sortStrings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("routes = %v\ncontract = %v", got, want)
	}
}

// The route patterns are the span names, the four closure routes included.
func TestTheClosureRoutesHaveServerSpansNamedAfterTheirPatterns(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })
	a := closedFleet(t)
	for _, c := range []struct{ method, template, path, body, key string }{
		{"POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-5", "A1", "again"), "s1"},
		{"GET", pathClosures, "/fleets/AMR1/area-closures", "", ""},
		{"GET", pathClosure, "/fleets/AMR1/area-closures/cl-1", "", ""},
		{"POST", pathReopen, "/fleets/AMR1/area-closures/cl-1/reopening", "", "s2"},
	} {
		before := len(sr.Ended())
		a.do(c.method, c.path, c.body, c.key)
		spans := sr.Ended()
		if len(spans) <= before || spans[len(spans)-1].Name() != c.template {
			t.Errorf("%s %s: spans = %v, want one named %s", c.method, c.path, spans[before:], c.template)
		}
	}
}
