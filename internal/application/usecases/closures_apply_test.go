package usecases

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
)

// Every unit tells the fleet map which areas are closing, from the closure rows it loaded.

func TestClearingAndClosedRowsCloseTheirAreasAtTheStartOfEveryUnit(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90) // outside both areas
	h.online("R2", "A1p", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing), zoneRow("A2", "cl-2", closure.StatusClosed))
	h.inUnit(func(u *unit) error {
		if got := u.fm.Closing(); !reflect.DeepEqual(got, []string{"A1", "A2"}) {
			t.Errorf("closing = %v, want both areas (a CLEARING row and a CLOSED row)", got)
		}
		for _, c := range []struct{ robot, node, blocker string }{{ur1, "A1b", "area:A1"}, {ur1, "A2b", "area:A2"}, {ur2, "A2b", "area:A2"}} {
			if b, refused := u.fm.Refused(c.robot, "node", c.node); !refused || b != c.blocker {
				t.Errorf("%s at %s: refused %v by %q, want refused by %q", c.robot, c.node, refused, b, c.blocker)
			}
		}
		if b, refused := u.fm.Refused(ur2, "node", "A1b"); refused {
			t.Errorf("R2 stands in A1 and must be let move inside it, refused by %q", b)
		}
		return nil
	})
}

func TestAnOpenRowDoesNotCloseItsArea(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	open := zoneRow("A1", "cl-1", closure.StatusOpen)
	open.ReopenedAt = utT0
	h.seed(open, zoneRow("A2", "cl-2", closure.StatusClearing))
	h.inUnit(func(u *unit) error {
		if got := u.fm.Closing(); !reflect.DeepEqual(got, []string{"A2"}) {
			t.Errorf("closing = %v, want only A2: an OPEN row closes nothing", got)
		}
		return nil
	})
}

// A unit always starts from the rows: an area reopened by an earlier unit is open in the next one.
func TestTheNextUnitStartsFromTheRowsNotFromTheLastUnitsFleetMap(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing))
	h.inUnit(func(u *unit) error { return nil })
	open := zoneRow("A1", "cl-1", closure.StatusOpen)
	open.ReopenedAt = utT0
	h.seed(open)
	h.inUnit(func(u *unit) error {
		if got := u.fm.Closing(); len(got) != 0 {
			t.Errorf("closing = %v, want none", got)
		}
		return nil
	})
}

func TestAnInsiderStandingInTheAreaHoldingNothingIsAdmittedAndAnOutsiderIsNot(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.online("R3", "A1q", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing))
	h.inUnit(func(u *unit) error {
		a, _ := u.s.m.Area("A1")
		if got := u.insiders(a); len(got) != 0 {
			t.Errorf("insiders = %v: a robot holding the node it stands on is no listed insider", got)
		}
		u.fm.Retain(ur3, nil, nil) // the robot holds nothing now, but its report puts it in the area
		u.applyClosures()
		if got := u.insiders(a); !reflect.DeepEqual(got, []string{ur3}) {
			t.Errorf("insiders = %v, want [%s]", got, ur3)
		}
		if b, refused := u.fm.Refused(ur3, "node", "A1b"); refused {
			t.Errorf("the insider is refused by %q", b)
		}
		if _, refused := u.fm.Refused(ur1, "node", "A1b"); !refused {
			t.Error("the outsider is admitted")
		}
		return nil
	})
}

func TestInsideOfCountsHoldersAndStandersOnlineOrNotSortedAndNeverNil(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.online("R2", "A1p", 90) // stands in A1
	h.online("R3", "A1q", 90) // stands in A1, then holds nothing
	h.online("R4", "A2p", 90) // another area
	h.inUnit(func(u *unit) error {
		a1, _ := u.s.m.Area("A1")
		u.fm.Retain(ur3, nil, nil)
		if got := keysOf(u.insideOf(a1)); !reflect.DeepEqual(got, []string{ur2, ur3}) {
			t.Errorf("inside A1 = %v, want the one holding and the one only reported there", got)
		}
		// an outsider that holds only an edge into the area counts
		if err := u.fm.Reserve(ur1, nil, []string{"A1a-A1b"}); err != nil {
			return err
		}
		if got := keysOf(u.insideOf(a1)); !reflect.DeepEqual(got, []string{ur1, ur2, ur3}) {
			t.Errorf("inside A1 = %v, want the edge holder too, sorted by key", got)
		}
		a2, _ := u.s.m.Area("A2")
		if got := keysOf(u.insideOf(a2)); !reflect.DeepEqual(got, []string{"EMU/R4"}) {
			t.Errorf("inside A2 = %v", got)
		}
		return nil
	})
	empty := newZoneH(t, nil)
	empty.inUnit(func(u *unit) error {
		a1, _ := u.s.m.Area("A1")
		if got := u.insideOf(a1); got == nil || len(got) != 0 {
			t.Errorf("an empty area answers %#v, want a non-nil empty list", got)
		}
		if got := u.insiders(a1); got == nil || len(got) != 0 {
			t.Errorf("insiders of an empty area = %#v, want a non-nil empty list", got)
		}
		return nil
	})
}

func TestAnOfflineOrStaleRobotInTheAreaCountsAsInside(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R2", "A1p", 90)
	h.later(10 * 60 * 1e9) // ten minutes: stale
	h.tick()
	h.inUnit(func(u *unit) error {
		a1, _ := u.s.m.Area("A1")
		if u.robots[ur2].Online() {
			t.Fatal("the setup robot is still online")
		}
		if got := keysOf(u.insideOf(a1)); !reflect.DeepEqual(got, []string{ur2}) {
			t.Errorf("inside = %v, want the stale robot", got)
		}
		return nil
	})
}

func TestARowOfAnUnknownAreaChangesNothingAndIsReportedOncePerArea(t *testing.T) {
	h := newZoneH(t, nil)
	buf := h.captureWarnings()
	for _, id := range []string{"GONE1", "GONE2"} {
		missingAreaWarned.Delete(id)
	}
	gone := zoneRow("GONE1", "cl-9", closure.StatusClosed)
	gone.HandoffPointIDs = []string{}
	other := gone
	other.AreaID, other.ClosureID = "GONE2", "cl-8"
	h.seed(gone, other)
	for i := 0; i < 3; i++ {
		h.inUnit(func(u *unit) error {
			if got := u.fm.Closing(); len(got) != 0 {
				t.Errorf("closing = %v: a row of an area the map does not have closes nothing", got)
			}
			return nil
		})
	}
	h.tick()
	log := buf.String()
	if n := strings.Count(log, "GONE1"); n != 1 || strings.Count(log, "GONE2") != 1 {
		t.Fatalf("each missing area is reported once per process, got:\n%s", log)
	}
	if !strings.Contains(log, "level=WARN") {
		t.Fatalf("the report is a warning:\n%s", log)
	}
}

// Closing is runtime state: the persisted reservations are the same with or without it.
func TestTheClosingStateIsNeverPartOfTheFleetMapState(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.online("R2", "A1p", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing), zoneRow("A2", "cl-2", closure.StatusClosed))
	h.inUnit(func(u *unit) error {
		closingJSON, _ := json.Marshal(u.fm.State())
		u.fm.SetOpen("A1")
		u.fm.SetOpen("A2")
		openJSON, _ := json.Marshal(u.fm.State())
		if string(closingJSON) != string(openJSON) {
			t.Errorf("closing changed the persisted state:\n%s\n%s", closingJSON, openJSON)
		}
		return nil
	})
}

// A fleet's rows are read for that fleet only: another fleet's row for the same area id is never loaded.
func TestRowsOfAnotherFleetAreNeverLoaded(t *testing.T) {
	h := newZoneH(t, nil)
	foreign := zoneRow("A1", "cl-1", closure.StatusClosed)
	foreign.FleetID = "OTHER"
	h.seed(foreign)
	h.inUnit(func(u *unit) error {
		if len(u.closures) != 0 || len(u.fm.Closing()) != 0 {
			t.Errorf("closures %v, closing %v: another fleet's row was loaded", u.closures, u.fm.Closing())
		}
		return nil
	})
}
