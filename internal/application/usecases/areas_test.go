package usecases_test

import (
	"reflect"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// dockFloor is the floor with two traffic areas: DOCK over the parking row P1-P3 (ROBOT_ONLY, 0.5
// m/s, at most 2 robots) and AISLE over E-F-G with the edges E-F and F-G (SHARED, no limit).
func dockFloor(t *testing.T) *fleetmap.Map {
	t.Helper()
	s := floorSpec()
	s.Areas = []fleetmap.AreaSpec{{ID: "DOCK", Kind: fleetmap.AreaRobotOnly, Nodes: []string{"P1", "P2", "P3"}, MaxSpeed: 0.5, MaxRobots: 2},
		{ID: "AISLE", Kind: fleetmap.AreaShared, Nodes: []string{"E", "F", "G"}, Edges: []string{"E-F", "F-G"}}}
	m, err := fleetmap.New(s)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func areaOf(t *testing.T, f usecases.FleetView, id string) usecases.AreaView {
	t.Helper()
	for _, a := range f.Areas {
		if a.AreaID == id {
			return a
		}
	}
	t.Fatalf("the fleet view lists no area %s: %+v", id, f.Areas)
	return usecases.AreaView{}
}

// The fleet view lists the map's areas by id with their kind and limits (no limit is null) and
// the robots holding an element of each, by key, read from the fleet row's reservations.
func TestTheFleetViewListsTheAreasWithTheRobotsInside(t *testing.T) {
	h := newHarness(t, dockFloor(t), nil)
	h.online("R1", "P1", 90)
	h.online("R2", "P2", 90)
	h.leg("C1", "ST1", "ASRS1-IN1") // R1, nearest to ST1, takes it and holds P1, A and ASRS1-OUT1
	f, err := h.svc.Fleet(ctx, "AMR1")
	if err != nil || len(f.Areas) != 2 || f.Areas[0].AreaID != "AISLE" || f.Areas[1].AreaID != "DOCK" {
		t.Fatalf("areas = %+v %v, want AISLE then DOCK", f.Areas, err)
	}
	checkDockedAreas(t, f)
	h.drive("R1", 1, 1) // R1 stands on A: it released P1, so it left DOCK
	f, err = h.svc.Fleet(ctx, "AMR1")
	if err != nil {
		t.Fatal(err)
	}
	if dock := areaOf(t, f, "DOCK"); !reflect.DeepEqual(dock.RobotsInside, []robot.ID{rid("R2")}) {
		t.Fatalf("DOCK after R1 left = %+v", dock)
	}
}

func checkDockedAreas(t *testing.T, f usecases.FleetView) {
	t.Helper()
	aisle := areaOf(t, f, "AISLE")
	if aisle.Kind != "SHARED" || aisle.MaxSpeed != nil || aisle.MaxRobots != nil || aisle.RobotsInside == nil || len(aisle.RobotsInside) != 0 {
		t.Fatalf("AISLE = %+v, want shared, no limit, nobody inside", aisle)
	}
	dock := areaOf(t, f, "DOCK")
	if dock.Kind != "ROBOT_ONLY" || dock.MaxSpeed == nil || *dock.MaxSpeed != 0.5 || dock.MaxRobots == nil || *dock.MaxRobots != 2 ||
		!reflect.DeepEqual(dock.RobotsInside, []robot.ID{rid("R1"), rid("R2")}) {
		t.Fatalf("DOCK = %+v, want robot-only, 0.5 m/s, 2 robots, R1 and R2 inside", dock)
	}
}
