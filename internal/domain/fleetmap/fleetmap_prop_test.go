package fleetmap_test

import (
	"errors"
	"maps"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
)

// ---- Route: shortest path on random connected maps ----

// pbtMap draws a connected map: distinct grid points, a random spanning tree plus random chords.
func pbtMap(t *rapid.T) (*fleetmap.Map, fleetmap.Spec) {
	n := rapid.IntRange(2, 9).Draw(t, "nodes")
	pts := rapid.SliceOfNDistinct(rapid.IntRange(0, 35), n, n, func(v int) int { return v }).Draw(t, "points")
	spec := fleetmap.Spec{FleetID: "F", MapID: "M", Version: "v"}
	for i, p := range pts {
		spec.Nodes = append(spec.Nodes, fleetmap.Node{ID: pbtNode(i), X: float64(p % 6), Y: float64(p / 6), Kind: fleetmap.Waypoint})
	}
	seen := map[[2]int]bool{}
	add := func(a, b int) {
		if a > b {
			a, b = b, a
		}
		if a == b || seen[[2]int{a, b}] {
			return
		}
		seen[[2]int{a, b}] = true
		spec.Edges = append(spec.Edges, fleetmap.Edge{ID: pbtNode(a) + "-" + pbtNode(b), A: pbtNode(a), B: pbtNode(b)})
	}
	for i := 1; i < n; i++ {
		add(i, rapid.IntRange(0, i-1).Draw(t, "parent"))
	}
	for range rapid.IntRange(0, n).Draw(t, "chords") {
		add(rapid.IntRange(0, n-1).Draw(t, "a"), rapid.IntRange(0, n-1).Draw(t, "b"))
	}
	m, err := fleetmap.New(spec)
	if err != nil {
		t.Fatalf("a connected map was refused: %v", err)
	}
	return m, spec
}

func pbtNode(i int) string { return string(rune('a' + i)) }

// pbtDistances is Floyd-Warshall over the spec with the avoided nodes removed (except the endpoints).
func pbtDistances(spec fleetmap.Spec, avoid map[string]bool, from, to string) float64 {
	idx := map[string]int{}
	for i, n := range spec.Nodes {
		idx[n.ID] = i
	}
	d := make([][]float64, len(spec.Nodes))
	for i := range d {
		d[i] = make([]float64, len(spec.Nodes))
		for j := range d[i] {
			d[i][j] = math.Inf(1)
		}
		d[i][i] = 0
	}
	blocked := func(id string) bool { return avoid[id] && id != from && id != to }
	for _, e := range spec.Edges {
		if blocked(e.A) || blocked(e.B) {
			continue
		}
		a, b := spec.Nodes[idx[e.A]], spec.Nodes[idx[e.B]]
		l := math.Hypot(a.X-b.X, a.Y-b.Y)
		d[idx[e.A]][idx[e.B]], d[idx[e.B]][idx[e.A]] = l, l
	}
	for k := range d {
		for i := range d {
			for j := range d {
				d[i][j] = math.Min(d[i][j], d[i][k]+d[k][j])
			}
		}
	}
	return d[idx[from]][idx[to]]
}

// pbtJoins reports whether the edge runs between a and b, either way.
func pbtJoins(e fleetmap.Edge, a, b string) bool {
	return (e.A == a && e.B == b) || (e.A == b && e.B == a)
}

// pbtCheckPath asserts the path is a walk of the map: it starts and ends where asked, every edge joins
// its two neighbouring nodes, and Length is the sum of the edge lengths.
func pbtCheckPath(t *rapid.T, m *fleetmap.Map, p fleetmap.Path, from, to string) {
	if p.Nodes[0] != from || p.Nodes[len(p.Nodes)-1] != to || len(p.Edges) != len(p.Nodes)-1 {
		t.Fatalf("path %v does not run %s -> %s", p, from, to)
	}
	sum := 0.0
	for i, id := range p.Edges {
		e, ok := m.Edge(id)
		a, b := p.Nodes[i], p.Nodes[i+1]
		if !ok || !pbtJoins(e, a, b) {
			t.Fatalf("edge %s does not join %s and %s", id, a, b)
		}
		na, _ := m.Node(a)
		nb, _ := m.Node(b)
		sum += math.Hypot(na.X-nb.X, na.Y-nb.Y)
	}
	if math.Abs(sum-p.Length) > 1e-6 {
		t.Fatalf("Length %v, edges sum to %v", p.Length, sum)
	}
}

// TestRouteIsAShortestWalkProp: on any connected map the route is a walk of the map whose length is the
// minimum (checked against Floyd-Warshall), is the same length both ways, and an avoided node is never
// crossed while the route is still found exactly when some path avoids it.
func TestRouteIsAShortestWalkProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		m, spec := pbtMap(rt)
		ids := m.NodeIDs()
		from := rapid.SampledFrom(ids).Draw(rt, "from")
		to := rapid.SampledFrom(ids).Draw(rt, "to")
		avoid := map[string]bool{}
		for _, id := range rapid.SliceOf(rapid.SampledFrom(ids)).Draw(rt, "avoid") {
			avoid[id] = true
		}
		p, ok := m.Route(from, to, avoid)
		want := pbtDistances(spec, avoid, from, to)
		if ok != !math.IsInf(want, 1) {
			rt.Fatalf("Route found=%v, but the reference distance is %v", ok, want)
		}
		if !ok {
			return
		}
		pbtCheckPath(rt, m, p, from, to)
		if math.Abs(p.Length-want) > 1e-6 {
			rt.Fatalf("route %v has length %v, the shortest is %v", p.Nodes, p.Length, want)
		}
		for _, n := range p.Nodes[min(1, len(p.Nodes)-1):max(1, len(p.Nodes)-1)] {
			if avoid[n] && len(p.Nodes) > 2 {
				rt.Fatalf("route %v crosses the avoided node %s", p.Nodes, n)
			}
		}
		if back, ok := m.Route(to, from, avoid); !ok || math.Abs(back.Length-p.Length) > 1e-6 {
			rt.Fatalf("the way back differs: %v %v vs %v", ok, back.Length, p.Length)
		}
	})
}

// ---- FleetMap: reservations against a reference model ----

var pbtRobotKeys = []string{"EMU/R1", "EMU/R2", "EMU/R3"}

// pbtAreaSpecs: ZONE holds one robot at a time, LANE has no robot limit (it can be closed).
func pbtAreaSpecs() []fleetmap.AreaSpec {
	return []fleetmap.AreaSpec{
		{ID: "ZONE", Kind: fleetmap.AreaShared, Nodes: []string{"B", "C"}, Edges: []string{"B-C"}, MaxRobots: 1},
		{ID: "LANE", Kind: fleetmap.AreaRobotOnly, Nodes: []string{"E", "F"}, Edges: []string{"E-F"}},
	}
}

// pbtArea is the model's copy of the area contents.
type pbtArea struct {
	nodes, edges []string
	max          int
}

// reserveHarness mirrors FleetMap with two plain maps and checks every command against them.
type reserveHarness struct {
	f            *fleetmap.FleetMap
	nodes, edges map[string]string
	waits        map[string]fleetmap.Wait
	closing      map[string]map[string]bool
	areas        map[string]pbtArea
	allNodes     []string
	allEdges     []string
	forced       bool            // Occupy or a closing ZONE admitted past the limit (documented): the limit no longer binds
	reported     map[string]bool // the model's deadlock keys already reported (fleetmap_model_prop_test.go)
	ids          int             // the deadlock ids minted so far
	lastCauses   []error         // why the last Reserve was refused (coverage labels)
}

func newReserveHarness(t *rapid.T) *reserveHarness {
	spec := floor()
	spec.Areas = pbtAreaSpecs()
	m, err := fleetmap.New(spec)
	if err != nil {
		t.Fatal(err)
	}
	h := &reserveHarness{f: fleetmap.NewFleetMap(m), nodes: map[string]string{}, edges: map[string]string{}, waits: map[string]fleetmap.Wait{},
		closing: map[string]map[string]bool{}, reported: map[string]bool{}, areas: map[string]pbtArea{
			"ZONE": {nodes: []string{"B", "C"}, edges: []string{"B-C"}, max: 1},
			"LANE": {nodes: []string{"E", "F"}, edges: []string{"E-F"}},
		}}
	h.allNodes, h.allEdges = append(m.NodeIDs(), "ghost"), []string{"P1-A", "A-B", "B-C", "E-F", "C-D", "ghost-edge"}
	return h
}

func (h *reserveHarness) robot(t *rapid.T) string {
	return rapid.SampledFrom(append([]string{""}, pbtRobotKeys...)).Draw(t, "robot")
}

func (h *reserveHarness) draw(t *rapid.T, name string, from []string) []string {
	return rapid.SliceOfN(rapid.SampledFrom(from), 0, 4).Draw(t, name)
}

// areaOf is the model's area of an element ("" when none).
func (h *reserveHarness) areaOf(id string, edge bool) string {
	for name, a := range h.areas {
		list := a.nodes
		if edge {
			list = a.edges
		}
		if slices.Contains(list, id) {
			return name
		}
	}
	return ""
}

// inside is the model's robots holding an element of the area.
func (h *reserveHarness) inside(area string) map[string]bool {
	out := map[string]bool{}
	for id, r := range h.nodes {
		if h.areaOf(id, false) == area {
			out[r] = true
		}
	}
	for id, r := range h.edges {
		if h.areaOf(id, true) == area {
			out[r] = true
		}
	}
	return out
}

// refusal is the admission rule of ADR 0007 decision 5 stated from the pre-state: nil, ErrAreaClosed or ErrAreaFull.
func (h *reserveHarness) refusal(robot string, id string, edge bool) error {
	area := h.areaOf(id, edge)
	if area == "" {
		return nil
	}
	in := h.inside(area)
	if in[robot] {
		return nil
	}
	if insiders, closed := h.closing[area]; closed {
		if insiders[robot] {
			return nil
		}
		return fleetmap.ErrAreaClosed
	}
	if mx := h.areas[area].max; mx > 0 && len(in) >= mx {
		return fleetmap.ErrAreaFull
	}
	return nil
}

// causes lists why a reservation must be refused, from the pre-state.
func (h *reserveHarness) causes(robot string, nodes, edges []string) []error {
	var out []error
	if robot == "" {
		out = append(out, fleetmap.ErrUnknownElement)
	}
	check := func(ids []string, held map[string]string, known []string, edge bool) {
		for _, id := range ids {
			if !slices.Contains(known, id) {
				out = append(out, fleetmap.ErrUnknownElement)
				continue
			}
			if r, ok := held[id]; ok && r != robot {
				out = append(out, fleetmap.ErrReserved)
			}
			if err := h.refusal(robot, id, edge); err != nil {
				out = append(out, err)
			}
		}
	}
	check(nodes, h.nodes, h.allNodes[:len(h.allNodes)-1], false)
	check(edges, h.edges, h.allEdges[:len(h.allEdges)-1], true)
	return out
}

func (h *reserveHarness) reserve(t *rapid.T) {
	robot, nodes, edges := h.robot(t), h.draw(t, "nodes", h.allNodes), h.draw(t, "edges", h.allEdges)
	before := h.f.State()
	causes := h.causes(robot, nodes, edges)
	h.lastCauses = causes
	err := h.f.Reserve(robot, nodes, edges)
	if len(causes) == 0 {
		if err != nil {
			t.Fatalf("Reserve(%q, %v, %v) = %v, the model allows it", robot, nodes, edges, err)
		}
		for _, id := range nodes {
			h.nodes[id] = robot
		}
		for _, id := range edges {
			h.edges[id] = robot
		}
		return
	}
	if err == nil {
		t.Fatalf("Reserve(%q, %v, %v) succeeded, the model refuses it for %v", robot, nodes, edges, causes)
	}
	if !slices.ContainsFunc(causes, func(c error) bool { return errors.Is(err, c) }) {
		t.Fatalf("Reserve error %v is none of the model's causes %v", err, causes)
	}
	if after := h.f.State(); !reflect.DeepEqual(before, after) {
		t.Fatalf("a refused Reserve changed the reservations: %v -> %v", before, after)
	}
}

func (h *reserveHarness) retain(t *rapid.T) {
	robot, nodes, edges := h.robot(t), h.draw(t, "nodes", h.allNodes), h.draw(t, "edges", h.allEdges)
	h.f.Retain(robot, nodes, edges)
	for id, r := range h.nodes {
		if r == robot && !slices.Contains(nodes, id) {
			delete(h.nodes, id)
		}
	}
	for id, r := range h.edges {
		if r == robot && !slices.Contains(edges, id) {
			delete(h.edges, id)
		}
	}
}

func (h *reserveHarness) release(t *rapid.T) {
	robot := h.robot(t)
	h.f.ReleaseRobot(robot)
	for id, r := range h.nodes {
		if r == robot {
			delete(h.nodes, id)
		}
	}
	for id, r := range h.edges {
		if r == robot {
			delete(h.edges, id)
		}
	}
	delete(h.waits, robot)
}

func (h *reserveHarness) setWait(t *rapid.T) {
	robot := rapid.SampledFrom(pbtRobotKeys).Draw(t, "robot")
	node := rapid.SampledFrom(h.allNodes[:len(h.allNodes)-1]).Draw(t, "node")
	blocker := rapid.SampledFrom(pbtRobotKeys).Draw(t, "blocker")
	at := time.Date(2026, 11, 20, 8, rapid.IntRange(0, 59).Draw(t, "min"), 0, 0, time.UTC)
	h.f.SetWait(robot, node, blocker, at)
	if w, ok := h.waits[robot]; !ok || w.Node != node || w.Blocker != blocker {
		h.waits[robot] = fleetmap.Wait{Node: node, Blocker: blocker, Since: at} // an unchanged wait keeps its time
	}
}

func (h *reserveHarness) clearWait(t *rapid.T) {
	robot := rapid.SampledFrom(pbtRobotKeys).Draw(t, "robot")
	h.f.ClearWait(robot)
	delete(h.waits, robot)
}

func (h *reserveHarness) setClosing(t *rapid.T) {
	area := rapid.SampledFrom([]string{"ZONE", "LANE", "NOPE"}).Draw(t, "area")
	insiders := rapid.SliceOfN(rapid.SampledFrom(pbtRobotKeys), 0, 3).Draw(t, "insiders")
	h.f.SetClosing(area, insiders)
	if _, known := h.areas[area]; known {
		h.forced = h.forced || area == "ZONE" // a closing area admits its listed insiders whatever the limit (admission.go order)
		h.closing[area] = map[string]bool{}
		for _, r := range insiders {
			h.closing[area][r] = true
		}
	}
}

func (h *reserveHarness) setOpen(t *rapid.T) {
	area := rapid.SampledFrom([]string{"ZONE", "LANE"}).Draw(t, "area")
	h.f.SetOpen(area)
	delete(h.closing, area)
}

// occupy: where a robot stands is a fact (it bypasses admission), but another robot's node is refused.
func (h *reserveHarness) occupy(t *rapid.T) {
	robot := h.robot(t)
	node := rapid.SampledFrom(h.allNodes).Draw(t, "node")
	err := h.f.Occupy(robot, node)
	switch holder, held := h.nodes[node]; {
	case robot == "" || !slices.Contains(h.allNodes[:len(h.allNodes)-1], node):
		if !errors.Is(err, fleetmap.ErrUnknownElement) {
			t.Fatalf("Occupy(%q, %q) = %v, want ErrUnknownElement", robot, node, err)
		}
	case held && holder != robot:
		if !errors.Is(err, fleetmap.ErrReserved) {
			t.Fatalf("Occupy of %s held by %s = %v, want ErrReserved", node, holder, err)
		}
	default:
		if err != nil {
			t.Fatalf("Occupy(%q, %q) = %v", robot, node, err)
		}
		h.nodes[node] = robot
		h.forced = h.forced || h.areaOf(node, false) == "ZONE"
	}
}

// check holds after every command: the aggregate is the model, a rehydrated copy is the same aggregate.
func (h *reserveHarness) check(t *rapid.T) {
	h.checkHolders(t)
	h.checkWaits(t)
	h.checkAreas(t)
	st := h.f.State()
	back, err := fleetmap.Rehydrate(h.f.Map(), st)
	if err != nil || !reflect.DeepEqual(back.State(), st) {
		t.Fatalf("State does not round-trip through Rehydrate: %v", err)
	}
}

func (h *reserveHarness) checkHolders(t *rapid.T) {
	for _, id := range h.allNodes {
		got, ok := h.f.NodeHolder(id)
		if want, held := h.nodes[id]; got != want || ok != held {
			t.Fatalf("node %s held by %q/%v, model %q/%v", id, got, ok, want, held)
		}
	}
	for _, id := range h.allEdges {
		got, ok := h.f.EdgeHolder(id)
		if want, held := h.edges[id]; got != want || ok != held {
			t.Fatalf("edge %s held by %q/%v, model %q/%v", id, got, ok, want, held)
		}
	}
}

func (h *reserveHarness) checkWaits(t *rapid.T) {
	for _, r := range pbtRobotKeys {
		if w, ok := h.f.WaitOf(r); ok != (h.waits[r] != fleetmap.Wait{}) || (ok && w != h.waits[r]) {
			t.Fatalf("wait of %s is %v/%v, model %v", r, w, ok, h.waits[r])
		}
	}
}

func (h *reserveHarness) checkAreas(t *rapid.T) {
	for _, area := range []string{"ZONE", "LANE"} {
		want := slices.Sorted(maps.Keys(h.inside(area)))
		if got := h.f.Inside(area); !slices.Equal(got, want) {
			t.Fatalf("Inside(%s) = %v, model %v", area, got, want)
		}
	}
	if got := len(h.f.Inside("ZONE")); got > 1 && !h.forced {
		t.Fatalf("ZONE (limit 1) holds %d robots although only limit-bound Reserves admitted them", got)
	}
}

// TestFleetMapReservationsMatchTheModelProp: random Reserve / Retain / ReleaseRobot / Occupy / wait /
// closing / deadlock-detection commands (valid and invalid arguments) keep the aggregate equal to a
// two-map reference model; a refused Reserve changes nothing (all or none) and fails with the cause the
// model names; DeadlockDetected is raised once per new cycle of waits with the model's robots, nodes and
// id; the admission answers (Refused, HoldsAny, Held, Closing) match the model.
func TestFleetMapReservationsMatchTheModelProp(t *testing.T) { runFleetMapModel(t, nil) }
