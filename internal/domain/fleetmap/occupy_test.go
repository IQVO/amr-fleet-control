package fleetmap_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
)

// Where a robot stands is a fact, not a request: a robot found on a node of a full area still holds that node,
// so nobody else is sent onto it, although the same robot could not have reserved the node by asking.
func TestOccupyHoldsTheNodeOfAFullAreaThatARobotStandsOn(t *testing.T) {
	f := fleetmap.NewFleetMap(mustMap(t, grid()))
	mustReserve(t, f, r1, nil, []string{"N1-N2"})
	mustReserve(t, f, r2, []string{"N2"}, nil) // A1 holds two robots: full
	refusedAs(t, f.Reserve(r3, []string{"N1"}, nil), fleetmap.ErrAreaFull, "node", "N1", "A1")
	if err := f.Occupy(r3, "N1"); err != nil {
		t.Fatalf("Occupy of the node r3 stands on = %v", err)
	}
	if nodes, _ := f.Held(r3); !reflect.DeepEqual(nodes, []string{"N1"}) {
		t.Fatalf("r3 holds %v, want [N1]", nodes)
	}
	if err := f.Reserve(r2, []string{"N1"}, nil); !errors.Is(err, fleetmap.ErrReserved) {
		t.Fatalf("another robot reserving the occupied node = %v, want ErrReserved", err)
	}
}

func TestOccupyHoldsTheNodeOfAClosingAreaThatAnOutsiderStandsOn(t *testing.T) {
	f := fleetmap.NewFleetMap(mustMap(t, grid()))
	f.SetClosing("A1", nil)
	refusedAs(t, f.Reserve(r3, []string{"N1"}, nil), fleetmap.ErrAreaClosed, "node", "N1", "A1")
	if err := f.Occupy(r3, "N1"); err != nil {
		t.Fatalf("Occupy in a closing area = %v", err)
	}
	if nodes, _ := f.Held(r3); !reflect.DeepEqual(nodes, []string{"N1"}) {
		t.Fatalf("r3 holds %v, want [N1]", nodes)
	}
}

func TestOccupyRefusesANodeAnotherRobotHolds(t *testing.T) {
	f := fleetmap.NewFleetMap(mustMap(t, grid()))
	mustReserve(t, f, r1, []string{"N3"}, nil)
	err := f.Occupy(r2, "N3")
	if !errors.Is(err, fleetmap.ErrReserved) || !strings.Contains(err.Error(), r1) {
		t.Fatalf("Occupy of a node r1 holds = %v, want ErrReserved naming %s", err, r1)
	}
	if nodes, _ := f.Held(r2); len(nodes) != 0 {
		t.Fatalf("a refused Occupy still reserved %v", nodes)
	}
	if nodes, _ := f.Held(r1); !reflect.DeepEqual(nodes, []string{"N3"}) {
		t.Fatalf("r1 lost its node: %v", nodes)
	}
}

func TestOccupyOfTheNodeARobotAlreadyHoldsChangesNothing(t *testing.T) {
	f := fleetmap.NewFleetMap(mustMap(t, grid()))
	mustReserve(t, f, r1, []string{"N3"}, nil)
	if err := f.Occupy(r1, "N3"); err != nil {
		t.Fatalf("Occupy of its own node = %v", err)
	}
	if nodes, _ := f.Held(r1); !reflect.DeepEqual(nodes, []string{"N3"}) {
		t.Fatalf("r1 holds %v, want [N3]", nodes)
	}
}

func TestOccupyRefusesAnUnknownNodeAndARobotWithoutAName(t *testing.T) {
	f := fleetmap.NewFleetMap(mustMap(t, grid()))
	if err := f.Occupy(r1, "NOPE"); !errors.Is(err, fleetmap.ErrUnknownElement) {
		t.Fatalf("unknown node = %v, want ErrUnknownElement", err)
	}
	if err := f.Occupy("", "N3"); !errors.Is(err, fleetmap.ErrUnknownElement) {
		t.Fatalf("no robot = %v, want ErrUnknownElement", err)
	}
	if nodes, _ := f.Held(""); len(nodes) != 0 {
		t.Fatalf("a nameless robot holds %v", nodes)
	}
}
