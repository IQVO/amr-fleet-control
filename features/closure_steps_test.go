package features_test

import (
	"context"
	"fmt"
	"reflect"

	"github.com/cucumber/godog"

	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// closingFloor is one corridor, S1 N0 [M1 M2 M3] S2 ST9, with the area HALL over M1, M2, M3 and the bay B1, B2
// (B1 is a parking inside it, DOCK a handoff point on M3) and two parkings outside it: P1 beside S1 and P2 beside S2.
// From B1 the parking P2 is the nearest way out, so a robot leaving the hall never crosses the west side where a leg
// comes in.
func (w *world) closingFloor() error {
	nodes := []fleetmap.Node{{ID: "P1", X: -2, Kind: fleetmap.Parking}, {ID: "S1", Kind: fleetmap.Station, HandoffPoint: "S1"},
		{ID: "N0", X: 2, Kind: fleetmap.Waypoint}, {ID: "M1", X: 4, Kind: fleetmap.Waypoint}, {ID: "M2", X: 6, Kind: fleetmap.Waypoint},
		{ID: "M3", X: 8, Kind: fleetmap.Station, HandoffPoint: "DOCK"}, {ID: "S2", X: 10, Kind: fleetmap.Station, HandoffPoint: "S2"},
		{ID: "ST9", X: 12, Kind: fleetmap.Station, HandoffPoint: "ST9"}, {ID: "B1", X: 6, Y: -2, Kind: fleetmap.Parking},
		{ID: "B2", X: 6, Y: 2, Kind: fleetmap.Waypoint}, {ID: "P2", X: 10, Y: 2, Kind: fleetmap.Parking}}
	edges := []fleetmap.Edge{{ID: "P1-S1", A: "P1", B: "S1"}, {ID: "S1-N0", A: "S1", B: "N0"}, {ID: "N0-M1", A: "N0", B: "M1"},
		{ID: "M1-M2", A: "M1", B: "M2"}, {ID: "M2-M3", A: "M2", B: "M3"}, {ID: "M3-S2", A: "M3", B: "S2"}, {ID: "S2-ST9", A: "S2", B: "ST9"},
		{ID: "M2-B1", A: "M2", B: "B1"}, {ID: "M2-B2", A: "M2", B: "B2"}, {ID: "S2-P2", A: "S2", B: "P2"}}
	hall := fleetmap.AreaSpec{ID: "HALL", Kind: fleetmap.AreaRobotOnly, Nodes: []string{"M1", "M2", "M3", "B1", "B2"},
		Edges: []string{"M1-M2", "M2-M3", "M2-B1", "M2-B2"}}
	m, err := fleetmap.New(fleetmap.Spec{FleetID: "AMR1", MapID: "S1", Version: "v1", Nodes: nodes, Edges: edges, Areas: []fleetmap.AreaSpec{hall}})
	if err != nil {
		return err
	}
	return w.start(m, 1)
}

func (w *world) closeArea(area, id, reason string) error {
	_, err := w.svc.RequestClosure(context.Background(), usecases.ClosureRequest{FleetID: "AMR1", ClosureID: id, AreaID: area, Reason: reason})
	return err
}

func (w *world) reopenArea(id string) error {
	_, err := w.svc.ReopenClosure(context.Background(), "AMR1", id)
	return err
}

func (w *world) closureIs(id, status string) error {
	rows, err := w.closures.List(context.Background(), "AMR1")
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.ClosureID == id {
			if string(r.Status) != status {
				return fmt.Errorf("closure %s is %s, want %s", id, r.Status, status)
			}
			return nil
		}
	}
	return fmt.Errorf("no closure %s in %+v", id, rows)
}

// facts are the closure facts of the area published so far, by type name.
func (w *world) facts(typ, area string) []any {
	var out []any
	for _, e := range w.events.All() {
		var a string
		switch ev := e.(type) {
		case closure.TrafficAreaClosed:
			a = ev.AreaID
		case closure.TrafficAreaClosureReverted:
			a = ev.AreaID
		case closure.TrafficAreaReopened:
			a = ev.AreaID
		case closure.TrafficAreaClearanceStalled:
			a = ev.AreaID
		}
		if a == area && fmt.Sprintf("%T", e) == "closure."+typ {
			out = append(out, e)
		}
	}
	return out
}

func (w *world) factCount(n int, typ, area string) error {
	if got := len(w.facts(typ, area)); got != n {
		return fmt.Errorf("%d %s facts for area %s, want %d", got, typ, area, n)
	}
	return nil
}

func (w *world) stallNames(area, serial string) error {
	facts := w.facts("TrafficAreaClearanceStalled", area)
	if len(facts) != 1 {
		return fmt.Errorf("%d stall facts for %s, want 1", len(facts), area)
	}
	want := []robot.ID{{Manufacturer: "EMU", SerialNumber: serial}}
	if got := facts[0].(closure.TrafficAreaClearanceStalled).RobotsInside; !reflect.DeepEqual(got, want) {
		return fmt.Errorf("the stall names %v, want %v", got, want)
	}
	return nil
}

func (w *world) waitsForArea(serial, node, area string) error {
	rec, _, _ := w.fleets.Get(context.Background(), "AMR1")
	wt, ok := rec.Reservations.Waits["EMU/"+serial]
	if !ok || wt.Node != node || wt.Blocker != "area:"+area {
		return fmt.Errorf("waits = %+v, want %s waiting at %s for the area %s", rec.Reservations.Waits, serial, node, area)
	}
	return nil
}

func (w *world) requestAccepted(container, from, to string) error {
	_, err := w.svc.RequestLeg(context.Background(), usecases.LegRequest{FleetID: "AMR1", ContainerID: container, From: from, To: to})
	return err
}

func closureSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^the closing floor$`, w.closingFloor)
	sc.Step(`^the area "(\w+)" is closed as "([\w-]+)" because of "([^"]+)"$`, w.closeArea)
	sc.Step(`^the closure "([\w-]+)" is reopened$`, w.reopenArea)
	sc.Step(`^the closure "([\w-]+)" is "([A-Z]+)"$`, w.closureIs)
	sc.Step(`^(\d+) "(\w+)" facts? (?:was|were) published for area "(\w+)"$`, w.factCount)
	sc.Step(`^the clearance stall of area "(\w+)" names robot "(\w+)" only$`, w.stallNames)
	sc.Step(`^robot "(\w+)" waits for "([^"]+)" because the area "(\w+)" is closing$`, w.waitsForArea)
	sc.Step(`^requesting container "(\w+)" from "([^"]+)" to "([^"]+)" is accepted$`, w.requestAccepted)
}
