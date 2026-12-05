package usecases

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
)

// The reopening releases the leg that waited for the area in the same unit, and its fact comes first.
func TestReopeningAssignsTheQueuedLegInTheSameUnitAfterTheReopenedFact(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.leg("C1", "OUT", "H2") // R1 is busy from now on
	queued := h.leg("C2", "H1A", "OUT")
	if queued.Status != "QUEUED" {
		t.Fatalf("setup: leg is %s", queued.Status)
	}
	h.mustRequest("A1", "cl-1")
	h.online("R2", "P3", 90) // a free robot: the closing area still holds the leg
	if v, _ := h.svc.Leg(utCtx, "AMR1", queued.LegID); v.Status != "QUEUED" {
		t.Fatalf("the leg left a closing area: %s", v.Status)
	}
	events := len(h.events.All())
	if _, err := h.svc.ReopenClosure(utCtx, "AMR1", "cl-1"); err != nil {
		t.Fatal(err)
	}
	if v, _ := h.svc.Leg(utCtx, "AMR1", queued.LegID); v.Status != "ASSIGNED" || v.Robot.SerialNumber != "R2" {
		t.Fatalf("leg = %+v, want ASSIGNED to R2 in the same unit", v)
	}
	var order []string
	for _, e := range h.events.All()[events:] {
		order = append(order, strings.TrimPrefix(strings.TrimPrefix(typeName(e), "closure."), "mission."))
	}
	if len(order) < 2 || order[0] != "TrafficAreaReopened" || order[1] != "LegAssigned" {
		t.Fatalf("events of the reopening = %v, want TrafficAreaReopened before LegAssigned", order)
	}
}

func (h *zoneH) legStatus(id string) LegView {
	h.t.Helper()
	v, err := h.svc.Leg(utCtx, "AMR1", id)
	if err != nil {
		h.t.Fatal(err)
	}
	return v
}

// endOf is the last node of the robot's order, "" when it has been sent none.
func (h *zoneH) endOf(serial string) string {
	os := h.orders(serial)
	if len(os) == 0 {
		return ""
	}
	nodes := nodeIDsOf(os[len(os)-1])
	return nodes[len(nodes)-1]
}

func TestARobotParkedInAClosingAreaIsSentToAParkingOutsideAndOneOutsideIsNotMoved(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90) // outside both areas
	h.online("R2", "A1p", 90)
	h.online("R4", "A2p", 90) // in the area that is not closing
	h.online("R8", "CH1", 90) // on a charger outside: never moved either
	h.online("R9", "A1ch", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing))
	h.later(time.Second)
	h.tick()
	if end := h.endOf("R2"); end == "" || end == "A1p" || end == "A1q" {
		t.Fatalf("R2 was sent to %q, want a parking outside the closing area", end)
	}
	if end := h.endOf("R9"); end == "" || end == "A1ch" || end == "A1p" || end == "A1q" {
		t.Fatalf("R9 on a charger of the closing area was sent to %q, want a parking outside it", end)
	}
	if len(h.orders("R1")) != 0 || len(h.orders("R4")) != 0 || len(h.orders("R8")) != 0 {
		t.Fatalf("a robot parked or charging outside the closing area was moved: R1 %d, R4 %d, R8 %d orders", len(h.orders("R1")), len(h.orders("R4")), len(h.orders("R8")))
	}
	h.seed(zoneRow("A2", "cl-2", closure.StatusClearing))
	h.later(time.Second)
	h.tick()
	if end := h.endOf("R4"); end == "" || end == "A2p" || end == "A2q" {
		t.Fatalf("R4 was sent to %q, want a parking outside the second closing area", end)
	}
}

func TestARobotWithNoFreeParkingOutsideStaysAndTheStallNamesIt(t *testing.T) {
	h := newZoneH(t, func(c *Config) { c.ClearanceTimeout = 10 * time.Second })
	h.online("R1", "P1", 90)
	h.online("R5", "P2", 90)
	h.online("R6", "P3", 90)
	h.online("R2", "A1p", 90)
	h.online("R4", "A2p", 90)
	h.online("R7", "A2q", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing), zoneRow("A2", "cl-2", closure.StatusClearing))
	h.clock.Set(utT0.Add(11 * time.Second))
	h.tick()
	for _, s := range []string{"R2", "R4", "R7"} {
		if len(h.orders(s)) != 0 {
			t.Errorf("%s has a parking to go to, got an order", s)
		}
	}
	var stalled []closure.TrafficAreaClearanceStalled
	for _, f := range h.facts() {
		stalled = append(stalled, f.(closure.TrafficAreaClearanceStalled))
	}
	if len(stalled) != 2 || !reflect.DeepEqual(keysOf(stalled[0].RobotsInside), []string{ur2}) || !reflect.DeepEqual(keysOf(stalled[1].RobotsInside), []string{"EMU/R4", "EMU/R7"}) {
		t.Fatalf("stalls = %+v, want R2 in A1 and R4, R7 in A2", stalled)
	}
}

// Legs whose pickup or drop is in a closing area wait QUEUED; a leg elsewhere is still given to the same robot.
func TestQueuedLegsTouchingAClosingAreaWaitWhileALegElsewhereIsAssignedToTheSameRobot(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.leg("C0", "OUT", "OUT2") // R1 is busy
	byPickup := h.leg("C1", "H1A", "OUT")
	byDrop := h.leg("C2", "OUT", "H1B")
	elsewhere := h.leg("C3", "OUT2", "H2")
	for _, v := range []LegView{byPickup, byDrop, elsewhere} {
		if v.Status != "QUEUED" {
			t.Fatalf("setup: leg %s is %s", v.LegID, v.Status)
		}
	}
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing))
	h.online("R2", "P3", 90) // the one free robot, nearest to the leg elsewhere
	if got := h.legStatus(elsewhere.LegID); got.Status != "ASSIGNED" || got.Robot.SerialNumber != "R2" {
		t.Fatalf("the leg elsewhere = %+v, want ASSIGNED to R2 although two legs before it wait", got)
	}
	for _, v := range []LegView{byPickup, byDrop} {
		if got := h.legStatus(v.LegID); got.Status != "QUEUED" || got.Reason != "" {
			t.Errorf("leg %s = %+v, want QUEUED without a failure", v.LegID, got)
		}
	}
	h.online("R5", "P2", 90)
	h.online("R6", "A2p", 90) // free robots, one of them inside no closing area; the legs still wait
	for _, v := range []LegView{byPickup, byDrop} {
		if got := h.legStatus(v.LegID); got.Status != "QUEUED" {
			t.Errorf("leg %s = %s with free robots and a closing area", v.LegID, got.Status)
		}
	}
	if _, err := h.svc.ReopenClosure(utCtx, "AMR1", "cl-1"); err != nil {
		t.Fatal(err)
	}
	for _, v := range []LegView{byPickup, byDrop} {
		if got := h.legStatus(v.LegID); got.Status != "ASSIGNED" {
			t.Errorf("leg %s = %s after the reopening, want ASSIGNED", v.LegID, got.Status)
		}
	}
}

// Even a robot standing inside the closing area is not given a leg that touches it.
func TestARobotInsideTheClosingAreaIsNotGivenALegIntoIt(t *testing.T) {
	for name, c := range map[string]struct{ from, to string }{"pickup inside": {"H1A", "OUT"}, "drop inside": {"OUT", "H1B"}} {
		t.Run(name, func(t *testing.T) {
			h := newZoneH(t, nil)
			h.online("R1", "P1", 90)
			h.leg("C0", "OUT", "OUT2")
			queued := h.leg("C1", c.from, c.to)
			h.seed(zoneRow("A1", "cl-1", closure.StatusClearing))
			h.online("R2", "A1p", 90) // inside A1, the nearest robot
			if got := h.legStatus(queued.LegID); got.Status != "QUEUED" {
				t.Fatalf("leg = %s: the robot inside was given a leg touching its closing area", got.Status)
			}
		})
	}
}

func TestANewLegIntoAClosingAreaIsRefusedByPickupOrDropAndNothingIsStored(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing), zoneRow("A2", "cl-2", closure.StatusClosed))
	h.tick() // the unit applies the closures
	h.count.saved = nil
	for name, c := range map[string]struct{ from, to, in, area string }{
		"pickup in A1": {"H1A", "OUT", "H1A", "A1"}, "drop in A1": {"OUT", "H1B", "H1B", "A1"},
		"pickup in A2": {"H2", "OUT", "H2", "A2"}, "drop in A2": {"OUT2", "H2", "H2", "A2"},
		"both in A1": {"H1B", "H1A", "H1B", "A1"}, "A2 pickup, A1 drop": {"H2", "H1A", "H2", "A2"},
	} {
		open, events, orders := len(h.openLegs()), len(h.events.All()), len(h.orders("R1"))
		_, err := h.svc.RequestLeg(utCtx, LegRequest{FleetID: "AMR1", ContainerID: "Cx", From: c.from, To: c.to})
		if !errors.Is(err, ErrAreaClosed) {
			t.Errorf("%s: err = %v, want ErrAreaClosed", name, err)
			continue
		}
		if want := ErrAreaClosed.Error() + ": " + c.in + " is in closing area " + c.area; err.Error() != want {
			t.Errorf("%s: err = %q, want exactly %q", name, err, want)
		}
		if len(h.openLegs()) != open || len(h.events.All()) != events || len(h.orders("R1")) != orders || len(h.count.saved) != 0 {
			t.Errorf("%s: the refused request left something behind", name)
		}
	}
}

func (h *zoneH) openLegs() []string {
	ms, err := h.svc.d.Missions.Open(utCtx)
	if err != nil {
		h.t.Fatal(err)
	}
	var out []string
	for _, m := range ms {
		out = append(out, m.ID())
	}
	return out
}

func TestALegBetweenOpenAreasIsAcceptedWhileAnotherAreaIsClosingAndTheMapChecksKeepTheirPlace(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.online("R2", "P3", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing))
	h.tick()
	if v, err := h.svc.RequestLeg(utCtx, LegRequest{FleetID: "AMR1", ContainerID: "C1", From: "OUT2", To: "H2"}); err != nil || v.Status != "ASSIGNED" {
		t.Fatalf("leg = %+v %v, want an accepted leg outside the closing area", v, err)
	}
	if _, err := h.svc.RequestLeg(utCtx, LegRequest{FleetID: "AMR1", ContainerID: "C2", From: "NOPE", To: "H1A"}); !errors.Is(err, ErrUnknownHandoff) {
		t.Fatalf("an unknown handoff = %v", err)
	}
	if _, err := h.svc.RequestLeg(utCtx, LegRequest{FleetID: "AMR1", ContainerID: "C3", From: "OUT", To: "OUT"}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("the same handoff twice = %v", err)
	}
}

// The refusal is a fact about the request: it does not wait for a robot to be online.
func TestALegIntoAClosingAreaIsRefusedBeforeTheFleetIsFoundUnavailable(t *testing.T) {
	h := newZoneH(t, nil)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClosed))
	if _, err := h.svc.RequestLeg(utCtx, LegRequest{FleetID: "AMR1", ContainerID: "C1", From: "OUT", To: "H1B"}); !errors.Is(err, ErrAreaClosed) {
		t.Fatalf("err = %v, want ErrAreaClosed", err)
	}
	if _, err := h.svc.RequestLeg(utCtx, LegRequest{FleetID: "AMR1", ContainerID: "C1", From: "OUT2", To: "H2"}); !errors.Is(err, ErrFleetUnavailable) {
		t.Fatalf("a leg outside the area with nobody online = %v", err)
	}
}

func TestAReopenedAreaTakesLegsAgain(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.mustRequest("A1", "cl-1")
	h.tick()
	if _, err := h.svc.RequestLeg(utCtx, LegRequest{FleetID: "AMR1", ContainerID: "C1", From: "OUT", To: "H1A"}); !errors.Is(err, ErrAreaClosed) {
		t.Fatalf("while closed: %v", err)
	}
	if _, err := h.svc.ReopenClosure(utCtx, "AMR1", "cl-1"); err != nil {
		t.Fatal(err)
	}
	if v, err := h.svc.RequestLeg(utCtx, LegRequest{FleetID: "AMR1", ContainerID: "C1", From: "OUT", To: "H1A"}); err != nil || v.Status != "ASSIGNED" {
		t.Fatalf("after the reopening: %+v %v", v, err)
	}
}
