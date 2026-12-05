package http_test

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const (
	pathClosures = "/fleets/{fleetId}/area-closures"
	pathClosure  = "/fleets/{fleetId}/area-closures/{closureId}"
	pathReopen   = "/fleets/{fleetId}/area-closures/{closureId}/reopening"
)

func closeBody(id, area, reason string) string {
	return `{"closure_id":"` + id + `","area_id":"` + area + `","reason":"` + reason + `"}`
}

func clearingView(id, area string, inside ...string) map[string]any {
	in := []any{}
	for _, serial := range inside {
		in = append(in, map[string]any{"manufacturer": "EMU", "serial_number": serial})
	}
	return map[string]any{"closure_id": id, "area_id": area, "status": "CLEARING", "reason": "maintenance", "requested_at": "2026-11-20T08:00:00Z",
		"stalled": false, "robots_inside": in}
}

func problemIs(t *testing.T, got map[string]any, status int, slug, title, detail string) {
	t.Helper()
	want := map[string]any{"type": "https://errors.amr-fleet-control.warehouse-systems.dev/" + slug, "title": title, "status": float64(status),
		"code": slug, "detail": detail}
	instance, _ := got["instance"].(string)
	delete(got, "instance")
	if !reflect.DeepEqual(got, want) || instance == "" {
		t.Errorf("problem = %v (instance %q), want %v", got, instance, want)
	}
}

// Two closures in turn: each answers 202 with its Location and exact view; the second leaves the first alone.
func TestARequestedClosureAnswers202WithItsLocationAndViewAndTheSecondLeavesTheFirstAlone(t *testing.T) {
	a := newClosureAPI(t)
	rec, got := a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-1", "A1", "maintenance"), "k1")
	if want := clearingView("cl-1", "A1"); !reflect.DeepEqual(got, want) || rec.Header().Get("Location") != "/fleets/AMR1/area-closures/cl-1" ||
		rec.Header().Get("Idempotency-Replayed") != "" || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("first = %v, Location %q, want %v", got, rec.Header().Get("Location"), want)
	}
	rec, got = a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-2", "A2", "maintenance"), "k2")
	if want := clearingView("cl-2", "A2"); !reflect.DeepEqual(got, want) || rec.Header().Get("Location") != "/fleets/AMR1/area-closures/cl-2" {
		t.Fatalf("second = %v, Location %q, want %v", got, rec.Header().Get("Location"), want)
	}
	if _, first := a.expect(http.StatusOK, "GET", pathClosure, "/fleets/AMR1/area-closures/cl-1", "", ""); !reflect.DeepEqual(first, clearingView("cl-1", "A1")) {
		t.Fatalf("the first closure after the second = %v", first)
	}
	if a.rows.saves != 2 {
		t.Fatalf("saves = %d, want 2", a.rows.saves)
	}
}

// The robots inside, the stall and the clearing time are the use case's: a robot inside A1 keeps it CLEARING.
func TestAClosureWithARobotInsideListsItAndAClearedOneHasItsClearingTime(t *testing.T) {
	a := newClosureAPI(t)
	a.moveTo("R1", "A1b")
	_, got := a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-1", "A1", "maintenance"), "k1")
	if want := clearingView("cl-1", "A1", "R1"); !reflect.DeepEqual(got, want) {
		t.Fatalf("view = %v, want %v", got, want)
	}
	a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-2", "A2", "maintenance"), "k2")
	a.tick()
	_, closed := a.expect(http.StatusOK, "GET", pathClosure, "/fleets/AMR1/area-closures/cl-2", "", "")
	want := clearingView("cl-2", "A2")
	want["status"], want["cleared_at"] = "CLOSED", "2026-11-20T08:00:00Z"
	if !reflect.DeepEqual(closed, want) {
		t.Fatalf("A2 after a tick = %v, want %v", closed, want)
	}
	if _, still := a.expect(http.StatusOK, "GET", pathClosure, "/fleets/AMR1/area-closures/cl-1", "", ""); still["status"] != "CLEARING" {
		t.Fatalf("A1 with a robot inside = %v", still)
	}
}

func TestReplayingARequestWithTheSameKeyAndBodyIsTheStoredAnswerAndSavesOnce(t *testing.T) {
	a := newClosureAPI(t)
	first, body := a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-1", "A1", "maintenance"), "k1")
	again, replay := a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-1", "A1", "maintenance"), "k1")
	if again.Header().Get("Idempotency-Replayed") != "true" || !reflect.DeepEqual(replay, body) || again.Body.String() != first.Body.String() ||
		again.Header().Get("Location") != "/fleets/AMR1/area-closures/cl-1" || a.rows.saves != 1 {
		t.Fatalf("replay = %v replayed %q saves %d", replay, again.Header().Get("Idempotency-Replayed"), a.rows.saves)
	}
	// The same closure id under another key is the use case's own repeat: the same view, still one save.
	other, view := a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-1", "A1", "maintenance"), "k9")
	if !reflect.DeepEqual(view, body) || other.Header().Get("Idempotency-Replayed") != "" || a.rows.saves != 1 {
		t.Fatalf("repeat of the current closure = %v saves %d", view, a.rows.saves)
	}
}

func TestTheSameKeyWithAnotherBodyIs409AndNoKeyIs400(t *testing.T) {
	a := newClosureAPI(t)
	a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-1", "A1", "maintenance"), "k1")
	_, got := a.expect(http.StatusConflict, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-2", "A2", "maintenance"), "k1")
	problemIs(t, got, 409, "idempotency-key-reused", "Idempotency-Key was already used with a different request", got["detail"].(string))
	_, got = a.expect(http.StatusBadRequest, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-2", "A2", "maintenance"), "")
	if got["code"] != "idempotency-key-required" {
		t.Fatalf("no key = %v", got)
	}
	if a.rows.saves != 1 {
		t.Fatalf("saves = %d, want only the first", a.rows.saves)
	}
}

// Another area's closure id is invalid; another id on a closing area is refused RETRYABLE, so the key is free again
// once the closure was reopened.
func TestTheIdOfAnotherAreasClosureIs400AndAnotherIdOnAClosingAreaIs409ThenFreeAfterAReopening(t *testing.T) {
	a := newClosureAPI(t)
	a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-1", "A1", "maintenance"), "k1")
	_, got := a.expect(http.StatusBadRequest, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-1", "A2", "maintenance"), "k2")
	problemIs(t, got, 400, "invalid-parameter", "Parameter is invalid", "invalid request: closure id cl-1 belongs to area A1")
	_, got = a.expect(http.StatusConflict, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-9", "A1", "other"), "k3")
	problemIs(t, got, 409, "area-already-closing", "The area is already closing under another closure id", "the area already has an open closure: A1 is closing under cl-1")
	a.expect(http.StatusOK, "POST", pathReopen, "/fleets/AMR1/area-closures/cl-1/reopening", "", "k4")
	again, view := a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-9", "A1", "other"), "k3")
	want := clearingView("cl-9", "A1")
	want["reason"] = "other"
	if !reflect.DeepEqual(view, want) || again.Header().Get("Idempotency-Replayed") != "" {
		t.Fatalf("the key of the refused request after a reopening = %v replayed %q, want it executed", view, again.Header().Get("Idempotency-Replayed"))
	}
}

func TestAnUnknownAreaIs422AndAnUnknownFleetIs404ForEveryRoute(t *testing.T) {
	a := newClosureAPI(t)
	_, got := a.expect(http.StatusUnprocessableEntity, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-1", "A9", "maintenance"), "k1")
	problemIs(t, got, 422, "area-not-found", "The area was not found on this fleet's map", "area not found: A9")
	for _, c := range []struct{ method, template, path, body string }{
		{"POST", pathClosures, "/fleets/AMR9/area-closures", closeBody("cl-1", "A1", "maintenance")},
		{"GET", pathClosures, "/fleets/AMR9/area-closures", ""},
		{"GET", pathClosure, "/fleets/AMR9/area-closures/cl-1", ""},
		{"POST", pathReopen, "/fleets/AMR9/area-closures/cl-1/reopening", ""},
	} {
		_, got := a.expect(http.StatusNotFound, c.method, c.template, c.path, c.body, map[bool]string{true: "k", false: ""}[c.method == "POST"])
		problemIs(t, got, 404, "fleet-not-found", "Fleet not found", "fleet not found: AMR9")
	}
}

// Each invalid body is its own 400 with the exact slug and detail; nothing is saved.
func TestInvalidClosureBodiesAre400WithTheirSlugAndDetail(t *testing.T) {
	a := newClosureAPI(t)
	long := strings.Repeat("r", 201)
	for name, c := range map[string]struct{ body, slug, detail string }{
		"empty reason":      {closeBody("cl-1", "A1", ""), "invalid-parameter", "invalid request: invalid area closure: the reason is empty"},
		"blank reason":      {closeBody("cl-1", "A1", "   "), "invalid-parameter", "invalid request: invalid area closure: the reason is empty"},
		"too long reason":   {closeBody("cl-1", "A1", long), "invalid-parameter", "invalid request: invalid area closure: the reason is longer than 200 characters"},
		"empty closure id":  {closeBody("", "A1", "m"), "invalid-parameter", "parameter is invalid: closure_id must be 1 to 128 characters without control characters"},
		"empty area id":     {closeBody("cl-1", "", "m"), "invalid-parameter", "parameter is invalid: area_id must be 1 to 128 characters without control characters"},
		"long closure id":   {closeBody(strings.Repeat("c", 129), "A1", "m"), "invalid-parameter", "parameter is invalid: closure_id must be 1 to 128 characters without control characters"},
		"NUL in the reason": {`{"closure_id":"cl-1","area_id":"A1","reason":"a\u0000b"}`, "invalid-parameter", "parameter is invalid: reason must not contain control characters"},
		"NUL in the area":   {`{"closure_id":"cl-1","area_id":"A\u00001","reason":"m"}`, "invalid-parameter", "parameter is invalid: area_id must be 1 to 128 characters without control characters"},
		"newline in reason": {`{"closure_id":"cl-1","area_id":"A1","reason":"a\nb"}`, "invalid-parameter", "parameter is invalid: reason must not contain control characters"},
		"unknown key":       {`{"closure_id":"cl-1","area_id":"A1","reason":"m","extra":1}`, "bad-request", `request body is not valid JSON for this operation: json: unknown field "extra"`},
		"malformed JSON":    {`{"closure_id":`, "bad-request", "request body is not valid JSON for this operation: unexpected EOF"},
		"empty body":        {``, "bad-request", "request body is not valid JSON for this operation: EOF"},
		"missing reason":    {`{"closure_id":"cl-1","area_id":"A1"}`, "invalid-parameter", "invalid request: invalid area closure: the reason is empty"},
	} {
		rec := a.do("POST", "/fleets/AMR1/area-closures", c.body, "k-"+name)
		got := decode(t, rec)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d %s, want 400", name, rec.Code, rec.Body)
			continue
		}
		problemIs(t, got, 400, c.slug, map[string]string{"invalid-parameter": "Parameter is invalid", "bad-request": "Malformed request"}[c.slug], c.detail)
	}
	if a.rows.saves != 0 {
		t.Fatalf("an invalid request saved %d rows", a.rows.saves)
	}
}

// A closure id with a space or a slash is a path segment in the Location, escaped.
func TestTheLocationEscapesAClosureIDThatIsNotAPathSegment(t *testing.T) {
	a := newClosureAPI(t)
	rec, got := a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl 1/x", "A1", "maintenance"), "k1")
	if got["closure_id"] != "cl 1/x" || rec.Header().Get("Location") != "/fleets/AMR1/area-closures/cl%201%2Fx" {
		t.Fatalf("closure %v Location %q", got["closure_id"], rec.Header().Get("Location"))
	}
}
