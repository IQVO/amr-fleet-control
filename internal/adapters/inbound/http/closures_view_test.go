package http_test

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	ahttp "github.com/IQVO/amr-fleet-control/internal/adapters/inbound/http"
	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// Every time the views write is UTC, whatever zone the view holds.
func TestTheClosureViewWritesEveryTimeInUTC(t *testing.T) {
	zone := time.FixedZone("UTC+3", 3*3600)
	at := time.Date(2026, 11, 20, 11, 0, 0, 0, zone)
	body, err := ahttp.ClosureJSON(usecases.ClosureView{ClosureID: "cl-1", AreaID: "A1", Status: "CLOSED", Reason: "r", RequestedAt: at, ClearedAt: at.Add(time.Minute),
		Stalled: true, RobotsInside: []robot.ID{{Manufacturer: "EMU", SerialNumber: "R1"}}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"closure_id":"cl-1","area_id":"A1","status":"CLOSED","reason":"r","requested_at":"2026-11-20T08:00:00Z","cleared_at":"2026-11-20T08:01:00Z","stalled":true,"robots_inside":[{"manufacturer":"EMU","serial_number":"R1"}]}`
	if string(body) != want {
		t.Fatalf("closure = %s\nwant      %s", body, want)
	}
	body, err = ahttp.WaitingJSON(&usecases.WaitingView{AreaID: "A1", NodeID: "A1a", Since: at, ClosureID: "cl-1", ClosureStatus: "CLEARING"})
	if wantWait := `{"area_id":"A1","node_id":"A1a","since":"2026-11-20T08:00:00Z","closure_id":"cl-1","closure_status":"CLEARING"}`; err != nil || string(body) != wantWait {
		t.Fatalf("waiting = %s %v\nwant      %s", body, err, wantWait)
	}
	if none, _ := ahttp.WaitingJSON(nil); string(none) != "null" {
		t.Fatalf("no wait = %s", none)
	}
}

// A closing area still CLEARING after the clearance timeout is stalled, on the closure read and on the fleet read.
func TestAClosureStalledAfterTheTimeoutSaysSoOnTheClosureAndOnTheFleet(t *testing.T) {
	a := newClosureAPI(t)
	a.moveTo("R1", "A1b")
	a.expect(http.StatusAccepted, "POST", pathClosures, "/fleets/AMR1/area-closures", closeBody("cl-1", "A1", "maintenance"), "k1")
	a.clock.Advance(61 * time.Second)
	a.tick()
	want := clearingView("cl-1", "A1", "R1")
	want["stalled"] = true
	if _, got := a.expect(http.StatusOK, "GET", pathClosure, "/fleets/AMR1/area-closures/cl-1", "", ""); !reflect.DeepEqual(got, want) {
		t.Fatalf("closure = %v, want %v", got, want)
	}
	_, f := a.expect(http.StatusOK, "GET", "/fleets/{fleetId}", "/fleets/AMR1", "", "")
	if got := f["areas"].([]any)[0].(map[string]any)["closure"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("the fleet's closure = %v, want %v", got, want)
	}
}

// A NUL in a path parameter is refused before the use case is reached.
func TestANULInTheClosureIDOfAPathIs400(t *testing.T) {
	a := newClosureAPI(t)
	for _, c := range []struct{ method, template, path, key string }{
		{"GET", pathClosure, "/fleets/AMR1/area-closures/a%00b", ""},
		{"POST", pathReopen, "/fleets/AMR1/area-closures/a%00b/reopening", "k1"},
		{"GET", pathClosures, "/fleets/A%00/area-closures", ""},
	} {
		_, got := a.expect(http.StatusBadRequest, c.method, c.template, c.path, "", c.key)
		if got["code"] != "invalid-parameter" {
			t.Errorf("%s %s = %v", c.method, c.path, got)
		}
	}
}
