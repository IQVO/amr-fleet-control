package usecases

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/application/vda"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// detourSpec is hallSpec with the bays far from the corridor and a long bypass N0 Y1 Y2 S2 around the hall.
func detourSpec() fleetmap.Spec {
	n := func(id string, x, y float64, k fleetmap.NodeKind, h string) fleetmap.Node {
		return fleetmap.Node{ID: id, X: x, Y: y, Kind: k, HandoffPoint: h}
	}
	e := func(a, b string) fleetmap.Edge { return fleetmap.Edge{ID: a + "-" + b, A: a, B: b} }
	return fleetmap.Spec{FleetID: "AMR1", MapID: "S1", Version: "v1",
		Nodes: []fleetmap.Node{n("S1", 0, 0, fleetmap.Station, "S1"), n("N0", 2, 0, fleetmap.Waypoint, ""), n("M1", 4, 0, fleetmap.Waypoint, ""),
			n("M2", 6, 0, fleetmap.Waypoint, ""), n("M3", 8, 0, fleetmap.Waypoint, ""), n("S2", 10, 0, fleetmap.Station, "S2"),
			n("BY1", 3, -20, fleetmap.Waypoint, ""), n("BY2", 5, -20, fleetmap.Waypoint, ""),
			n("Y1", 2, 60, fleetmap.Waypoint, ""), n("Y2", 10, 60, fleetmap.Waypoint, "")},
		Edges: []fleetmap.Edge{e("S1", "N0"), e("N0", "M1"), e("M1", "M2"), e("M2", "M3"), e("M3", "S2"), e("M1", "BY1"), e("M1", "BY2"),
			e("N0", "Y1"), e("Y1", "Y2"), e("Y2", "S2")},
		Areas: []fleetmap.AreaSpec{{ID: "HALL", Kind: fleetmap.AreaRobotOnly, Nodes: []string{"M1", "M2", "M3", "BY1", "BY2"},
			Edges: []string{"M1-M2", "M2-M3", "M1-BY1", "M1-BY2"}, MaxRobots: 2}},
	}
}

// R3 outside is the nearest to the pickup only through the full hall; a robot inside the hall is farther
// but its route needs no detour. Choose must rank R3 by ITS avoid set (the long bypass), so R1 takes the leg.
func TestChooseRanksACandidateByItsOwnAvoidSet(t *testing.T) {
	h := newUnitH(t, detourSpec(), nil)
	h.online("R1", "BY1", 90)
	h.online("R2", "BY2", 90) // the hall is full
	h.online("R3", "S1", 90)
	v := h.leg("C1", "S2", "S1")
	if v.Status != "ASSIGNED" {
		t.Fatalf("leg = %s", v.Status)
	}
	if lo := h.lastOrder("R1"); lo.OrderID != v.LegID {
		t.Fatalf("the leg must go to R1 (inside, 26 m away) and not to R3 (10 m through the full hall, 130 m around it)")
	}
}

// The leg's route of a robot outside the full hall goes around it.
func TestAssignmentPlansTheWholeLegAroundAFullArea(t *testing.T) {
	h := newUnitH(t, detourSpec(), nil)
	h.online("R1", "BY1", 15) // inside, below the charge threshold: never a candidate
	h.online("R2", "BY2", 15)
	h.online("R3", "S1", 90)
	v := h.leg("C1", "S1", "S2")
	o := h.lastOrder("R3")
	if v.Status != "ASSIGNED" || o.OrderID != v.LegID {
		t.Fatalf("leg = %s, R3 order %v", v.Status, nodeIDsOf(o))
	}
	if got := nodeIDsOf(o); !reflect.DeepEqual(got, []string{"S1", "N0", "Y1", "Y2", "S2"}) {
		t.Fatalf("R3 plans %v, want the bypass around the full hall", got)
	}
}

// A wait for a closing area is re-routed around it after REROUTE_AFTER.
func TestTheWaitForAClosingAreaIsReroutedAroundIt(t *testing.T) {
	h := newUnitH(t, detourSpec(), func(c *Config) { c.ReleaseAhead = 1 })
	h.online("R3", "S1", 90)
	v := h.leg("C1", "S1", "S2")
	if got := nodeIDsOf(h.lastOrder("R3")); got[2] != "M1" {
		t.Fatalf("fixture: the first plan crosses the hall: %v", got)
	}
	h.ack("R3")
	closing := map[string][]string{"HALL": nil}
	h.closing(func(u *unit) error { return u.state(h.reach("R3", 1)) }, closing) // N0, the hall closing
	if w, ok := h.wait(ur3); !ok || w.Blocker != "area:HALL" {
		t.Fatalf("wait = %+v %v", w, ok)
	}
	h.clock.Advance(11 * time.Second) // REROUTE_AFTER is 10 s
	h.closing(func(u *unit) error { u.waits(); return nil }, closing)
	lo := h.lastOrder("R3")
	if lo.UpdateID < 1 || !slices.Contains(nodeIDsOf(lo), "Y1") || lo.OrderID != v.LegID {
		t.Fatalf("R3 not re-routed around the closing hall: update %d %v", lo.UpdateID, nodeIDsOf(lo))
	}
	if _, waiting := h.wait(ur3); waiting {
		t.Fatal("the wait must clear after the re-route")
	}
}

// spurSpec: W0 is a hub; the closing area X (X1 X2) leads to P1 and CH1 (dead ends behind it) and is also the
// SHORT way to P2 and CH2, which can be reached around it through Z1 Z2.
func spurSpec() fleetmap.Spec {
	n := func(id string, x, y float64, k fleetmap.NodeKind) fleetmap.Node {
		return fleetmap.Node{ID: id, X: x, Y: y, Kind: k}
	}
	e := func(a, b string) fleetmap.Edge { return fleetmap.Edge{ID: a + "-" + b, A: a, B: b} }
	return fleetmap.Spec{FleetID: "AMR1", MapID: "S1", Version: "v1",
		Nodes: []fleetmap.Node{n("W0", 0, 0, fleetmap.Waypoint), n("X1", 2, 0, fleetmap.Waypoint), n("X2", 4, 0, fleetmap.Waypoint),
			n("P1", 6, 0, fleetmap.Parking), n("CH1", 5, 1, fleetmap.Charger), n("P2", 4, -3, fleetmap.Parking), n("CH2", 4, 2, fleetmap.Charger),
			n("Z1", 0, 6, fleetmap.Waypoint), n("Z2", 4, 8, fleetmap.Waypoint)},
		Edges: []fleetmap.Edge{e("W0", "X1"), e("X1", "X2"), e("X2", "P1"), e("X2", "CH1"), e("X2", "P2"), e("X2", "CH2"),
			e("W0", "Z1"), e("Z1", "Z2"), e("Z2", "CH2"), e("Z2", "P2")},
		Areas: []fleetmap.AreaSpec{{ID: "X", Kind: fleetmap.AreaRobotOnly, Nodes: []string{"X1", "X2"}, Edges: []string{"X1-X2"}}}}
}

// The nearest charger or parking is a dead end behind the closing
// area; the nearest the robot can REACH is chosen, and its route goes around the area although it is not the shortest.
func TestParkingAndChargingChooseTheNearestReachableTargetAndRouteAroundTheClosingArea(t *testing.T) {
	for _, c := range []struct {
		name    string
		battery float64
		want    []string
	}{{"park", 90, []string{"W0", "Z1", "Z2", "P2"}}, {"charge", 15, []string{"W0", "Z1", "Z2", "CH2"}}} {
		t.Run(c.name, func(t *testing.T) {
			h := newUnitH(t, spurSpec(), nil)
			if err := h.svc.HandleConnection(utCtx, vda.Connection{Robot: h.key("R1"), State: robot.ConnectionOnline, At: h.clock.Now()}); err != nil {
				t.Fatal(err)
			}
			h.closing(func(u *unit) error {
				return u.state(h.state("R1", func(r *robot.Report) { r.LastNodeID, r.Battery = "W0", c.battery }))
			}, map[string][]string{"X": nil})
			if got := nodeIDsOf(h.lastOrder("R1")); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("R1 goes %v, want %v", got, c.want)
			}
		})
	}
}

// A robot found on a node of a full area (after a restart, a map version that lowered the limit, a push) still
// holds the node it stands on: where a robot stands is a fact, and nobody else is sent onto it.
func TestARobotStandingOnANodeOfAFullAreaHoldsIt(t *testing.T) {
	h := newUnitH(t, hallSpec(), nil)
	h.online("R1", "B1", 90)
	h.online("R2", "B2", 90) // the hall is full
	h.online("R3", "M2", 90) // a third robot reported standing in it
	rec, _, _ := h.fleets.Get(utCtx, "AMR1")
	if got := rec.Reservations.Nodes["M2"]; got != ur3 {
		t.Fatalf("M2 is held by %q, want %s (it stands there)", got, ur3)
	}
	h.send(h.state("R1", func(r *robot.Report) { r.LastNodeID = "N0" })) // the hall has room again
	var err error
	h.closing(func(u *unit) error {
		err = u.fm.Reserve("EMU/R4", []string{"M2"}, nil)
		return nil
	}, nil)
	if !errors.Is(err, fleetmap.ErrReserved) {
		t.Fatalf("a fourth robot reserving the node R3 stands on = %v, want ErrReserved", err)
	}
}

// The robot nearest to a leg's pickup may be unable to plan on to its drop (the full hall lies on the only way).
// The leg then goes to the next nearest robot that can, instead of waiting for room in the hall. It must not
// matter whether the robot that cannot sorts before or after the ones that can.
func TestALegGoesToTheNextNearestRobotWhenTheNearestCannotPlanIt(t *testing.T) {
	for _, outsider := range []string{"R0", "R3"} {
		t.Run(outsider+" outside", func(t *testing.T) {
			s := hallSpec()
			for i := range s.Nodes {
				if s.Nodes[i].ID == "B1" || s.Nodes[i].ID == "B2" {
					s.Nodes[i].Kind = fleetmap.Parking // idle robots stay parked in the full hall
				}
			}
			h := newUnitH(t, s, nil)
			h.online("R1", "B1", 90)
			h.online("R2", "B2", 90)
			h.online(outsider, "S1", 90) // nearest to the pickup; its only way to the drop crosses the full hall
			v := h.leg("C1", "S1", "S2")
			if v.Status != "ASSIGNED" {
				t.Fatalf("the leg is %s, want ASSIGNED: a robot inside the hall can serve it", v.Status)
			}
			if got := robotsOrderedFor(h, v.LegID); len(got) != 1 || got[0] == outsider {
				t.Fatalf("the leg's order went to %v, want one robot of the hall", got)
			}
		})
	}
}

// robotsOrderedFor lists the robots of the test fleet that were sent an order for the leg.
func robotsOrderedFor(h *unitH, legID string) []string {
	var out []string
	for _, serial := range []string{"R0", "R1", "R2", "R3"} {
		for _, o := range h.orders(serial) {
			if o.OrderID == legID {
				out = append(out, serial)
			}
		}
	}
	return out
}

// A leg whose pickup is the first node of a full area, with the robot standing right before it, is assigned
// with an empty base: the robot is not sent in until the area has room.
func TestALegPickedUpAtTheFirstNodeOfAFullAreaIsAssignedWithAnEmptyBase(t *testing.T) {
	s := hallSpec()
	for i := range s.Nodes {
		if s.Nodes[i].ID == "M1" {
			s.Nodes[i].HandoffPoint, s.Nodes[i].Kind = "H1", fleetmap.Station
		}
	}
	h := newUnitH(t, s, nil)
	h.online("R1", "B1", 90)
	h.online("R2", "B2", 90) // the hall is full
	h.online("R3", "N0", 90)
	v, err := h.svc.RequestLeg(utCtx, LegRequest{FleetID: "AMR1", ContainerID: "C1", From: "H1", To: "S1"})
	if err != nil || v.Status != "ASSIGNED" {
		t.Fatalf("RequestLeg = %v, %v, want ASSIGNED", v.Status, err)
	}
	rec, _, _ := h.fleets.Get(utCtx, "AMR1")
	if got := rec.Reservations.Nodes["M1"]; got != "" {
		t.Fatalf("M1, the first node of the full hall, is held by %q: the base must stay outside", got)
	}
}
