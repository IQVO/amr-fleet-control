package usecases

import (
	"errors"
	"reflect"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

func wantA1() ClosureView {
	v := wantView("cl-1", "A1", closure.StatusClearing, ur1, ur6, ur7)
	v.Stalled = true
	return v
}

func wantA2() ClosureView {
	v := wantView("cl-2", "A2", closure.StatusClosed, ur2)
	v.ClearedAt = rdClearedAt
	return v
}

// Two closures, each with the robots of its own area: the holder, the robot standing there, the offline one.
func TestClosuresListsBothClosuresInAreaOrderEachWithItsOwnRobots(t *testing.T) {
	h := newReadsH(t)
	got, err := h.svc.Closures(utCtx, "AMR1")
	if want := []ClosureView{wantA1(), wantA2()}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Closures = %+v %v\nwant %+v", got, err, want)
	}
}

// The order is the use case's, not the adapter's.
func TestClosuresSortsTheRowsByAreaIDWhateverTheReaderAnswers(t *testing.T) {
	h := newReadsH(t)
	h.svc.d.ClosureReader = &fixedRows{rows: []closure.State{a2Closed(), a1Clearing()}}
	got, err := h.svc.Closures(utCtx, "AMR1")
	if err != nil || len(got) != 2 || got[0].AreaID != "A1" || got[1].AreaID != "A2" {
		t.Fatalf("Closures = %+v %v, want A1 then A2", got, err)
	}
	if h.svc.d.ClosureReader.(*fixedRows).rows[0].AreaID != "A2" {
		t.Fatal("the reader's own slice was reordered")
	}
}

func TestClosuresWithNoRowIsAnEmptyListNotNil(t *testing.T) {
	h := newZoneH(t, nil)
	got, err := h.svc.Closures(utCtx, "AMR1")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("Closures = %#v %v, want an empty non-nil list", got, err)
	}
}

// An OPEN row is listed (it is the history of its area) with nobody inside, though a robot holds the area; the
// row of an area the map no longer has is listed with nobody inside.
func TestClosuresListsAnOpenRowAndTheRowOfADroppedAreaWithNobodyInside(t *testing.T) {
	h := newReadsH(t)
	gone := zoneRow("GONE", "cl-9", closure.StatusClearing)
	h.seed(reopenedRow("A1", "cl-1"), gone)
	got, err := h.svc.Closures(utCtx, "AMR1")
	open := wantView("cl-1", "A1", closure.StatusOpen)
	dropped := wantView("cl-9", "GONE", closure.StatusClearing)
	if want := []ClosureView{open, wantA2(), dropped}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Closures = %+v %v\nwant %+v", got, err, want)
	}
}

func TestClosureFindsTheRowByItsIDAndNotByItsAreaOrPosition(t *testing.T) {
	h := newReadsH(t)
	for id, want := range map[string]ClosureView{"cl-1": wantA1(), "cl-2": wantA2()} {
		got, err := h.svc.Closure(utCtx, "AMR1", id)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Closure(%s) = %+v %v, want %+v", id, got, err, want)
		}
	}
	for _, id := range []string{"A1", "A2", "", "cl-3"} {
		_, err := h.svc.Closure(utCtx, "AMR1", id)
		if !errors.Is(err, ErrClosureNotFound) || err.Error() != "closure not found: "+id {
			t.Errorf("Closure(%q) = %v, want closure not found: %s", id, err, id)
		}
	}
}

func TestClosureOfAnOpenClosureAndOfADroppedAreaIsFound(t *testing.T) {
	h := newReadsH(t)
	h.seed(reopenedRow("A1", "cl-1"), zoneRow("GONE", "cl-9", closure.StatusClosed))
	if got, err := h.svc.Closure(utCtx, "AMR1", "cl-1"); err != nil || got.Status != "OPEN" || got.RobotsInside == nil || len(got.RobotsInside) != 0 {
		t.Fatalf("an OPEN closure = %+v %v", got, err)
	}
	if got, err := h.svc.Closure(utCtx, "AMR1", "cl-9"); err != nil || got.AreaID != "GONE" || got.Status != "CLOSED" || got.RobotsInside == nil || len(got.RobotsInside) != 0 {
		t.Fatalf("the closure of a dropped area = %+v %v", got, err)
	}
}

func TestTheClosureReadsRefuseAnotherFleetAndPassOnAFailingReader(t *testing.T) {
	h := newReadsH(t)
	for name, call := range map[string]func() error{
		"Closure":  func() error { _, err := h.svc.Closure(utCtx, "AMR9", "cl-1"); return err },
		"Closures": func() error { _, err := h.svc.Closures(utCtx, "AMR9"); return err },
	} {
		if err := call(); !errors.Is(err, ErrFleetNotFound) || err.Error() != "fleet not found: AMR9" {
			t.Errorf("%s of another fleet = %v", name, err)
		}
	}
	boom := errors.New("closures down")
	h.svc.d.ClosureReader = &fixedRows{err: boom}
	for name, call := range map[string]func() error{
		"Closure":  func() error { _, err := h.svc.Closure(utCtx, "AMR1", "cl-1"); return err },
		"Closures": func() error { _, err := h.svc.Closures(utCtx, "AMR1"); return err },
		"Fleet":    func() error { _, err := h.svc.Fleet(utCtx, "AMR1"); return err },
		"Robot": func() error {
			_, err := h.svc.Robot(utCtx, "AMR1", robot.ID{Manufacturer: "EMU", SerialNumber: "R1"})
			return err
		},
	} {
		if err := call(); !errors.Is(err, boom) {
			t.Errorf("%s with a failing reader = %v, want it", name, err)
		}
	}
}

// robotsInside: a holder only, a node only, both counted once, offline, an unregistered holder ignored, sorted.
func TestRobotsInsideHolderNodeBothOfflineUnregisteredAndSorted(t *testing.T) {
	h := newReadsH(t)
	a1, _ := h.svc.m.Area("A1")
	fm, err := fleetmap.Rehydrate(h.svc.m, fleetmap.State{Nodes: map[string]string{"A1a": ur1, "A1c": ur7, "A1b": "EMU/R99"}})
	if err != nil {
		t.Fatal(err)
	}
	got := robotsInside(fm, a1, h.robots())
	if want := []string{ur1, ur6, ur7}; !reflect.DeepEqual(keysOf(got), want) {
		t.Fatalf("robotsInside = %v, want %v (R99 holds A1b but is not registered)", keysOf(got), want)
	}
	if none := robotsInside(fm, a1, nil); none == nil || len(none) != 0 {
		t.Fatalf("robotsInside of nobody = %#v, want empty non-nil", none)
	}
}

// The tick and the closure read share one definition of "inside": the unit's insideOf equals robotsInside over
// the same registry and fleet map, and both name the robots of the fixture.
func TestTheUnitsInsideOfIsTheClosureReadsRobotsInside(t *testing.T) {
	h := newReadsH(t)
	want := map[string][]string{"A1": {ur1, ur6, ur7}, "A2": {ur2}}
	h.inUnit(func(u *unit) error {
		for id, keys := range want {
			a, _ := h.svc.m.Area(id)
			unitSide, readSide := keysOf(u.insideOf(a)), keysOf(robotsInside(u.fm, a, h.robots()))
			if !reflect.DeepEqual(unitSide, readSide) || !reflect.DeepEqual(unitSide, keys) {
				t.Errorf("%s: insideOf = %v, robotsInside = %v, want %v", id, unitSide, readSide, keys)
			}
		}
		return nil
	})
}

// A closure row that happens to be named like the robot a robot waits for does not turn that wait into a wait for
// an area: only the blocker of an area is read as one.
func TestARobotWaitingForARobotShowsNothingEvenWhenAClosureIsNamedLikeThatRobot(t *testing.T) {
	h := newReadsH(t)
	h.seed(zoneRow(ur1, "cl-r1", closure.StatusClearing))
	if got := robotView(t, h.fleetView(), ur4).WaitingForArea; got != nil {
		t.Fatalf("R4 waits for the robot R1, not for an area: %+v", got)
	}
}
