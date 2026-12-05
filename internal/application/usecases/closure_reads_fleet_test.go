package usecases

import (
	"reflect"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

func (h *readsH) fleetView() FleetView {
	h.t.Helper()
	f, err := h.svc.Fleet(utCtx, "AMR1")
	if err != nil {
		h.t.Fatal(err)
	}
	return f
}

func areaView(t *testing.T, f FleetView, id string) AreaView {
	t.Helper()
	for _, a := range f.Areas {
		if a.AreaID == id {
			return a
		}
	}
	t.Fatalf("no area %s in %+v", id, f.Areas)
	return AreaView{}
}

func robotView(t *testing.T, f FleetView, key string) RobotView {
	t.Helper()
	for _, r := range f.Robots {
		if r.ID.Key() == key {
			return r
		}
	}
	t.Fatalf("no robot %s", key)
	return RobotView{}
}

// Each closing area carries its own closure; robots_inside of the area stays the holders, the closure's adds the
// robots standing there.
func TestTheFleetShowsEachClosingAreaWithItsOwnClosureAndKeepsTheHoldersOfTheArea(t *testing.T) {
	h := newReadsH(t)
	f := h.fleetView()
	a1, a2 := areaView(t, f, "A1"), areaView(t, f, "A2")
	if a1.Closure == nil || !reflect.DeepEqual(*a1.Closure, wantA1()) {
		t.Fatalf("A1 closure = %+v, want %+v", a1.Closure, wantA1())
	}
	if a2.Closure == nil || !reflect.DeepEqual(*a2.Closure, wantA2()) {
		t.Fatalf("A2 closure = %+v, want %+v", a2.Closure, wantA2())
	}
	if want := []string{ur1, ur7}; !reflect.DeepEqual(keysOf(a1.RobotsInside), want) {
		t.Fatalf("A1 robots inside = %v, want the holders %v", keysOf(a1.RobotsInside), want)
	}
	if a2.RobotsInside == nil || len(a2.RobotsInside) != 0 {
		t.Fatalf("A2 robots inside = %#v, want no holder (R2 only stands there)", a2.RobotsInside)
	}
}

func TestTheFleetShowsNoClosureForAnOpenRowOrForNoRow(t *testing.T) {
	h := newReadsH(t)
	h.seed(reopenedRow("A1", "cl-1"))
	f := h.fleetView()
	if a1 := areaView(t, f, "A1"); a1.Closure != nil {
		t.Fatalf("A1 is OPEN again: closure = %+v", a1.Closure)
	}
	if a2 := areaView(t, f, "A2"); a2.Closure == nil || a2.Closure.ClosureID != "cl-2" {
		t.Fatalf("A2 = %+v, want its closure still", a2)
	}
	empty := newZoneH(t, nil)
	f, err := empty.svc.Fleet(utCtx, "AMR1")
	if err != nil || len(f.Areas) != 2 || f.Areas[0].Closure != nil || f.Areas[1].Closure != nil {
		t.Fatalf("a fleet without rows = %+v %v", f.Areas, err)
	}
}

// A map without areas has no closure to read: no List and no fleet row read for them.
func TestAMapWithoutAreasPaysNoClosureRead(t *testing.T) {
	spec := zoneSpec()
	spec.Areas = nil
	h := newZoneHOn(t, spec, nil)
	h.online("R1", "P1", 90)
	before := h.count.lists
	f, err := h.svc.Fleet(utCtx, "AMR1")
	if err != nil || len(f.Areas) != 0 || f.Areas == nil {
		t.Fatalf("Fleet = %+v %v", f, err)
	}
	if _, err := h.svc.Robot(utCtx, "AMR1", robot.ID{Manufacturer: "EMU", SerialNumber: "R1"}); err != nil {
		t.Fatal(err)
	}
	if got := h.count.lists - before; got != 0 {
		t.Fatalf("a map without areas listed the closures %d times, want 0", got)
	}
}

func TestAMapWithAreasListsTheClosuresOncePerFleetAndOncePerRobotRead(t *testing.T) {
	h := newReadsH(t)
	before := h.count.lists
	h.fleetView()
	if got := h.count.lists - before; got != 1 {
		t.Fatalf("Fleet listed the closures %d times, want 1", got)
	}
	before = h.count.lists
	if _, err := h.svc.Robot(utCtx, "AMR1", robot.ID{Manufacturer: "EMU", SerialNumber: "R3"}); err != nil {
		t.Fatal(err)
	}
	if got := h.count.lists - before; got != 1 {
		t.Fatalf("Robot listed the closures %d times, want 1", got)
	}
}

func wantWait(area, node, id string, status closure.Status) *WaitingView {
	since := rdWaitA1
	if area == "A2" {
		since = rdWaitA2
	}
	return &WaitingView{AreaID: area, NodeID: node, Since: since, ClosureID: id, ClosureStatus: string(status)}
}

// Two robots wait at two areas: each shows its own area, node, time and closure; a robot waiting for a robot, one
// that waits for nothing and one holding the area show none.
func TestTheFleetShowsTheRobotsWaitingAtEachClosedArea(t *testing.T) {
	h := newReadsH(t)
	f := h.fleetView()
	want := map[string]*WaitingView{ur3: wantWait("A1", "A1a", "cl-1", closure.StatusClearing), ur8: wantWait("A2", "A2a", "cl-2", closure.StatusClosed),
		ur4: nil, ur1: nil, ur2: nil, ur5: nil, ur6: nil, ur7: nil}
	for key, w := range want {
		if got := robotView(t, f, key).WaitingForArea; !reflect.DeepEqual(got, w) {
			t.Errorf("%s waits for %+v, want %+v", key, got, w)
		}
	}
}

func TestARobotReadShowsTheSameWaitAsTheFleetRead(t *testing.T) {
	h := newReadsH(t)
	for key, w := range map[string]*WaitingView{ur3: wantWait("A1", "A1a", "cl-1", closure.StatusClearing), ur8: wantWait("A2", "A2a", "cl-2", closure.StatusClosed), ur4: nil, ur1: nil} {
		r, err := h.svc.Robot(utCtx, "AMR1", robot.ID{Manufacturer: "EMU", SerialNumber: key[len("EMU/"):]})
		if err != nil || !reflect.DeepEqual(r.WaitingForArea, w) {
			t.Errorf("Robot(%s).WaitingForArea = %+v %v, want %+v", key, r.WaitingForArea, err, w)
		}
	}
}

// A wait left behind by a reopening shows nothing until the next tick clears it; so does one for an area without a row.
func TestAWaitForAReopenedAreaOrAnAreaWithoutARowShowsNothing(t *testing.T) {
	h := newReadsH(t)
	h.seed(reopenedRow("A1", "cl-1"))
	f := h.fleetView()
	if got := robotView(t, f, ur3).WaitingForArea; got != nil {
		t.Fatalf("R3 waits for the reopened A1: %+v", got)
	}
	if got := robotView(t, f, ur8).WaitingForArea; got == nil || got.AreaID != "A2" {
		t.Fatalf("R8 = %+v, want its wait for A2 still", got)
	}
	h.svc.d.ClosureReader = &fixedRows{}
	if got := robotView(t, h.fleetView(), ur8).WaitingForArea; got != nil {
		t.Fatalf("a wait for an area without a row = %+v", got)
	}
}

// The prefix of the blocker is the one fleetmap.Refused answers: no copy of it can drift.
func TestTheBlockerFleetmapRefusesWithIsTheOneTheReadAccepts(t *testing.T) {
	h := newReadsH(t)
	fm := fleetmap.NewFleetMap(h.svc.m)
	fm.SetClosing("A1", nil)
	blocker, refused := fm.Refused(ur5, "node", "A1a")
	id, ok := areaOfBlocker(blocker)
	if !refused || !ok || id != "A1" {
		t.Fatalf("Refused = %q %v; the read takes area %q %v", blocker, refused, id, ok)
	}
	if id, ok := areaOfBlocker(ur1); ok {
		t.Fatalf("a robot blocker names the area %q", id)
	}
}
