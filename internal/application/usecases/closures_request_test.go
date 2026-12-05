package usecases

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

func TestRequestClosureStartsClearingTheRequestedAreaAndSavesItOnceRaisingNothing(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.online("R2", "A2p", 90)
	at := utT0.Add(5 * time.Minute)
	h.clock.Set(at)
	h.inUnit(func(*unit) error { return nil }) // a unit that has already recorded the fleet's capacity
	before, saves := len(h.events.All()), len(h.count.saved)
	for _, c := range []struct {
		area, id string
		handoffs []string
		inside   []robot.ID
	}{{"A2", "cl-2", []string{"H2"}, []robot.ID{{Manufacturer: "EMU", SerialNumber: "R2"}}}, {"A1", "cl-1", []string{"H1A", "H1B"}, []robot.ID{}}} {
		v := h.mustRequest(c.area, c.id)
		want := ClosureView{ClosureID: c.id, AreaID: c.area, Status: "CLEARING", Reason: "maintenance", RequestedAt: at, RobotsInside: c.inside}
		if !reflect.DeepEqual(v, want) {
			t.Errorf("view of %s = %+v, want %+v", c.area, v, want)
		}
		row := h.row(c.area)
		wantRow := closure.State{FleetID: "AMR1", AreaID: c.area, ClosureID: c.id, Status: closure.StatusClearing, Reason: "maintenance",
			MapVersion: "v7", HandoffPointIDs: c.handoffs, RequestedAt: at, ClearingSince: at}
		if !reflect.DeepEqual(row, wantRow) {
			t.Errorf("row of %s = %+v, want %+v", c.area, row, wantRow)
		}
	}
	if got := len(h.count.saved) - saves; got != 2 {
		t.Errorf("%d saves for two requests, want one each", got)
	}
	if got := len(h.events.All()) - before; got != 0 {
		t.Errorf("a request raised %d events, want none", got)
	}
}

func TestRequestClosureRepeatedWithTheSameIdChangesNothingAndSavesNothing(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	first := h.mustRequest("A1", "cl-1")
	h.mustRequest("A2", "cl-2")
	h.later(time.Minute)
	saves, events := len(h.count.saved), len(h.events.All())
	again, err := h.svc.RequestClosure(utCtx, ClosureRequest{FleetID: "AMR1", ClosureID: "cl-1", AreaID: "A1", Reason: "another reason"})
	if err != nil || !reflect.DeepEqual(again, first) {
		t.Fatalf("replay = %+v %v, want %+v", again, err, first)
	}
	if len(h.count.saved) != saves || len(h.events.All()) != events {
		t.Fatalf("a replay saved %d and raised %d", len(h.count.saved)-saves, len(h.events.All())-events)
	}
	if h.row("A1").Reason != "maintenance" {
		t.Fatalf("a replay rewrote the row: %+v", h.row("A1"))
	}
}

func TestRequestClosureWithAnotherIdOnAClosingAreaIsRefusedAndKeepsTheClosure(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.mustRequest("A1", "cl-1")
	h.seed(zoneRow("A2", "cl-2", closure.StatusClosed))
	for _, area := range []string{"A1", "A2"} {
		saves, events := len(h.count.saved), len(h.events.All())
		_, err := h.request(area, "cl-new")
		if !errors.Is(err, ErrAlreadyClosing) || !errors.Is(err, closure.ErrAlreadyClosing) {
			t.Errorf("%s: err = %v, want ErrAlreadyClosing", area, err)
		}
		if len(h.count.saved) != saves || len(h.events.All()) != events {
			t.Errorf("%s: a refused request saved or raised", area)
		}
	}
	if h.row("A1").ClosureID != "cl-1" || h.row("A2").ClosureID != "cl-2" {
		t.Fatalf("a refused request replaced a closure: %+v %+v", h.row("A1"), h.row("A2"))
	}
}

func TestRequestClosureErrorsEachKeepTheirOwnValue(t *testing.T) {
	long := strings.Repeat("x", closure.MaxReasonLength+1)
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing), closure.State{FleetID: "AMR1", AreaID: "A2", Status: closure.StatusOpen, HandoffPointIDs: []string{}})
	for name, c := range map[string]struct {
		req  ClosureRequest
		want error
		msg  string
	}{
		"unknown fleet":   {ClosureRequest{FleetID: "NOPE", ClosureID: "c", AreaID: "A2", Reason: "r"}, ErrFleetNotFound, "NOPE"},
		"empty area":      {ClosureRequest{FleetID: "AMR1", ClosureID: "c", AreaID: "", Reason: "r"}, ErrInvalidRequest, "area_id"},
		"unknown area":    {ClosureRequest{FleetID: "AMR1", ClosureID: "c", AreaID: "A9", Reason: "r"}, ErrAreaNotFound, "A9"},
		"blank reason":    {ClosureRequest{FleetID: "AMR1", ClosureID: "c", AreaID: "A2", Reason: "  \t"}, ErrInvalidRequest, "reason"},
		"long reason":     {ClosureRequest{FleetID: "AMR1", ClosureID: "c", AreaID: "A2", Reason: long}, ErrInvalidRequest, "longer"},
		"empty closure":   {ClosureRequest{FleetID: "AMR1", ClosureID: "", AreaID: "A2", Reason: "r"}, ErrInvalidRequest, "closure id is empty"},
		"id of the other": {ClosureRequest{FleetID: "AMR1", ClosureID: "cl-1", AreaID: "A2", Reason: "r"}, ErrInvalidRequest, "belongs to area A1"},
	} {
		saves, events := len(h.count.saved), len(h.events.All())
		_, err := h.svc.RequestClosure(utCtx, c.req)
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%s: err = %v, want %v naming %q", name, err, c.want, c.msg)
		}
		for _, other := range []error{ErrFleetNotFound, ErrAreaNotFound, ErrAlreadyClosing} {
			if other != c.want && errors.Is(err, other) {
				t.Errorf("%s: err is also %v", name, other)
			}
		}
		if len(h.count.saved) != saves || len(h.events.All()) != events {
			t.Errorf("%s: saved or raised something", name)
		}
	}
	if row := h.row("A2"); row.Status != closure.StatusOpen || row.ClosureID != "" {
		t.Fatalf("a refused request changed A2: %+v", row)
	}
}

func TestRequestClosureOnAMapWithoutAreasIsAreaNotFound(t *testing.T) {
	h := newZoneHOn(t, func() fleetmapSpec { s := zoneSpec(); s.Areas = nil; return s }(), nil)
	if _, err := h.request("A1", "cl-1"); !errors.Is(err, ErrAreaNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestRequestClosureOfAReopenedClosuresIdIsRefusedAndLeavesTheAreaOpen(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.mustRequest("A1", "cl-1")
	if _, err := h.svc.ReopenClosure(utCtx, "AMR1", "cl-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.request("A1", "cl-1"); !errors.Is(err, ErrInvalidRequest) || !strings.Contains(err.Error(), "reopened") {
		t.Fatalf("a delayed repeat of the old request = %v", err)
	}
	if h.row("A1").Status != closure.StatusOpen {
		t.Fatalf("the delayed repeat closed the area again: %+v", h.row("A1"))
	}
	if _, err := h.request("A1", "cl-3"); err != nil || h.row("A1").Status != closure.StatusClearing {
		t.Fatalf("a new id on the reopened area = %v, %+v", err, h.row("A1"))
	}
}

func TestRequestClosureAnswersReadOnlyOnAReadOnlyService(t *testing.T) {
	h := newZoneH(t, nil)
	ro, err := NewReader(h.svc.m, DefaultConfig(), h.svc.d.Robots, h.svc.d.Missions, h.fleets, h.rows, h.clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ro.RequestClosure(utCtx, ClosureRequest{FleetID: "AMR1", ClosureID: "c", AreaID: "A1", Reason: "r"}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("request = %v", err)
	}
	if _, err := ro.ReopenClosure(utCtx, "AMR1", "c"); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("reopen = %v", err)
	}
}

func TestRequestClosureFailsTheUnitWhenTheClosuresCannotBeReadOrSaved(t *testing.T) {
	boom := errors.New("closures down")
	for name, tune := range map[string]func(*faultyClosures){"list": func(f *faultyClosures) { f.listErr = boom }, "save": func(f *faultyClosures) { f.saveErr = boom }} {
		h := newZoneH(t, nil)
		h.online("R1", "P1", 90)
		tune(h.rows)
		before := len(h.events.All())
		if _, err := h.request("A1", "cl-1"); !errors.Is(err, boom) {
			t.Errorf("%s: err = %v, want the closures failure", name, err)
		}
		if got := len(h.events.All()); got != before {
			t.Errorf("%s: the failed unit appended %d events", name, got-before)
		}
	}
}

func TestRequestClosureAndReopenSaveWithTheUnitsContext(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	ctx := context.WithValue(utCtx, unitCtxKey{}, "the unit")
	h.rows.saveCtx = nil
	if _, err := h.svc.RequestClosure(ctx, ClosureRequest{FleetID: "AMR1", ClosureID: "cl-1", AreaID: "A1", Reason: "r"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.ReopenClosure(ctx, "AMR1", "cl-1"); err != nil {
		t.Fatal(err)
	}
	if want := []any{"the unit", "the unit"}; !reflect.DeepEqual(h.rows.saveCtx, want) {
		t.Fatalf("save contexts = %v, want %v", h.rows.saveCtx, want)
	}
}

func TestReopenClosureOfAnUnknownIdFailsBeforeAnythingIsSaved(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing), closure.State{FleetID: "AMR1", AreaID: "A2", Status: closure.StatusOpen, HandoffPointIDs: []string{}})
	for _, id := range []string{"cl-9", "A1", ""} { // an area id and a blank id are no closure ids
		events := len(h.events.All())
		v, err := h.svc.ReopenClosure(utCtx, "AMR1", id)
		if !errors.Is(err, ErrClosureNotFound) || !reflect.DeepEqual(v, ClosureView{}) {
			t.Errorf("id %q: %+v %v, want ErrClosureNotFound and no view", id, v, err)
		}
		if len(h.count.saved) != 0 || len(h.events.All()) != events {
			t.Errorf("id %q: saved %d, raised %d", id, len(h.count.saved), len(h.events.All())-events)
		}
	}
	if _, err := h.svc.ReopenClosure(utCtx, "NOPE", "cl-1"); !errors.Is(err, ErrFleetNotFound) {
		t.Fatalf("unknown fleet = %v", err)
	}
}

func TestReopenClosureReopensOnlyTheClosureOfThatId(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.online("R2", "A2p", 90) // a robot inside the area that is reopened: the view still lists nobody
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing), zoneRow("A2", "cl-2", closure.StatusClosed))
	h.later(time.Minute)
	saves := len(h.count.saved)
	v, err := h.svc.ReopenClosure(utCtx, "AMR1", "cl-2")
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != "OPEN" || v.AreaID != "A2" || v.ClosureID != "cl-2" || v.RobotsInside == nil || len(v.RobotsInside) != 0 {
		t.Fatalf("view = %+v, want the OPEN closure of A2 with no robots inside ([] not nil)", v)
	}
	if h.row("A1").Status != closure.StatusClearing || h.row("A2").Status != closure.StatusOpen || !h.row("A2").ReopenedAt.Equal(utT0.Add(time.Minute)) {
		t.Fatalf("rows: %+v / %+v", h.row("A1"), h.row("A2"))
	}
	if len(h.count.saved)-saves != 1 || h.count.saved[len(h.count.saved)-1].AreaID != "A2" {
		t.Fatalf("saved %+v, want only A2", h.count.saved[saves:])
	}
	facts := h.facts()
	want := closure.TrafficAreaReopened{FleetID: "AMR1", AreaID: "A2", ClosureID: "cl-2", MapVersion: "v7", HandoffPointIDs: []string{"H2"}, ReopenedAt: utT0.Add(time.Minute)}
	if len(facts) != 1 || !reflect.DeepEqual(facts[0], want) {
		t.Fatalf("facts = %#v, want %#v", facts, want)
	}
	h.inUnit(func(u *unit) error {
		if got := u.fm.Closing(); !reflect.DeepEqual(got, []string{"A1"}) {
			t.Errorf("closing = %v, want only A1", got)
		}
		return nil
	})
}

func TestReopeningAnAlreadyOpenClosureIsANoOp(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.mustRequest("A1", "cl-1")
	first, err := h.svc.ReopenClosure(utCtx, "AMR1", "cl-1")
	if err != nil {
		t.Fatal(err)
	}
	saves, events := len(h.count.saved), len(h.events.All())
	again, err := h.svc.ReopenClosure(utCtx, "AMR1", "cl-1")
	if err != nil || !reflect.DeepEqual(again, first) {
		t.Fatalf("replay = %+v %v, want %+v", again, err, first)
	}
	if len(h.count.saved) != saves || len(h.events.All()) != events {
		t.Fatalf("a replayed reopening saved %d, raised %d", len(h.count.saved)-saves, len(h.events.All())-events)
	}
}
