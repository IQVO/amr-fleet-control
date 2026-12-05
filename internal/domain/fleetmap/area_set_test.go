package fleetmap_test

import (
	"reflect"
	"testing"
)

// An area is a set: a node or an edge listed twice inside the SAME area is the
// same node or edge. Membership is kept and a handoff point is listed once.
func TestAreaIsASetForRepeatedNodesAndEdges(t *testing.T) {
	s := grid()
	s.Areas[0].Nodes = []string{"N1", "N2", "N1", "N2"}
	s.Areas[0].Edges = []string{"N1-N2", "N1-N2"}
	a, ok := mustMap(t, s).Area("A1")
	if !ok {
		t.Fatal("A1")
	}
	if !a.ContainsNode("N1") || !a.ContainsEdge("N1-N2") {
		t.Fatalf("membership lost on a repeated id: %+v", a)
	}
	if hp := a.HandoffPoints(); !reflect.DeepEqual(hp, []string{"HP2"}) {
		t.Fatalf("HandoffPoints = %q, want [HP2] once: a repeated node is the same node", hp)
	}
}

// The equal boundary of the baked speed limit: an edge and its area limit it
// alike, and the edge keeps that value.
func TestAnAreasSpeedLimitAtTheEqualBoundary(t *testing.T) {
	s := grid()
	s.Edges[0].MaxSpeed, s.Areas[0].MaxSpeed = 0.5, 0.5
	if e, _ := mustMap(t, s).Edge("N1-N2"); e.MaxSpeed != 0.5 {
		t.Fatalf("N1-N2 maxSpeed = %v, want 0.5", e.MaxSpeed)
	}
}
