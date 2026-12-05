package fleetmap_test

import (
	"reflect"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
)

// twoAreas is grid() plus A2 over the bottom row (N3, N4, edge N3-N4), shared and unlimited; the
// two edges between the rows belong to no area.
func twoAreas() fleetmap.Spec {
	s := grid()
	s.Areas = append(s.Areas, fleetmap.AreaSpec{ID: "A2", Kind: fleetmap.AreaShared, Nodes: []string{"N3", "N4"}, Edges: []string{"N3-N4"}})
	return s
}

// held is twoAreas() with R1 on N1 and N2, R2 on edge N1-N2 and N3, R3 on N4 and R4 on the
// inter-row edge N1-N3: every way a robot can be inside, or outside, an area.
func held(t *testing.T) *fleetmap.FleetMap {
	t.Helper()
	f := fleetmap.NewFleetMap(mustMap(t, twoAreas()))
	for r, res := range map[string]struct{ nodes, edges []string }{
		r1:       {[]string{"N1", "N2"}, nil},
		r2:       {[]string{"N3"}, []string{"N1-N2"}},
		r3:       {[]string{"N4"}, nil},
		"EMU/R4": {nil, []string{"N1-N3"}},
	} {
		if err := f.Reserve(r, res.nodes, res.edges); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// Inside lists each robot holding a node or an edge of the area once, by key, whatever it holds
// elsewhere; an area nobody holds, or no area at all, lists nobody (never nil).
func TestInsideListsTheDistinctRobotsHoldingAnElementOfTheArea(t *testing.T) {
	f := held(t)
	for _, c := range []struct {
		area string
		want []string
	}{
		{"A1", []string{r1, r2}},
		{"A2", []string{r2, r3}},
		{"NOPE", []string{}},
		{"", []string{}},
	} {
		// Map order is random: a few reads must all be sorted, so an unsorted answer cannot pass by luck.
		for i := 0; i < 8; i++ {
			if got := f.Inside(c.area); got == nil || !reflect.DeepEqual(got, c.want) {
				t.Fatalf("Inside(%q) = %q, want %q", c.area, got, c.want)
			}
		}
	}
	f.Retain(r1, []string{"N1-N3"}, nil)
	if got := f.Inside("A1"); !reflect.DeepEqual(got, []string{r2}) {
		t.Fatalf("after R1 left A1 = %q, want R2 only", got)
	}
}

func TestInsideSortsThreeRobots(t *testing.T) {
	// A2 has no robot limit: through Reserve, a limited area of two cannot hold three robots.
	f := fleetmap.NewFleetMap(mustMap(t, twoAreas()))
	for r, res := range map[string]struct{ nodes, edges []string }{
		r3: {[]string{"N3"}, nil}, r1: {[]string{"N4"}, nil}, r2: {nil, []string{"N3-N4"}},
	} {
		if err := f.Reserve(r, res.nodes, res.edges); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 8; i++ {
		if got := f.Inside("A2"); !reflect.DeepEqual(got, []string{r1, r2, r3}) {
			t.Fatalf("Inside(A2) = %q, want the three robots by key", got)
		}
	}
}

// HoldsAny is true for a robot holding a node or an edge of the area, and false for one holding an
// element elsewhere, or nothing, or not being in the fleet.
func TestHoldsAnyReportsWhetherTheRobotHoldsAnElementOfTheArea(t *testing.T) {
	f := held(t)
	a1, _ := f.Map().Area("A1")
	a2, _ := f.Map().Area("A2")
	for _, c := range []struct {
		robot string
		area  fleetmap.Area
		want  bool
	}{
		{r1, a1, true}, // nodes N1 and N2
		{r2, a1, true}, // the edge N1-N2 only
		{r2, a2, true}, // the node N3 only
		{r3, a2, true}, // the node N4 only
		{r3, a1, false},
		{"EMU/R4", a1, false}, // the inter-row edge N1-N3: in no area
		{"EMU/R4", a2, false},
		{"EMU/R9", a1, false},
	} {
		if got := f.HoldsAny(c.robot, c.area); got != c.want {
			t.Errorf("HoldsAny(%s, %s) = %v, want %v", c.robot, c.area.ID, got, c.want)
		}
	}
}
