package usecases

import (
	"context"
	"testing"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/application/fleetrow"
	"github.com/IQVO/amr-fleet-control/internal/application/vda"
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

const (
	ur4 = "EMU/R4"
	ur5 = "EMU/R5"
	ur6 = "EMU/R6"
	ur7 = "EMU/R7"
	ur8 = "EMU/R8"
)

// readsH is the zone map with two closures (A1 CLEARING and stalled, A2 CLOSED) and the robots the closure
// reads must tell apart:
//
//	R1 holds A1a but stands on S0 (a holder only)       R6 is OFFLINE and stands on A1p (a node only)
//	R7 holds A1c and stands on it (both: counted once)  R2 stands on A2a and holds nothing (a node only)
//	R3 waits on S0 for area A1                          R8 waits on X for area A2
//	R4 waits on P3 for the robot R1                     R5 stands on P2 outside every area
type readsH struct{ *zoneH }

var (
	rdWaitA1    = utT0.Add(5 * time.Second)
	rdWaitA2    = utT0.Add(9 * time.Second)
	rdStalledAt = utT0.Add(70 * time.Second)
	rdClearedAt = utT0.Add(30 * time.Second)
)

func newReadsH(t *testing.T) *readsH {
	t.Helper()
	h := &readsH{newZoneH(t, nil)}
	for serial, node := range map[string]string{"R1": "S0", "R2": "A2a", "R3": "S0", "R4": "P3", "R5": "P2", "R6": "A1p", "R7": "A1c", "R8": "X"} {
		h.online(serial, node, 90)
	}
	if err := h.svc.HandleConnection(utCtx, vda.Connection{Robot: h.key("R6"), State: robot.ConnectionOffline, At: h.clock.Now()}); err != nil {
		t.Fatal(err)
	}
	h.setFleetRow(map[string]string{"A1a": ur1, "A1c": ur7}, map[string]fleetmap.Wait{
		ur3: {Node: "A1a", Blocker: "area:A1", Since: rdWaitA1},
		ur8: {Node: "A2a", Blocker: "area:A2", Since: rdWaitA2},
		ur4: {Node: "A1a", Blocker: ur1, Since: rdWaitA1}})
	h.seed(a1Clearing(), a2Closed())
	return h
}

func a1Clearing() closure.State {
	s := zoneRow("A1", "cl-1", closure.StatusClearing)
	s.StalledAt, s.Stalled = rdStalledAt, true
	return s
}

func a2Closed() closure.State {
	s := zoneRow("A2", "cl-2", closure.StatusClosed)
	s.ClearedAt = rdClearedAt
	return s
}

func reopenedRow(area, id string) closure.State {
	s := zoneRow(area, id, closure.StatusOpen)
	s.ReopenedAt = rdClearedAt
	return s
}

// setFleetRow replaces the fleet row's reservations and waits, as an earlier unit left them.
func (h *readsH) setFleetRow(nodes map[string]string, waits map[string]fleetmap.Wait) {
	h.t.Helper()
	rec := fleetrow.Record{MapVersion: "v7", Reservations: fleetmap.State{Nodes: nodes, Edges: map[string]string{}, Waits: waits}}
	if err := h.fleets.Save(utCtx, "AMR1", rec); err != nil {
		h.t.Fatal(err)
	}
}

// fixedRows is a closure reader that answers the rows it holds in the order it holds them.
type fixedRows struct {
	rows  []closure.State
	err   error
	lists int
}

func (f *fixedRows) List(context.Context, string) ([]closure.State, error) {
	f.lists++
	return f.rows, f.err
}

func (h *readsH) robots() []*robot.Robot {
	h.t.Helper()
	rs, err := h.svc.d.Robots.List(utCtx)
	if err != nil {
		h.t.Fatal(err)
	}
	return rs
}

func wantView(id, area string, status closure.Status, inside ...string) ClosureView {
	v := ClosureView{ClosureID: id, AreaID: area, Status: string(status), Reason: "maintenance", RequestedAt: utT0, RobotsInside: []robot.ID{}}
	for _, k := range inside {
		v.RobotsInside = append(v.RobotsInside, robot.ID{Manufacturer: "EMU", SerialNumber: k[len("EMU/"):]})
	}
	return v
}
