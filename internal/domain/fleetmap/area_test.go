package fleetmap_test

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
)

// grid is a 2x2 map (ADR 0007): N1 N2 on one row, N3 N4 on the other, a ring of four edges, and one
// area A1 over the top row (N1, N2, edge N1-N2) limited to 0.5 m/s and 2 robots. N2 and N4 are
// stations with handoff points; the bottom row is outside every area unless a test adds one.
func grid() fleetmap.Spec {
	n := func(id string, x, y float64, k fleetmap.NodeKind, h string) fleetmap.Node {
		return fleetmap.Node{ID: id, X: x, Y: y, Kind: k, HandoffPoint: h}
	}
	e := func(a, b string, speed float64) fleetmap.Edge {
		return fleetmap.Edge{ID: a + "-" + b, A: a, B: b, MaxSpeed: speed}
	}
	return fleetmap.Spec{FleetID: "AMR1", MapID: "S1", Version: "v1",
		Nodes: []fleetmap.Node{n("N1", 0, 0, fleetmap.Waypoint, ""), n("N2", 2, 0, fleetmap.Station, "HP2"),
			n("N3", 0, 2, fleetmap.Waypoint, ""), n("N4", 2, 2, fleetmap.Station, "HP4")},
		Edges: []fleetmap.Edge{e("N1", "N2", 0), e("N3", "N4", 0.7), e("N1", "N3", 0), e("N2", "N4", 0.9)},
		Areas: []fleetmap.AreaSpec{{ID: "A1", Kind: fleetmap.AreaRobotOnly, Nodes: []string{"N1", "N2"},
			Edges: []string{"N1-N2"}, MaxSpeed: 0.5, MaxRobots: 2}},
	}
}

// Every refusal of ADR 0007 decision 3 is a distinct message that wraps ErrInvalidMap and names the area
// and the offending id.
func TestNewRefusesInvalidAreas(t *testing.T) {
	cases := []struct {
		name string
		bad  func(*fleetmap.Spec)
		want string
	}{
		{"no id", func(s *fleetmap.Spec) { s.Areas[0].ID = "" }, "an area has no id"},
		{"duplicate id", func(s *fleetmap.Spec) { s.Areas = append(s.Areas, s.Areas[0]) }, "area A1 is declared twice"},
		{"lowercase id", func(s *fleetmap.Spec) { s.Areas[0].ID = "rack_face" }, `area id "rack_face" must match [A-Z0-9_]+`},
		{"id with a dash", func(s *fleetmap.Spec) { s.Areas[0].ID = "RACK-FACE" }, `area id "RACK-FACE" must match [A-Z0-9_]+`},
		{"unknown kind", func(s *fleetmap.Spec) { s.Areas[0].Kind = "PEDESTRIAN" }, `area A1 has kind "PEDESTRIAN"`},
		{"no kind", func(s *fleetmap.Spec) { s.Areas[0].Kind = "" }, `area A1 has kind ""`},
		{"no nodes", func(s *fleetmap.Spec) { s.Areas[0].Nodes, s.Areas[0].Edges = nil, nil }, "area A1 has no node"},
		{"unknown node", func(s *fleetmap.Spec) { s.Areas[0].Nodes = []string{"N1", "N9"} }, "area A1 names the unknown node N9"},
		{"unknown edge", func(s *fleetmap.Spec) { s.Areas[0].Edges = []string{"N9-N9"} }, "area A1 names the unknown edge N9-N9"},
		{"edge leaving the area", func(s *fleetmap.Spec) { s.Areas[0].Edges = []string{"N1-N3"} },
			"edge N1-N3 of area A1 ends at node N3 outside the area"},
		{"node in two areas", func(s *fleetmap.Spec) {
			s.Areas = append(s.Areas, fleetmap.AreaSpec{ID: "A2", Kind: fleetmap.AreaShared, Nodes: []string{"N2"}})
		}, "node N2 is in areas A1 and A2"},
		{"edge in two areas", func(s *fleetmap.Spec) {
			s.Areas = append(s.Areas, fleetmap.AreaSpec{ID: "A2", Kind: fleetmap.AreaShared, Nodes: []string{"N4"}, Edges: []string{"N1-N2"}})
		}, "edge N1-N2 is in areas A1 and A2"},
		{"negative speed", func(s *fleetmap.Spec) { s.Areas[0].MaxSpeed = -0.5 }, "area A1 has a negative maxSpeed"},
		{"NaN speed", func(s *fleetmap.Spec) { s.Areas[0].MaxSpeed = math.NaN() }, "area A1 has a non-finite maxSpeed"},
		{"infinite speed", func(s *fleetmap.Spec) { s.Areas[0].MaxSpeed = math.Inf(1) }, "area A1 has a non-finite maxSpeed"},
		{"negative robots", func(s *fleetmap.Spec) { s.Areas[0].MaxRobots = -1 }, "area A1 has a negative maxRobots"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := grid()
			c.bad(&s)
			_, err := fleetmap.New(s)
			if !errors.Is(err, fleetmap.ErrInvalidMap) || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("New = %v, want ErrInvalidMap containing %q", err, c.want)
			}
		})
	}
}

func TestAreasAreSortedByIDAndCarryTheirLimits(t *testing.T) {
	s := grid()
	s.Areas = append(s.Areas, fleetmap.AreaSpec{ID: "B2", Kind: fleetmap.AreaShared, Nodes: []string{"N3"}})
	s.Areas[0], s.Areas[1] = s.Areas[1], s.Areas[0]
	got := mustMap(t, s).Areas()
	if len(got) != 2 || got[0].ID != "A1" || got[1].ID != "B2" {
		t.Fatalf("Areas = %+v, want A1 then B2", got)
	}
	if got[0].Kind != fleetmap.AreaRobotOnly || got[0].MaxSpeed != 0.5 || got[0].MaxRobots != 2 {
		t.Fatalf("A1 = %+v", got[0])
	}
	if got[1].Kind != fleetmap.AreaShared || got[1].MaxSpeed != 0 || got[1].MaxRobots != 0 {
		t.Fatalf("B2 = %+v", got[1])
	}
	m := mustMap(t, s)
	if a, ok := m.Area("A1"); !ok || a.ID != "A1" || a.Kind != fleetmap.AreaRobotOnly {
		t.Fatalf("Area(A1) = %+v %v", a, ok)
	}
	if _, ok := m.Area("NOPE"); ok {
		t.Fatal("an unknown area was found")
	}
}

func TestAreaOfNodeAndAreaOfEdgeAnswerMembership(t *testing.T) {
	s := grid()
	s.Areas = append(s.Areas, fleetmap.AreaSpec{ID: "B2", Kind: fleetmap.AreaShared, Nodes: []string{"N3"}, Edges: []string{}})
	m := mustMap(t, s)
	if a, ok := m.AreaOfNode("N1"); !ok || a.ID != "A1" {
		t.Fatalf("AreaOfNode(N1) = %+v %v, want A1", a, ok)
	}
	if a, ok := m.AreaOfEdge("N1-N2"); !ok || a.ID != "A1" {
		t.Fatalf("AreaOfEdge(N1-N2) = %+v %v, want A1", a, ok)
	}
	if a, ok := m.AreaOfNode("N3"); !ok || a.ID != "B2" {
		t.Fatalf("AreaOfNode(N3) = %+v %v, want the other area B2", a, ok)
	}
	if _, ok := m.AreaOfNode("N4"); ok {
		t.Fatal("N4 is in no area")
	}
	if _, ok := m.AreaOfEdge("N3-N4"); ok {
		t.Fatal("N3-N4 is in no area")
	}
	if _, ok := m.AreaOfNode("N9"); ok {
		t.Fatal("an unknown node resolved to an area")
	}
	if _, ok := m.AreaOfEdge("N9-N9"); ok {
		t.Fatal("an unknown edge resolved to an area")
	}
}

func TestAreaContainsExactlyItsOwnElements(t *testing.T) {
	m := mustMap(t, grid())
	a, _ := m.Area("A1")
	if !a.ContainsNode("N1") || !a.ContainsNode("N2") || a.ContainsNode("N3") || a.ContainsNode("N4") || a.ContainsNode("N9") {
		t.Fatalf("ContainsNode is wrong for %+v", a)
	}
	if !a.ContainsEdge("N1-N2") || a.ContainsEdge("N3-N4") || a.ContainsEdge("N1-N3") || a.ContainsEdge("N9-N9") {
		t.Fatalf("ContainsEdge is wrong for %+v", a)
	}
	other, _ := m.Area("A1")
	if !other.ContainsNode("N1") {
		t.Fatal("a second Area() value lost its membership")
	}
}

func TestAreaHandoffPointsAreThoseOfItsNodesSorted(t *testing.T) {
	a, _ := mustMap(t, grid()).Area("A1")
	if got := a.HandoffPoints(); !reflect.DeepEqual(got, []string{"HP2"}) {
		t.Fatalf("HandoffPoints = %q, want [HP2]", got)
	}
	s := grid()
	s.Areas[0].Edges = nil
	s.Areas[0].Nodes = []string{"N4", "N2"}
	if got, _ := mustMap(t, s).Area("A1"); !reflect.DeepEqual(got.HandoffPoints(), []string{"HP2", "HP4"}) {
		t.Fatalf("HandoffPoints = %q, want [HP2 HP4] whatever the node order", got.HandoffPoints())
	}
	s.Areas[0].Nodes = []string{"N1", "N3"}
	got, _ := mustMap(t, s).Area("A1")
	if hp := got.HandoffPoints(); hp == nil || len(hp) != 0 {
		t.Fatalf("HandoffPoints = %#v, want an empty slice", hp)
	}
	s.Areas[0].Nodes = []string{"N2", "N3"}
	got, _ = mustMap(t, s).Area("A1")
	hp := got.HandoffPoints()
	hp[0] = "EDITED"
	if again := got.HandoffPoints(); !reflect.DeepEqual(again, []string{"HP2"}) {
		t.Fatalf("HandoffPoints = %q after the caller edited its copy, want [HP2]", again)
	}
}

// ADR 0007 decision 4: an edge's effective speed is the lower non-zero of its own maxSpeed and its area's.
func TestAnAreasSpeedLimitIsBakedIntoItsEdges(t *testing.T) {
	cases := []struct {
		name       string
		edge, area float64
		want       float64
	}{
		{"edge 0 + area 0.5 -> 0.5", 0, 0.5, 0.5},
		{"edge 0.3 + area 0.5 -> 0.3", 0.3, 0.5, 0.3},
		{"edge 0.8 + area 0.5 -> 0.5", 0.8, 0.5, 0.5},
		{"edge 0.8 + area 0 -> its own", 0.8, 0, 0.8},
		{"edge 0 + area 0 -> 0", 0, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := grid()
			s.Edges[0].MaxSpeed, s.Areas[0].MaxSpeed = c.edge, c.area
			m := mustMap(t, s)
			if e, _ := m.Edge("N1-N2"); e.MaxSpeed != c.want {
				t.Fatalf("N1-N2 maxSpeed = %v, want %v", e.MaxSpeed, c.want)
			}
			if e, _ := m.Edge("N3-N4"); e.MaxSpeed != 0.7 {
				t.Fatalf("an edge outside every area changed: N3-N4 = %v, want 0.7", e.MaxSpeed)
			}
			for _, id := range []string{"N1-N3", "N2-N4"} {
				e, _ := m.Edge(id)
				if (id == "N1-N3" && e.MaxSpeed != 0) || (id == "N2-N4" && e.MaxSpeed != 0.9) {
					t.Fatalf("an edge that only crosses the area changed: %s = %v", id, e.MaxSpeed)
				}
			}
		})
	}
}

// A map file without an areas block (every map before ADR 0007) loads exactly as before.
func TestAMapWithoutAreasAnswersNoArea(t *testing.T) {
	m := mustMap(t, floor())
	if got := m.Areas(); got == nil || len(got) != 0 {
		t.Fatalf("Areas = %#v, want an empty slice", got)
	}
	if _, ok := m.Area("A1"); ok {
		t.Fatal("an unknown area was found")
	}
	if _, ok := m.AreaOfNode("P1"); ok {
		t.Fatal("P1 is in an area")
	}
	if _, ok := m.AreaOfEdge("P1-A"); ok {
		t.Fatal("P1-A is in an area")
	}
	if e, _ := m.Edge("P1-A"); e.MaxSpeed != 0 {
		t.Fatalf("P1-A maxSpeed = %v, want 0", e.MaxSpeed)
	}
}
