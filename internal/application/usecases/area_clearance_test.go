package usecases

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/application/fleetrow"
	"github.com/IQVO/amr-fleet-control/internal/application/ports"
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

func rid(serial string) robot.ID { return robot.ID{Manufacturer: "EMU", SerialNumber: serial} }

// forget drops what the fleet row says the robot holds, as if its reservations had been released while its
// report still puts it where it stands.
func (h *zoneH) forget(key string) {
	h.t.Helper()
	rec, _, err := h.fleets.Get(utCtx, "AMR1")
	if err != nil {
		h.t.Fatal(err)
	}
	for _, m := range []map[string]string{rec.Reservations.Nodes, rec.Reservations.Edges} {
		for id, holder := range m {
			if holder == key {
				delete(m, id)
			}
		}
	}
	if err := h.fleets.Save(utCtx, "AMR1", rec); err != nil {
		h.t.Fatal(err)
	}
}

// hold gives the robot an element in the fleet row as if an earlier unit reserved it.
func (h *zoneH) hold(key, kind, id string) {
	h.t.Helper()
	rec, _, err := h.fleets.Get(utCtx, "AMR1")
	if err != nil {
		h.t.Fatal(err)
	}
	if kind == "edge" {
		rec.Reservations.Edges[id] = key
	} else {
		rec.Reservations.Nodes[id] = key
	}
	if err := h.fleets.Save(utCtx, "AMR1", rec); err != nil {
		h.t.Fatal(err)
	}
}

func TestTheTickClosesAnEmptyClearingAreaAndRaisesTheFactOnce(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing))
	at := utT0.Add(3 * time.Second)
	h.clock.Set(at)
	h.tick()
	want := closure.TrafficAreaClosed{FleetID: "AMR1", AreaID: "A1", ClosureID: "cl-1", MapVersion: "v7", HandoffPointIDs: []string{"H1A", "H1B"}, ClosedAt: at}
	if facts := h.facts(); len(facts) != 1 || !reflect.DeepEqual(facts[0], want) {
		t.Fatalf("facts = %#v, want %#v", facts, want)
	}
	if row := h.row("A1"); row.Status != closure.StatusClosed || !row.ClearedAt.Equal(at) {
		t.Fatalf("row = %+v, want CLOSED cleared at %v", row, at)
	}
	saves := len(h.count.saved)
	h.later(time.Second)
	h.tick()
	if len(h.facts()) != 1 || len(h.count.saved) != saves {
		t.Fatalf("a second tick raised %d facts in all and saved %d more: a quiet tick writes nothing", len(h.facts()), len(h.count.saved)-saves)
	}
}

func TestTwoClearingAreasCloseInAreaOrderAndBothAreSaved(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.seed(zoneRow("A2", "cl-2", closure.StatusClearing), zoneRow("A1", "cl-1", closure.StatusClearing))
	h.later(time.Second)
	h.tick()
	facts := h.facts()
	if len(facts) != 2 || facts[0].(closure.TrafficAreaClosed).AreaID != "A1" || facts[1].(closure.TrafficAreaClosed).AreaID != "A2" {
		t.Fatalf("facts = %#v, want A1 then A2", facts)
	}
	if len(h.count.saved) != 2 || h.row("A1").Status != closure.StatusClosed || h.row("A2").Status != closure.StatusClosed {
		t.Fatalf("saved %d, rows %+v %+v", len(h.count.saved), h.row("A1"), h.row("A2"))
	}
}

func TestACapacityFactComesAfterTheClosureFactsOfTheTick(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing))
	before := len(h.events.All())
	h.later(time.Second)
	h.inUnit(func(u *unit) error { // a tick that also changes the capacity: the robot's battery fell
		u.robots[ur1].ApplyReport(robot.Report{Battery: 10}, "", u.now)
		u.touchR(u.robots[ur1])
		return u.clearance()
	})
	var kinds []string
	for _, e := range h.events.All()[before:] {
		kinds = append(kinds, typeName(e))
	}
	if len(kinds) < 2 || kinds[0] != "closure.TrafficAreaClosed" {
		t.Fatalf("events = %v, want the closure fact before the capacity event", kinds)
	}
}

// A robot standing in the area, whose reservations were released, still keeps it from closing; so does a robot
// outside that only holds an edge into it. Two separate cases.
func TestAnAreaIsNotClearedWhileARobotStandsInItHoldingNothing(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R2", "A1p", 10) // below the charge threshold: no leg, no parking order, no new reservation
	h.forget(ur2)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing))
	h.later(time.Second)
	h.tick()
	if len(h.facts()) != 0 || h.row("A1").Status != closure.StatusClearing {
		t.Fatalf("facts %#v, row %+v: the area closed with a robot standing in it", h.facts(), h.row("A1"))
	}
}

func TestAnAreaIsNotClearedWhileARobotOutsideHoldsAnEdgeIntoIt(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.hold(ur1, "edge", "A1a-A1b")
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing))
	h.later(time.Second)
	h.tick()
	if len(h.facts()) != 0 || h.row("A1").Status != closure.StatusClearing {
		t.Fatalf("facts %#v, row %+v: the area closed with a robot holding an edge of it", h.facts(), h.row("A1"))
	}
}

func TestACloseAreaWithRobotsInsideIsRevertedNamingThemSortedFromThatAreaOnly(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R3", "A1q", 90)
	h.online("R2", "A1p", 90)
	h.online("R4", "A2p", 90)
	h.online("R1", "P1", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClosed), zoneRow("A2", "cl-2", closure.StatusClosed))
	at := utT0.Add(4 * time.Second)
	h.clock.Set(at)
	h.tick()
	facts := h.facts()
	w1 := closure.TrafficAreaClosureReverted{FleetID: "AMR1", AreaID: "A1", ClosureID: "cl-1", MapVersion: "v7", HandoffPointIDs: []string{"H1A", "H1B"},
		RobotsInside: []robot.ID{rid("R2"), rid("R3")}, RevertedAt: at}
	w2 := closure.TrafficAreaClosureReverted{FleetID: "AMR1", AreaID: "A2", ClosureID: "cl-2", MapVersion: "v7", HandoffPointIDs: []string{"H2"},
		RobotsInside: []robot.ID{rid("R4")}, RevertedAt: at}
	if len(facts) != 2 || !reflect.DeepEqual(facts[0], w1) || !reflect.DeepEqual(facts[1], w2) {
		t.Fatalf("facts = %#v, want %#v then %#v", facts, w1, w2)
	}
	if row := h.row("A1"); row.Status != closure.StatusClearing || !row.ClearingSince.Equal(at) || len(h.count.saved) != 2 {
		t.Fatalf("row = %+v, saved %d", row, len(h.count.saved))
	}
	h.tick()
	if len(h.facts()) != 2 {
		t.Fatalf("a second tick raised %d facts in all", len(h.facts()))
	}
}

func TestACloseAreaNobodyIsInsideStaysClosedAndSavesNothing(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClosed))
	h.tick()
	if len(h.facts()) != 0 || len(h.count.saved) != 0 {
		t.Fatalf("facts %#v, saved %d", h.facts(), len(h.count.saved))
	}
}

func TestAnOpenRowAndARowOfAnUnknownAreaAreLeftAlone(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R2", "A1p", 90)
	open := zoneRow("A1", "cl-1", closure.StatusOpen)
	open.ReopenedAt = utT0
	gone := zoneRow("GONE3", "cl-9", closure.StatusClearing)
	gone.HandoffPointIDs = []string{}
	missingAreaWarned.Delete("GONE3")
	h.seed(open, gone)
	h.later(time.Hour)
	h.tick()
	if len(h.facts()) != 0 || len(h.count.saved) != 0 {
		t.Fatalf("facts %#v, saved %d: nothing may change an OPEN row or a row of an area the map lacks", h.facts(), len(h.count.saved))
	}
}

func TestTheStallComesOnlyAfterTheTimeoutAndOnlyOnce(t *testing.T) {
	for name, c := range map[string]struct {
		tune    func(*Config)
		timeout time.Duration
	}{"configured": {func(c *Config) { c.ClearanceTimeout = 10 * time.Second }, 10 * time.Second}, "default": {nil, 60 * time.Second}} {
		t.Run(name, func(t *testing.T) {
			h := newZoneH(t, c.tune)
			h.online("R2", "A1p", 90)
			h.online("R3", "A1q", 90)
			h.seed(zoneRow("A1", "cl-1", closure.StatusClearing), zoneRow("A2", "cl-2", closure.StatusClearing))
			h.online("R4", "A2p", 90) // the clock is still at the request time
			h.clock.Set(utT0.Add(c.timeout))
			h.tick()
			if len(h.facts()) != 0 || len(h.count.saved) != 0 {
				t.Fatalf("exactly the timeout stalled: %#v, saved %d", h.facts(), len(h.count.saved))
			}
			at := utT0.Add(c.timeout + time.Nanosecond)
			h.clock.Set(at)
			h.tick()
			facts := h.facts()
			w1 := closure.TrafficAreaClearanceStalled{FleetID: "AMR1", AreaID: "A1", ClosureID: "cl-1", MapVersion: "v7", HandoffPointIDs: []string{"H1A", "H1B"},
				RobotsInside: []robot.ID{rid("R2"), rid("R3")}, StalledAt: at}
			if len(facts) != 2 || !reflect.DeepEqual(facts[0], w1) || facts[1].(closure.TrafficAreaClearanceStalled).AreaID != "A2" {
				t.Fatalf("facts = %#v, want the stall of A1 naming R2 and R3, then A2's", facts)
			}
			if row := h.row("A1"); !row.Stalled || !row.StalledAt.Equal(at.Truncate(time.Microsecond)) || row.Status != closure.StatusClearing {
				t.Fatalf("row = %+v", row)
			}
			saves := len(h.count.saved)
			h.later(time.Second)
			h.tick()
			if len(h.facts()) != 2 || len(h.count.saved) != saves {
				t.Fatalf("a second tick raised %d facts in all and saved %d: the stall comes once", len(h.facts()), len(h.count.saved)-saves)
			}
		})
	}
}

func TestAnEmptyAreaPastTheTimeoutClosesInsteadOfStalling(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing))
	h.later(10 * time.Minute)
	h.tick()
	if facts := h.facts(); len(facts) != 1 || typeName(facts[0]) != "closure.TrafficAreaClosed" {
		t.Fatalf("facts = %#v, want only the closure", facts)
	}
}

// A reverted area counts its timeout from the revert, not from the first request.
func TestARevertedAreaDoesNotStallBeforeTheTimeoutCountedFromTheRevert(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R2", "A1p", 90)
	h.mustRequest("A1", "cl-1")
	timeout := DefaultConfig().ClearanceTimeout
	h.clock.Set(utT0.Add(timeout + time.Second))
	h.tick() // R2 is still inside: the stall
	h.driveOut("R2")
	h.later(time.Second)
	h.tick() // nobody inside: closed
	h.later(time.Second)
	revertAt := h.clock.Now()
	h.send(h.state("R2", func(r *robot.Report) { r.LastNodeID = "A1b" })) // a robot drives in again
	h.tick()
	var kinds []string
	for _, f := range h.facts() {
		kinds = append(kinds, typeName(f))
	}
	want := []string{"closure.TrafficAreaClearanceStalled", "closure.TrafficAreaClosed", "closure.TrafficAreaClosureReverted"}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("facts = %v, want %v", kinds, want)
	}
	h.clock.Set(revertAt.Add(timeout - time.Second))
	h.tick()
	if len(h.facts()) != 3 {
		t.Fatalf("the reverted area stalled %v after its revert: %v", timeout-time.Second, h.facts()[3:])
	}
	h.clock.Set(revertAt.Add(timeout + time.Second))
	h.tick()
	if facts := h.facts(); len(facts) != 4 || typeName(facts[3]) != "closure.TrafficAreaClearanceStalled" {
		t.Fatalf("facts = %v, want a second stall once the timeout counted from the revert has passed", facts)
	}
}

// driveOut sends the states of a robot running its mission to the end of its route.
func (h *zoneH) driveOut(serial string) {
	h.t.Helper()
	var n int
	h.inUnit(func(u *unit) error {
		ms := u.missionOf(h.key(serial).Key())
		if ms == nil {
			h.t.Fatalf("%s has no mission to drive", serial)
		}
		n = len(ms.Route())
		return nil
	})
	h.ack(serial)
	for i := 1; i < n; i++ {
		h.send(h.reach(serial, i))
	}
}

func TestTheFactsCarryTheFleetOfTheMapAndNothingIsRaisedAfterAReopening(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.mustRequest("A1", "cl-1")
	h.later(time.Second)
	h.tick()
	for _, f := range h.facts() {
		if got := f.(closure.TrafficAreaClosed).FleetID; got != h.svc.m.FleetID() {
			t.Fatalf("fact fleet = %q, want the fleet of the map %q", got, h.svc.m.FleetID())
		}
	}
	if _, err := h.svc.ReopenClosure(utCtx, "AMR1", "cl-1"); err != nil {
		t.Fatal(err)
	}
	n, saves := len(h.events.All()), len(h.count.saved)
	h.later(time.Second)
	h.tick()
	if len(h.events.All()) != n || len(h.count.saved) != saves {
		t.Fatalf("a tick after the reopening raised %d events and saved %d", len(h.events.All())-n, len(h.count.saved)-saves)
	}
}

// A closure row of the fleet is saved after the fleet row and before the outbox append.
type orderLog struct{ steps *[]string }

type orderFleets struct {
	ports.Fleets
	orderLog
}

func (f orderFleets) Save(ctx context.Context, id string, rec fleetrow.Record) error {
	*f.steps = append(*f.steps, "fleet")
	return f.Fleets.Save(ctx, id, rec)
}

type orderSink struct {
	ports.EventSink
	orderLog
}

func (s orderSink) Append(ctx context.Context, ev ...any) error {
	*s.steps = append(*s.steps, "append")
	return s.EventSink.Append(ctx, ev...)
}

type orderClosures struct {
	ports.Closures
	orderLog
}

func (c orderClosures) Save(ctx context.Context, s closure.State) error {
	*c.steps = append(*c.steps, "closure")
	return c.Closures.Save(ctx, s)
}

func TestTheClosureIsSavedAfterTheFleetRowAndBeforeTheOutboxAppend(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	var steps []string
	log := orderLog{&steps}
	h.svc.d.Fleets = orderFleets{h.svc.d.Fleets, log}
	h.svc.d.Sink = orderSink{h.svc.d.Sink, log}
	h.svc.d.Closures = orderClosures{h.svc.d.Closures, log}
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing))
	h.tick()
	if want := []string{"fleet", "closure", "append"}; !reflect.DeepEqual(steps, want) {
		t.Fatalf("saved in order %v, want %v", steps, want)
	}
}
