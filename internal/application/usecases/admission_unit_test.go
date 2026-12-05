package usecases

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/adapters/outbound/memory"
	"github.com/IQVO/amr-fleet-control/internal/application/vda"
	"github.com/IQVO/amr-fleet-control/internal/domain/dispatch"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/mission"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// The tests of this file need the unit of work itself: they run a unit whose fleet map was told
// which areas are closing, as every unit of work will once it loads the closures, and read the
// unit's helpers directly. unitH is the smallest service over the memory adapters for them.

var (
	utCtx = context.Background()
	utT0  = time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
)

const (
	ur1 = "EMU/R1"
	ur2 = "EMU/R2"
	ur3 = "EMU/R3"
)

type unitH struct {
	t      *testing.T
	svc    *Service
	clock  *memory.Clock
	down   *memory.Downlink
	fleets *memory.Fleets
	events *memory.Events
	reps   map[string]robot.Report
}

func newUnitH(t *testing.T, s fleetmap.Spec, tune func(*Config)) *unitH {
	t.Helper()
	m, err := fleetmap.New(s)
	if err != nil {
		t.Fatal(err)
	}
	st := memory.NewStore()
	h := &unitH{t: t, clock: memory.NewClock(utT0), down: memory.NewDownlink(), fleets: memory.NewFleets(st),
		events: memory.NewEvents(st), reps: map[string]robot.Report{}}
	cfg := DefaultConfig()
	if tune != nil {
		tune(&cfg)
	}
	h.svc, err = NewService(m, cfg, Deps{UoW: memory.NewUnitOfWork(st), Fleets: h.fleets, Robots: memory.NewRobots(st),
		Missions: memory.NewMissions(st), Closures: memory.NewClosures(st), Sink: h.events, Downlink: h.down, Clock: h.clock, IDs: memory.NewIDs("u"),
		Metrics: memory.NewMetrics(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *unitH) key(serial string) robot.ID {
	return robot.ID{Manufacturer: "EMU", SerialNumber: serial}
}

// state is the robot's next state report: its previous one changed by edit, standing on its node.
func (h *unitH) state(serial string, edit func(*robot.Report)) vda.State {
	rep := h.reps[serial]
	rep.Errors, rep.Actions, rep.InstantActions = slices.Clone(rep.Errors), slices.Clone(rep.Actions), slices.Clone(rep.InstantActions)
	edit(&rep)
	if n, ok := h.svc.m.Node(rep.LastNodeID); ok {
		rep.X, rep.Y = n.X, n.Y
	}
	rep.MapID, rep.At = h.svc.m.MapID(), h.clock.Now().Add(time.Hour)
	h.reps[serial] = rep
	return vda.State{Robot: h.key(serial), Report: rep}
}

func (h *unitH) send(st vda.State) {
	h.t.Helper()
	if err := h.svc.HandleState(utCtx, st); err != nil {
		h.t.Fatal(err)
	}
}

func (h *unitH) online(serial, node string, battery float64) {
	h.t.Helper()
	c := vda.Connection{Robot: h.key(serial), State: robot.ConnectionOnline, At: h.clock.Now()}
	if err := h.svc.HandleConnection(utCtx, c); err != nil {
		h.t.Fatal(err)
	}
	h.send(h.state(serial, func(r *robot.Report) { r.LastNodeID, r.Battery = node, battery }))
}

// closing runs fn in one unit of work whose fleet map was told these areas are closing.
func (h *unitH) closing(fn func(u *unit) error, closing map[string][]string) {
	h.t.Helper()
	err := h.svc.inFleet(utCtx, func(u *unit) error {
		for id, insiders := range closing {
			u.fm.SetClosing(id, insiders)
		}
		return fn(u)
	})
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *unitH) orders(serial string) []vda.Order {
	var out []vda.Order
	for _, o := range h.down.Orders() {
		if o.Robot == h.key(serial) {
			out = append(out, o)
		}
	}
	return out
}

func (h *unitH) lastOrder(serial string) vda.Order {
	h.t.Helper()
	os := h.orders(serial)
	if len(os) == 0 {
		h.t.Fatalf("no order sent to %s", serial)
	}
	return os[len(os)-1]
}

func nodeIDsOf(o vda.Order) []string {
	var out []string
	for _, n := range o.Nodes {
		out = append(out, n.ID)
	}
	return out
}

func (h *unitH) nodeAt(serial string, i int) string {
	h.t.Helper()
	for _, o := range h.orders(serial) {
		for _, n := range o.Nodes {
			if n.Seq == vda.NodeSeq(i) {
				return n.ID
			}
		}
	}
	h.t.Fatalf("no order to %s has route index %d", serial, i)
	return ""
}

// ackState is the robot's state accepting its latest order; ack sends it.
func (h *unitH) ackState(serial string) vda.State {
	o := h.lastOrder(serial)
	return h.state(serial, func(r *robot.Report) {
		if r.OrderID != o.OrderID {
			r.Actions, r.InstantActions, r.Errors = nil, nil, nil
		}
		r.OrderID, r.OrderUpdateID, r.Pending = o.OrderID, o.UpdateID, true
		for _, n := range o.Nodes {
			for _, a := range n.Actions {
				utSetAction(r, robot.ActionState{ID: a.ID, Type: a.Type, Status: robot.ActionWaiting})
			}
		}
	})
}

func (h *unitH) ack(serial string) { h.send(h.ackState(serial)) }

func utSetAction(r *robot.Report, a robot.ActionState) {
	for i := range r.Actions {
		if r.Actions[i].ID == a.ID {
			r.Actions[i].Status = a.Status
			return
		}
	}
	r.Actions = append(r.Actions, a)
}

// reach is the robot's state standing on route index i of its order (sent by the caller inside a
// closing unit, or through send).
func (h *unitH) reach(serial string, i int) vda.State {
	node := h.nodeAt(serial, i)
	return h.state(serial, func(r *robot.Report) { r.LastNodeID, r.LastNodeSeq = node, vda.NodeSeq(i) })
}

func (h *unitH) leg(container, from, to string) LegView {
	h.t.Helper()
	v, err := h.svc.RequestLeg(utCtx, LegRequest{FleetID: "AMR1", ContainerID: container, From: from, To: to})
	if err != nil {
		h.t.Fatal(err)
	}
	return v
}

func (h *unitH) wait(serial string) (fleetmap.Wait, bool) {
	h.t.Helper()
	rec, _, _ := h.fleets.Get(utCtx, "AMR1")
	w, ok := rec.Reservations.Waits[serial]
	return w, ok
}

// hallSpec is one corridor, S1 N0 [M1 M2 M3] S2 ST9, with the two-robot area HALL over M1, M2, M3,
// the side bays B1 and B2 off M2 and the edges between them; S1, S2 and ST9 are stations.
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

var closingHall = map[string][]string{"HALL": {ur2}}

// A closing area keeps an outsider out even when its elements are free: the window stops before the
// area, the robot waits there for the area itself, a blocker no wait-for cycle can pass through,
// and it never reserves an element of the area. A robot inside keeps extending inside.
func TestAClosingAreaStopsAnOutsiderAtItsBoundaryAndKeepsAnInsiderMoving(t *testing.T) {
	h := newUnitH(t, hallSpec(), func(c *Config) { c.ReleaseAhead = 1 })
	h.online("R1", "S1", 90)
	h.leg("C1", "S1", "S2") // R1: base S1 N0, nothing of the hall
	h.online("R2", "S2", 90)
	h.leg("C2", "S2", "S1") // R2: base S2 M3, inside the hall
	h.ack("R1")
	h.closing(func(u *unit) error { return u.state(h.reach("R1", 1)) }, closingHall) // N0, the hall closing
	w, ok := h.wait(ur1)
	if !ok || w.Node != "M1" || w.Blocker != "area:HALL" || !w.Since.Equal(utT0) {
		t.Fatalf("R1 waits = %+v %v, want M1 for area:HALL since the start", w, ok)
	}
	rec, _, _ := h.fleets.Get(utCtx, "AMR1")
	if n := rec.Reservations.Nodes; n["M1"] != "" || n["M2"] != "" || rec.Reservations.Edges["M1-M2"] != "" {
		t.Fatalf("an element of the closing hall is reserved although it is free: %+v", rec.Reservations)
	}
	for _, e := range h.events.All() {
		if _, deadlock := e.(fleetmap.DeadlockDetected); deadlock {
			t.Fatal("a wait for an area is a wait-for cycle")
		}
	}
	// R2, inside the hall, acknowledges and reaches M3 inside units that know the hall is closing
	// (in a unit that does not, the hall has room again and R1 would be let in).
	h.closing(func(u *unit) error { return u.state(h.ackState("R2")) }, closingHall)
	h.closing(func(u *unit) error { return u.state(h.reach("R2", 1)) }, closingHall)
	if lo := h.lastOrder("R2"); lo.UpdateID != 1 || !reflect.DeepEqual(nodeIDsOf(lo)[:2], []string{"M3", "M2"}) {
		t.Fatalf("R2 inside the closing hall must be extended inside it: %+v", nodeIDsOf(lo))
	}
	if n, _ := releasedOf(h.lastOrder("R2")); n != 2 {
		t.Fatalf("R2 has %d nodes released, want M3 and M2", n)
	}
	if w2, _ := h.wait(ur1); w2.Blocker != "area:HALL" || !w2.Since.Equal(utT0) {
		t.Fatalf("R1's wait changed while the hall is closing: %+v", w2)
	}
}

func releasedOf(o vda.Order) (nodes, edges int) {
	for _, n := range o.Nodes {
		if n.Released {
			nodes++
		}
	}
	for _, e := range o.Edges {
		if e.Released {
			edges++
		}
	}
	return nodes, edges
}

// avoidFor is the nodes of every area the admission rule refuses to the robot, and none of an
// area it is inside, by its reservations or by its reported node alone; nothing on a map without
// areas.
func TestAvoidForIsTheNodesOfEveryAreaTheRuleRefusesToTheRobot(t *testing.T) {
	hall := map[string]bool{"M1": true, "M2": true, "M3": true, "B1": true, "B2": true}
	h := newUnitH(t, hallSpec(), nil)
	h.online("R1", "B1", 90) // inside: holds B1
	h.online("R2", "B2", 90) // inside: the hall is full
	h.online("R3", "N0", 90)
	var r1, r3 map[string]bool
	h.closing(func(u *unit) error {
		r1, r3 = u.avoidFor(ur1), u.avoidFor(ur3)
		return nil
	}, nil)
	if !reflect.DeepEqual(r3, hall) {
		t.Fatalf("avoidFor(R3) = %v, want the hall's nodes %v", r3, hall)
	}
	if r1 != nil {
		t.Fatalf("avoidFor(R1 inside) = %v, want nil", r1)
	}
	// Reported inside, holding nothing of the hall, in a closing hall that lists no insider: still inside.
	var reported map[string]bool
	h.closing(func(u *unit) error {
		u.fm.Retain(ur1, nil, nil)
		if _, refused := u.fm.Refused(ur1, "node", "M1"); !refused {
			t.Fatal("fixture: the rule alone would refuse R1, which holds nothing of the closing hall")
		}
		reported = u.avoidFor(ur1)
		return nil
	}, map[string][]string{"HALL": nil})
	if reported != nil {
		t.Fatalf("avoidFor(R1 reported inside) = %v, want nil: never the area the robot is in", reported)
	}
	g := newUnitH(t, hallSpecWithoutAreas(), nil)
	g.online("R3", "S1", 90)
	g.closing(func(u *unit) error {
		if avoid := u.avoidFor(ur3); avoid != nil {
			t.Fatalf("avoidFor on a map without areas = %v, want nil", avoid)
		}
		return nil
	}, nil)
}

func hallSpecWithoutAreas() fleetmap.Spec {
	s := hallSpec()
	s.Areas = nil
	return s
}

// hallRoute is the corridor from S1 to S2 through the hall, with R1 outside it at S1, R2 inside
// at M3 and R3 inside at M2: the hall is full and M1, the first of its nodes on the route, is free.
func fullHall(t *testing.T) (*unitH, []mission.Step) {
	t.Helper()
	h := newUnitH(t, hallSpec(), nil)
	h.online("R1", "S1", 90)
	h.online("R2", "M3", 90)
	h.online("R3", "M2", 90)
	route, ok := dispatch.Plan(h.svc.m, "S1", []dispatch.Target{{Node: "S2"}}, nil)
	if !ok {
		t.Fatal("no route S1 -> S2")
	}
	return h, route
}

// The advisory window stops before a full area with the first robot inside by key as the blocker,
// although the element is free, and lets a robot inside through.
func TestTheWindowStopsBeforeAFullAreaWithTheFirstRobotInsideAsBlocker(t *testing.T) {
	h, route := fullHall(t)
	h.closing(func(u *unit) error {
		if end, b, at := u.window(route, 0, 0, ur1); end != 1 || b != ur2 || at != "M1" {
			return fmt.Errorf("window of R1 at the full hall = %d %q %q, want 1 %q M1 (the lower key inside)", end, b, at, ur2)
		}
		if end, b, at := u.window(route, 0, 0, ur3); end != 2 || b != "" || at != "" {
			return fmt.Errorf("window of R3 inside the full hall = %d %q %q, want 2 \"\" \"\"", end, b, at)
		}
		return nil
	}, nil)
}

// The advisory window stops before a closing area with the area itself as the blocker and lets a
// robot inside through. Reserve, which the window only advises, still refuses what the window
// computed before the area closed, and names the element.
func TestTheWindowStopsBeforeAClosingAreaAndReserveStillRefusesAfterTheClosure(t *testing.T) {
	h, route := fullHall(t)
	h.closing(func(u *unit) error {
		nodes, edges := stretch(route, 1, 2) // what a launch would reserve for R1 while the hall has room
		u.fm.SetClosing("HALL", []string{ur2})
		err := u.fm.Reserve(ur1, nodes, edges)
		if !errors.Is(err, fleetmap.ErrAreaClosed) || !strings.Contains(err.Error(), "M1") {
			return fmt.Errorf("Reserve after the hall closed = %v, want ErrAreaClosed naming M1", err)
		}
		if end, b, at := u.window(route, 0, 0, ur1); end != 1 || b != "area:HALL" || at != "M1" {
			return fmt.Errorf("window of R1 at the closing hall = %d %q %q, want 1 area:HALL M1", end, b, at)
		}
		if end, b, at := u.window(route, 0, 0, ur2); end != 2 || b != "" || at != "" {
			return fmt.Errorf("window of R2 inside the closing hall = %d %q %q, want 2 \"\" \"\"", end, b, at)
		}
		return nil
	}, nil)
}

// baysSpec is a floor with two closing areas: BAY1 over the waypoints W1, W2 and the parking P1,
// and BAY2 over the waypoint W5 and the charger CH1, both on the corridor W0 W1 W2 W5 W3 that the
// bypass W0 B0 W3 goes around. P2, P3 and CH2 are outside every area.
func baysSpec() fleetmap.Spec {
	n := func(id string, x, y float64, k fleetmap.NodeKind) fleetmap.Node {
		return fleetmap.Node{ID: id, X: x, Y: y, Kind: k}
	}
	e := func(a, b string) fleetmap.Edge { return fleetmap.Edge{ID: a + "-" + b, A: a, B: b} }
	return fleetmap.Spec{FleetID: "AMR1", MapID: "S1", Version: "v1",
		Nodes: []fleetmap.Node{n("W0", -2, 0, fleetmap.Waypoint), n("W1", 0, 0, fleetmap.Waypoint), n("W2", 2, 0, fleetmap.Waypoint),
			n("W5", 4, 0, fleetmap.Waypoint), n("W3", 6, 0, fleetmap.Waypoint), n("B0", 2, 4, fleetmap.Waypoint),
			n("P1", 2, 2, fleetmap.Parking), n("P2", 6, -2, fleetmap.Parking), n("P3", 8, 0, fleetmap.Parking),
			n("CH1", 4, 2, fleetmap.Charger), n("CH2", 8, 2, fleetmap.Charger)},
		Edges: []fleetmap.Edge{e("W0", "W1"), e("W1", "W2"), e("W2", "W5"), e("W5", "W3"), e("W3", "P2"), e("W3", "P3"),
			e("W5", "CH1"), e("P3", "CH2"), e("W2", "P1"), e("W0", "B0"), e("B0", "W3")},
		Areas: []fleetmap.AreaSpec{{ID: "BAY1", Kind: fleetmap.AreaRobotOnly, Nodes: []string{"W1", "W2", "P1"}, Edges: []string{"W1-W2", "W2-P1"}},
			{ID: "BAY2", Kind: fleetmap.AreaRobotOnly, Nodes: []string{"W5", "CH1"}, Edges: []string{"W5-CH1"}}}}
}

var closingBays = map[string][]string{"BAY1": nil, "BAY2": nil}

// No parking and no charger inside a closing area is offered as a target, even the nearest one,
// and the route to the target goes around the areas: a robot outside is sent around both bays.
func TestParkingAndChargingNeverTargetAClosingArea(t *testing.T) {
	h := newUnitH(t, baysSpec(), nil)
	h.online("R0", "P2", 90)
	h.online("R1", "P3", 90)
	h.closing(func(u *unit) error {
		if err := u.state(h.state("R0", func(r *robot.Report) { r.LastNodeID = "W0" })); err != nil {
			return err
		}
		return u.state(h.state("R1", func(r *robot.Report) { r.Battery = 15 }))
	}, closingBays)
	if got := nodeIDsOf(h.lastOrder("R0")); !reflect.DeepEqual(got, []string{"W0", "B0", "W3", "P2"}) {
		t.Fatalf("R0 parks through %v, want the bypass to P2: P1 is inside a closing area", got)
	}
	o := h.lastOrder("R1")
	if got := nodeIDsOf(o); !reflect.DeepEqual(got, []string{"P3", "CH2"}) {
		t.Fatalf("R1 charges through %v, want P3 CH2: CH1 is inside a closing area", got)
	}
	if last := o.Nodes[len(o.Nodes)-1].Actions; len(last) != 1 || last[0].Type != mission.ActionCharge {
		t.Fatalf("R1's charge action = %+v", last)
	}
}

// A robot inside a closing area is parked out of it: its own area is not avoided, the other
// closing area is, so it leaves through its own area and takes the bypass.
func TestARobotInsideAClosingAreaPlansItsWayOut(t *testing.T) {
	h := newUnitH(t, baysSpec(), nil)
	h.online("R2", "P2", 90)
	h.closing(func(u *unit) error {
		if err := u.state(h.state("R2", func(r *robot.Report) { r.LastNodeID = "W2" })); err != nil {
			return err
		}
		if want := map[string]bool{"W5": true, "CH1": true}; !reflect.DeepEqual(u.avoidFor(ur2), want) {
			return fmt.Errorf("avoidFor(R2 inside BAY1) = %v, want only the other closing area %v", u.avoidFor(ur2), want)
		}
		if free := u.freeFor(ur2); free("P1") || !free("P2") {
			return fmt.Errorf("freeFor(R2): P1 (inside its closing area) = %v, P2 = %v", free("P1"), free("P2"))
		}
		return nil
	}, map[string][]string{"BAY1": {ur2}, "BAY2": nil})
	if got := nodeIDsOf(h.lastOrder("R2")); !reflect.DeepEqual(got, []string{"W2", "W1", "W0", "B0", "W3", "P2"}) {
		t.Fatalf("R2 parks through %v, want out of its own area and around the other one", got)
	}
}
