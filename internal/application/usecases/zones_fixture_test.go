package usecases

import (
	"bytes"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/adapters/outbound/memory"
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// zoneSpec is one corridor with two traffic areas and a parking outside each:
//
//	P1 - S0 - [A1a - A1b - A1c] - X - [A2a - A2b] - P2     (A1b also leads to the parkings A1p and A1q,
//	      |                        |   |      |             A2b to A2p and A2q, X to P3)
//	  handoff OUT   handoffs H1A, H1B  P3   handoff H2
//
// CH1 is a charger outside both areas and A1ch one inside A1. S3 (handoff OUT2) hangs off X, so a leg between OUT2 and H2 never crosses A1.
// A1 has two handoff points, A2 one; the map version is v7 so a constant "v1" cannot pass for it.
func zoneSpec() fleetmap.Spec {
	n := func(id string, x, y float64, k fleetmap.NodeKind, h string) fleetmap.Node {
		return fleetmap.Node{ID: id, X: x, Y: y, Kind: k, HandoffPoint: h}
	}
	e := func(a, b string) fleetmap.Edge { return fleetmap.Edge{ID: a + "-" + b, A: a, B: b} }
	return fleetmap.Spec{FleetID: "AMR1", MapID: "S1", Version: "v7",
		Nodes: []fleetmap.Node{n("P1", 0, 0, fleetmap.Parking, ""), n("CH1", 0, 2, fleetmap.Charger, ""), n("A1ch", 4, 2, fleetmap.Charger, ""), n("S0", 2, 0, fleetmap.Station, "OUT"),
			n("A1a", 4, 0, fleetmap.Station, "H1A"), n("A1b", 6, 0, fleetmap.Waypoint, ""), n("A1c", 8, 0, fleetmap.Station, "H1B"),
			n("A1p", 6, -2, fleetmap.Parking, ""), n("A1q", 6, 2, fleetmap.Parking, ""), n("X", 10, 0, fleetmap.Waypoint, ""),
			n("P3", 10, 2, fleetmap.Parking, ""), n("S3", 10, -2, fleetmap.Station, "OUT2"), n("A2a", 12, 0, fleetmap.Station, "H2"), n("A2b", 14, 0, fleetmap.Waypoint, ""),
			n("A2p", 14, 2, fleetmap.Parking, ""), n("A2q", 14, -2, fleetmap.Parking, ""), n("P2", 16, 0, fleetmap.Parking, "")},
		Edges: []fleetmap.Edge{e("P1", "S0"), e("P1", "CH1"), e("A1a", "A1ch"), e("S0", "A1a"), e("A1a", "A1b"), e("A1b", "A1c"), e("A1b", "A1p"), e("A1b", "A1q"),
			e("A1c", "X"), e("X", "P3"), e("X", "S3"), e("X", "A2a"), e("A2a", "A2b"), e("A2b", "A2p"), e("A2b", "A2q"), e("A2b", "P2")},
		Areas: []fleetmap.AreaSpec{
			{ID: "A1", Kind: fleetmap.AreaRobotOnly, Nodes: []string{"A1a", "A1b", "A1c", "A1p", "A1q", "A1ch"},
				Edges: []string{"A1a-A1b", "A1b-A1c", "A1b-A1p", "A1b-A1q", "A1a-A1ch"}},
			{ID: "A2", Kind: fleetmap.AreaRobotOnly, Nodes: []string{"A2a", "A2b", "A2p", "A2q"},
				Edges: []string{"A2a-A2b", "A2b-A2p", "A2b-A2q"}}},
	}
}

// zoneH is the unit-of-work harness over zoneSpec: the closures port is the context-keyed double that counts
// calls, over the in-memory table.
type zoneH struct {
	*unitH
	rows  *faultyClosures
	count *countingClosures
}

func newZoneH(t *testing.T, tune func(*Config)) *zoneH {
	t.Helper()
	return newZoneHOn(t, zoneSpec(), tune)
}

func newZoneHOn(t *testing.T, spec fleetmap.Spec, tune func(*Config)) *zoneH {
	t.Helper()
	m, err := fleetmap.New(spec)
	if err != nil {
		t.Fatal(err)
	}
	st := memory.NewStore()
	count := &countingClosures{Closures: memory.NewClosures(st)}
	rows := &faultyClosures{Closures: count}
	h := &unitH{t: t, clock: memory.NewClock(utT0), down: memory.NewDownlink(), fleets: memory.NewFleets(st),
		events: memory.NewEvents(st), reps: map[string]robot.Report{}}
	cfg := DefaultConfig()
	if tune != nil {
		tune(&cfg)
	}
	h.svc, err = NewService(m, cfg, Deps{UoW: memory.NewUnitOfWork(st), Fleets: h.fleets, Robots: memory.NewRobots(st),
		Missions: memory.NewMissions(st), Closures: rows, Sink: h.events, Downlink: h.down, Clock: h.clock, IDs: memory.NewIDs("u"),
		Metrics: memory.NewMetrics(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	return &zoneH{unitH: h, rows: rows, count: count}
}

// seed stores closure rows the way an earlier unit left them (not counted as saves of the test).
func (h *zoneH) seed(states ...closure.State) {
	h.t.Helper()
	for _, s := range states {
		if err := h.count.Closures.Save(utCtx, s); err != nil {
			h.t.Fatal(err)
		}
	}
	h.count.saved = nil
}

func zoneRow(area, id string, status closure.Status) closure.State {
	handoffs := map[string][]string{"A1": {"H1A", "H1B"}, "A2": {"H2"}}[area]
	return closure.State{FleetID: "AMR1", AreaID: area, ClosureID: id, Status: status, Reason: "maintenance", MapVersion: "v7",
		HandoffPointIDs: handoffs, RequestedAt: utT0, ClearingSince: utT0}
}

func (h *zoneH) row(area string) closure.State {
	h.t.Helper()
	rows, err := h.count.Closures.List(utCtx, "AMR1")
	if err != nil {
		h.t.Fatal(err)
	}
	for _, r := range rows {
		if r.AreaID == area {
			return r
		}
	}
	h.t.Fatalf("no row for area %s in %+v", area, rows)
	return closure.State{}
}

func (h *zoneH) request(area, id string) (ClosureView, error) {
	return h.svc.RequestClosure(utCtx, ClosureRequest{FleetID: "AMR1", ClosureID: id, AreaID: area, Reason: "maintenance"})
}

func (h *zoneH) mustRequest(area, id string) ClosureView {
	h.t.Helper()
	v, err := h.request(area, id)
	if err != nil {
		h.t.Fatal(err)
	}
	return v
}

func (h *zoneH) tick() {
	h.t.Helper()
	if err := h.svc.Tick(utCtx); err != nil {
		h.t.Fatal(err)
	}
}

// facts are the closure facts appended so far, in order.
func (h *zoneH) facts() []any {
	var out []any
	for _, e := range h.events.All() {
		switch e.(type) {
		case closure.TrafficAreaClosed, closure.TrafficAreaClosureReverted, closure.TrafficAreaReopened, closure.TrafficAreaClearanceStalled:
			out = append(out, e)
		}
	}
	return out
}

// inUnit runs fn in one unit of work and fails the test on its error.
func (h *zoneH) inUnit(fn func(u *unit) error) {
	h.t.Helper()
	if err := h.svc.inFleet(utCtx, fn); err != nil {
		h.t.Fatal(err)
	}
}

// captureWarnings routes the service log to the returned buffer.
func (h *zoneH) captureWarnings() *bytes.Buffer {
	buf := &bytes.Buffer{}
	h.svc.d.Log = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	return buf
}

func keysOf(ids []robot.ID) []string {
	out := []string{}
	for _, id := range ids {
		out = append(out, id.Key())
	}
	return out
}

func (h *zoneH) later(d time.Duration) { h.clock.Advance(d) }

type fleetmapSpec = fleetmap.Spec

func typeName(v any) string { return reflect.TypeOf(v).String() }
