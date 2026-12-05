package http_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	ahttp "github.com/IQVO/amr-fleet-control/internal/adapters/inbound/http"
	"github.com/IQVO/amr-fleet-control/internal/adapters/outbound/memory"
	"github.com/IQVO/amr-fleet-control/internal/application/fleetrow"
	"github.com/IQVO/amr-fleet-control/internal/application/ports"
	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
	"github.com/IQVO/amr-fleet-control/internal/application/vda"
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// closureMap is a corridor P1 - S0 - [A1a A1b A1c] - X - [A2a A2b] - P2 with two traffic areas (A1 has two
// handoff points, H1A and H1B; A2 one, H2), the area-free handoff points OUT and OUT2, and a parking P3 at X.
func closureMap(t *testing.T) *fleetmap.Map {
	t.Helper()
	n := func(id string, x float64, k fleetmap.NodeKind, h string) fleetmap.Node {
		return fleetmap.Node{ID: id, X: x, Kind: k, HandoffPoint: h}
	}
	e := func(a, b string) fleetmap.Edge { return fleetmap.Edge{ID: a + "-" + b, A: a, B: b} }
	m, err := fleetmap.New(fleetmap.Spec{FleetID: "AMR1", MapID: "S1", Version: "v7",
		Nodes: []fleetmap.Node{n("P1", 0, fleetmap.Parking, ""), n("P2", 16, fleetmap.Parking, ""), {ID: "P3", X: 10, Y: 2, Kind: fleetmap.Parking},
			n("S0", 2, fleetmap.Station, "OUT"), n("A1a", 4, fleetmap.Station, "H1A"), n("A1b", 6, fleetmap.Waypoint, ""),
			n("A1c", 8, fleetmap.Station, "H1B"), n("X", 10, fleetmap.Waypoint, ""), n("S3", 11, fleetmap.Station, "OUT2"),
			n("A2a", 12, fleetmap.Station, "H2"), n("A2b", 14, fleetmap.Waypoint, "")},
		Edges: []fleetmap.Edge{e("P1", "S0"), e("S0", "A1a"), e("A1a", "A1b"), e("A1b", "A1c"), e("A1c", "X"), e("X", "P3"), e("X", "S3"),
			e("X", "A2a"), e("A2a", "A2b"), e("A2b", "P2")},
		Areas: []fleetmap.AreaSpec{{ID: "A1", Kind: fleetmap.AreaRobotOnly, Nodes: []string{"A1a", "A1b", "A1c"}, Edges: []string{"A1a-A1b", "A1b-A1c"}},
			{ID: "A2", Kind: fleetmap.AreaRobotOnly, Nodes: []string{"A2a", "A2b"}, Edges: []string{"A2a-A2b"}}}})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// savesCounter counts the calls that save a closure row.
type savesCounter struct {
	ports.Closures
	saves int
}

func (c *savesCounter) Save(ctx context.Context, s closure.State) error {
	c.saves++
	return c.Closures.Save(ctx, s)
}

// closureAPI is the REST adapter over closureMap with three robots (R1 on P1, R2 on P2, R3 on P3) and the contract
// of apis/openapi.yaml, against which every answer is checked.
type closureAPI struct {
	*api
	doc    map[string]any
	fleets *memory.Fleets
	rows   *savesCounter
	clock  *memory.Clock
}

func newClosureAPI(t *testing.T) *closureAPI {
	t.Helper()
	m := closureMap(t)
	s := memory.NewStore()
	uow, clock, down := memory.NewUnitOfWork(s), memory.NewClock(t0), memory.NewDownlink()
	fleets, rows := memory.NewFleets(s), &savesCounter{Closures: memory.NewClosures(s)}
	svc, err := usecases.NewService(m, usecases.DefaultConfig(), usecases.Deps{UoW: uow, Fleets: fleets, Robots: memory.NewRobots(s),
		Missions: memory.NewMissions(s), Closures: rows, Sink: memory.NewEvents(s), Downlink: down, Clock: clock, IDs: memory.NewIDs("u"),
		Metrics: memory.NewMetrics(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	for serial, node := range map[string]string{"R1": "P1", "R2": "P2", "R3": "P3"} {
		id := robot.ID{Manufacturer: "EMU", SerialNumber: serial}
		_ = svc.HandleConnection(context.Background(), vda.Connection{Robot: id, State: robot.ConnectionOnline, At: t0})
		_ = svc.HandleState(context.Background(), vda.State{Robot: id, Report: robot.Report{At: t0, LastNodeID: node, MapID: m.MapID(), Battery: 90}})
	}
	idem := ahttp.NewIdempotency(memory.NewIdempotency(s), svc, clock)
	a := &api{t: t, svc: svc, down: down, h: ahttp.NewRouter(&ahttp.Server{Service: svc, Idempotency: idem.Middleware}, discardLogger)}
	return &closureAPI{api: a, doc: loadSpec(t), fleets: fleets, rows: rows, clock: clock}
}

// moveTo reports the robot standing on the node.
func (a *closureAPI) moveTo(serial, node string) {
	a.t.Helper()
	id := robot.ID{Manufacturer: "EMU", SerialNumber: serial}
	if err := a.svc.HandleState(context.Background(), vda.State{Robot: id, Report: robot.Report{At: t0, LastNodeID: node, MapID: "S1", Battery: 90}}); err != nil {
		a.t.Fatal(err)
	}
}

// tick runs one tick of the fleet, as the scheduler does.
func (a *closureAPI) tick() {
	a.t.Helper()
	if err := a.svc.Tick(context.Background()); err != nil {
		a.t.Fatal(err)
	}
}

// wait stores the wait of the robot for blocker at node, as the tick leaves it in the fleet row.
func (a *closureAPI) wait(serial, node, blocker string) {
	a.t.Helper()
	rec, _, err := a.fleets.Get(context.Background(), "AMR1")
	if err != nil {
		a.t.Fatal(err)
	}
	if rec.Reservations.Waits == nil {
		rec.Reservations.Waits = map[string]fleetmap.Wait{}
	}
	rec.Reservations.Waits["EMU/"+serial] = fleetmap.Wait{Node: node, Blocker: blocker, Since: t0}
	if err := a.fleets.Save(context.Background(), "AMR1", fleetrow.Record{MapVersion: rec.MapVersion, Reservations: rec.Reservations}); err != nil {
		a.t.Fatal(err)
	}
}

// expect calls the route, requires the status the operation declares and the body its schema names, and returns
// the decoded body (nil for none). template is the path as the contract writes it.
func (a *closureAPI) expect(want int, method, template, path, body, key string) (*httptest.ResponseRecorder, map[string]any) {
	a.t.Helper()
	rec := a.do(method, path, body, key)
	if rec.Code != want {
		a.t.Fatalf("%s %s = %d %s, want %d", method, path, rec.Code, rec.Body, want)
	}
	op := operation(a.doc, method, template)
	if op == nil {
		a.t.Fatalf("the contract has no %s %s", method, template)
	}
	name := responseSchema(a.doc, op, strconv.Itoa(want))
	if name == "" {
		a.t.Fatalf("%s %s declares no schema for %d", method, template, want)
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		a.t.Fatalf("body %q: %v", rec.Body, err)
	}
	if err := schemaValidator(a.t, a.doc, name).Validate(out); err != nil {
		a.t.Errorf("%s %s %d does not validate against %s: %v\n%s", method, template, want, name, err, rec.Body)
	}
	checkShape(a.t, a.doc, map[string]any{"$ref": "#/components/schemas/" + name}, out, method+" "+template)
	if code, _ := out["code"].(string); documentedProblem[code] && !strings.Contains(responseText(a.doc, op, strconv.Itoa(want)), "`"+code+"`") {
		a.t.Errorf("%s %s %d answers %s, which the response text does not name", method, template, want, code)
	}
	return rec, out
}

// documentedProblem are the problems of the closures whose operations must name them.
var documentedProblem = map[string]bool{"area-not-found": true, "area-already-closing": true, "closure-not-found": true, "area-closed": true, "fleet-not-found": true}

// checkShape walks a decoded answer against the YAML schema in both directions: every key written is declared,
// every required property is written.
func checkShape(t *testing.T, doc, schema map[string]any, v any, where string) {
	t.Helper()
	if ref, ok := schema["$ref"].(string); ok {
		schema, _ = at(doc, "components", "schemas", ref[strings.LastIndex(ref, "/")+1:]).(map[string]any)
	}
	switch val := v.(type) {
	case map[string]any:
		props, _ := schema["properties"].(map[string]any)
		for k, child := range val {
			cs, ok := props[k].(map[string]any)
			if !ok {
				t.Errorf("%s: the handler writes %q, which the schema does not declare", where, k)
				continue
			}
			checkShape(t, doc, cs, child, where+"."+k)
		}
		for _, r := range stringsOf(schema["required"]) {
			if _, ok := val[r]; !ok {
				t.Errorf("%s: the required property %q is not written", where, r)
			}
		}
	case []any:
		items, _ := schema["items"].(map[string]any)
		for _, e := range val {
			checkShape(t, doc, items, e, where+"[]")
		}
	}
}
