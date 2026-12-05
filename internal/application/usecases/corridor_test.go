package usecases_test

import (
	"reflect"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
	"github.com/IQVO/amr-fleet-control/internal/application/vda"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// hallSpec is one corridor with the two-robot area HALL in its middle and no way around it: S1 and
// S2 are stations, ST9 a second station beyond S2. The hall covers M1, M2, M3, the two side bays B1
// and B2 off M2 and the edges between them, at most 2 robots, no speed limit: two robots standing
// in the bays fill it while the corridor itself stays free. A base released one node ahead stops on
// N0, the node before the hall, so a robot that enters the corridor from S1 holds nothing of it.
func hallSpec() fleetmap.Spec {
	n := func(id string, x, y float64, k fleetmap.NodeKind, h string) fleetmap.Node {
		return fleetmap.Node{ID: id, X: x, Y: y, Kind: k, HandoffPoint: h}
	}
	e := func(a, b string) fleetmap.Edge { return fleetmap.Edge{ID: a + "-" + b, A: a, B: b} }
	return fleetmap.Spec{FleetID: "AMR1", MapID: "S1", Version: "v1",
		Nodes: []fleetmap.Node{n("S1", 0, 0, fleetmap.Station, "S1"), n("N0", 2, 0, fleetmap.Waypoint, ""), n("M1", 4, 0, fleetmap.Waypoint, ""),
			n("M2", 6, 0, fleetmap.Waypoint, ""), n("M3", 8, 0, fleetmap.Waypoint, ""), n("S2", 10, 0, fleetmap.Station, "S2"),
			n("ST9", 12, 0, fleetmap.Station, "ST9"), n("B1", 6, -2, fleetmap.Waypoint, ""), n("B2", 6, 2, fleetmap.Waypoint, "")},
		Edges: []fleetmap.Edge{e("S1", "N0"), e("N0", "M1"), e("M1", "M2"), e("M2", "M3"), e("M3", "S2"), e("S2", "ST9"),
			e("M2", "B1"), e("M2", "B2")},
		Areas: []fleetmap.AreaSpec{{ID: "HALL", Kind: fleetmap.AreaRobotOnly, Nodes: []string{"M1", "M2", "M3", "B1", "B2"},
			Edges: []string{"M1-M2", "M2-M3", "M2-B1", "M2-B2"}, MaxRobots: 2}},
	}
}

func hallFloor(t *testing.T) *fleetmap.Map {
	t.Helper()
	m, err := fleetmap.New(hallSpec())
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// assertHoldsNothingOfTheHall fails when the robot holds a node or an edge of the hall.
func assertHoldsNothingOfTheHall(t *testing.T, h *harness, serial string) {
	t.Helper()
	rec, _, _ := h.fleets.Get(ctx, "AMR1")
	for _, id := range []string{"M1", "M2", "M3", "M1-M2", "M2-M3"} {
		if rec.Reservations.Nodes[id] == "EMU/"+serial || rec.Reservations.Edges[id] == "EMU/"+serial {
			t.Fatalf("%s reserved %s of the full hall: %+v", serial, id, rec.Reservations)
		}
	}
}

func hallWait(t *testing.T, h *harness, serial string) fleetmap.Wait {
	t.Helper()
	rec, _, _ := h.fleets.Get(ctx, "AMR1")
	w, ok := rec.Reservations.Waits["EMU/"+serial]
	if !ok {
		t.Fatalf("%s does not wait: %+v", serial, rec.Reservations.Waits)
	}
	return w
}

// The third robot waits outside a two-robot area: two robots stand in the hall's bays, so it is
// full while its corridor is free. A third robot with a leg through it, holding nothing of the
// hall, extends its base only up to the node before it and waits there for the lower-keyed robot
// inside. Once one of the two has left the hall completely, the third extends into it.
func TestTheThirdRobotWaitsOutsideATwoRobotArea(t *testing.T) {
	h := newHarness(t, hallFloor(t), func(c *usecases.Config) { c.ReleaseAhead = 1 })
	h.online("R3", "S1", 90)
	v := h.leg("C1", "S1", "S2")
	o := h.lastOrder("R3")
	if o.OrderID != v.LegID {
		t.Fatalf("R3's leg went to another robot: %+v", v)
	}
	assertBase(t, o, "S1", "N0")
	h.online("R2", "B2", 90) // inside first
	h.online("R1", "B1", 90) // inside second: the hall is full
	h.ack("R3")
	h.reach("R3", 1) // N0
	assertWaitsFor(t, h, "R3", "M1", "R1")
	if lo := h.lastOrder("R3"); lo.UpdateID != 0 {
		t.Fatalf("R3 was extended into the full hall: %+v", lo)
	}
	assertHoldsNothingOfTheHall(t, h, "R3")
	// One of the two takes a leg that leads it out of the hall on the far side and drives it out
	// completely.
	v2 := h.leg("C2", "S2", "ST9")
	leaver := v2.Robot.SerialNumber
	if leaver != "R1" && leaver != "R2" {
		t.Fatalf("the leg at S2 went to %s, want a robot inside the hall", leaver)
	}
	if lo := h.lastOrder(leaver); lo.Nodes[0].ID != "B"+leaver[1:] {
		t.Fatalf("%s inside the hall was not sent from its bay: %+v", leaver, nodeIDs(lo))
	}
	h.drive(leaver, 1, 3) // M2, M3, S2: it holds nothing of the hall any more
	lo := h.lastOrder("R3")
	if lo.UpdateID != 1 || nodeIDs(lo)[0] != "N0" {
		t.Fatalf("R3 must be extended into the hall once it has room: %+v", lo)
	}
	assertBase(t, lo, "N0", "M1")
	rec, _, _ := h.fleets.Get(ctx, "AMR1")
	if _, waiting := rec.Reservations.Waits["EMU/R3"]; waiting {
		t.Fatal("the wait must clear")
	}
	if rec.Reservations.Nodes["M1"] != "EMU/R3" {
		t.Fatalf("M1 held by %q, want R3", rec.Reservations.Nodes["M1"])
	}
}

// assertBase fails unless the order releases exactly the nodes want (and the edge into each but
// the first), and nothing more.
func assertBase(t *testing.T, o vda.Order, want ...string) {
	t.Helper()
	if got := nodeIDs(o)[:len(want)]; !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %v, want it to start with %v", nodeIDs(o), want)
	}
	if n, e := released(o); n != len(want) || e != len(want)-1 {
		t.Fatalf("base = %d nodes %d edges released, want %d and %d", n, e, len(want), len(want)-1)
	}
}

// assertWaitsFor fails unless the robot waits for node since the start, blocked by the robot or
// the area named.
func assertWaitsFor(t *testing.T, h *harness, serial, node, blocker string) {
	t.Helper()
	w := hallWait(t, h, serial)
	if w.Node != node || w.Blocker != "EMU/"+blocker || !w.Since.Equal(t0) {
		t.Fatalf("%s waits = %+v, want %s blocked by %s since %v", serial, w, node, blocker, t0)
	}
}

// A leg nobody can take without crossing a full area stays QUEUED, and the scheduler answers no
// error: the only robot able to take it is outside the full hall, so it is not chosen. A robot
// inside the hall, once it is assignable, takes it without entering from outside.
func TestALegThroughAFullAreaStaysQueuedUntilARobotInsideCanTakeIt(t *testing.T) {
	h := newHarness(t, hallFloor(t), func(c *usecases.Config) { c.ReleaseAhead = 1 })
	h.online("R2", "B2", 15) // inside, below the charge threshold: never a candidate
	h.online("R1", "B1", 15) // inside: the hall is full
	h.online("R3", "S1", 90)
	v := h.leg("C1", "S2", "S1") // R3's only route to S2 crosses the hall
	if v.Status != "QUEUED" {
		t.Fatalf("the leg is %s, want QUEUED: R3's only route crosses the full hall", v.Status)
	}
	if os := h.orders("R3"); len(os) != 0 {
		t.Fatalf("R3 was sent an order although its leg stayed queued: %+v", os)
	}
	h.report("R1", func(r *robot.Report) { r.Battery = 90 })
	if lo := h.lastOrder("R1"); lo.OrderID != v.LegID {
		t.Fatalf("a robot inside the hall must take the leg: %+v", nodeIDs(lo))
	}
}
