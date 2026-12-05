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

// A map without traffic areas lists an empty, non-nil Areas slice: every surface publishes `areas: []`.
func TestTheFleetViewOfAMapWithoutAreasIsAnEmptySlice(t *testing.T) {
	h := newHarness(t, floor(t), nil)
	f, err := h.svc.Fleet(ctx, "AMR1")
	if err != nil || f.Areas == nil || len(f.Areas) != 0 {
		t.Fatalf("areas = %#v %v, want an empty slice, never nil", f.Areas, err)
	}
}

// A fleet row of ANOTHER map version is not rehydrated, as the unit of work's load: its reservations
// belong to a map that was retired (canvas decision D14), so nobody is listed inside rather than a
// stale holder - and a row naming an element the map no longer has is no error.
func TestTheFleetViewIgnoresAFleetRowOfAnotherMapVersion(t *testing.T) {
	h := newHarness(t, dockFloor(t), nil)
	h.online("R1", "P1", 90)
	h.online("R2", "P2", 90)
	rec, found, err := h.fleets.Get(ctx, "AMR1")
	if err != nil || !found {
		t.Fatalf("fleet row = %+v %v %v", rec, found, err)
	}
	rec.MapVersion, rec.Reservations = "v0-retired", fleetmap.State{Nodes: map[string]string{"P1": "EMU/R1", "P2": "EMU/R2"}}
	if err := h.fleets.Save(ctx, "AMR1", rec); err != nil {
		t.Fatal(err)
	}
	f, err := h.svc.Fleet(ctx, "AMR1")
	if err != nil {
		t.Fatalf("Fleet on a row of a retired map version = %v", err)
	}
	if dock := areaOf(t, f, "DOCK"); dock.RobotsInside == nil || len(dock.RobotsInside) != 0 {
		t.Fatalf("DOCK robots inside = %#v, want nobody (the row is of a retired map version)", dock.RobotsInside)
	}
	rec.Reservations = fleetmap.State{Nodes: map[string]string{"GONE": "EMU/R1"}}
	if err := h.fleets.Save(ctx, "AMR1", rec); err != nil {
		t.Fatal(err)
	}
	if f, err = h.svc.Fleet(ctx, "AMR1"); err != nil {
		t.Fatalf("a retired row naming a dropped element must not fail the fleet view: %v", err)
	}
	if dock := areaOf(t, f, "DOCK"); len(dock.RobotsInside) != 0 {
		t.Fatalf("DOCK robots inside = %#v, want nobody", dock.RobotsInside)
	}
	// The write side starts from the same empty map (its load has the same guard): the robots' next
	// state reports re-reserve their nodes (hold), the row is saved under the current version again,
	// and the view lists both holders.
	h.report("R1", func(*robot.Report) {})
	h.report("R2", func(*robot.Report) {})
	f, err = h.svc.Fleet(ctx, "AMR1")
	if err != nil {
		t.Fatal(err)
	}
	checkDockedAreas(t, f)
}

// The reader (cmd/mcp, cmd/a2a) lists the areas the service lists: the static fields from the map,
// the robots inside from the fleet row, read through ports.Reservations without a lock.
func TestTheReaderListsTheAreasTheServiceLists(t *testing.T) {
	h := newHarness(t, dockFloor(t), nil)
	h.online("R1", "P1", 90)
	h.online("R2", "P2", 90)
	f, err := h.svc.Fleet(ctx, "AMR1")
	if err != nil {
		t.Fatal(err)
	}
	ro, err := usecases.NewReader(h.m, usecases.DefaultConfig(), h.robots, h.missions, h.fleets, h.closures, h.clock)
	if err != nil {
		t.Fatal(err)
	}
	rf, err := ro.Fleet(ctx, "AMR1")
	if err != nil || !reflect.DeepEqual(rf.Areas, f.Areas) {
		t.Fatalf("the reader's areas = %+v %v, want the service's %+v", rf.Areas, err, f.Areas)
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
