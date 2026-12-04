package fleetmap_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
)

func mustReserve(t *testing.T, f *fleetmap.FleetMap, r string, nodes, edges []string) {
	t.Helper()
	if err := f.Reserve(r, nodes, edges); err != nil {
		t.Fatalf("Reserve(%s, %v, %v) = %v", r, nodes, edges, err)
	}
}

// refusedAs asserts that err wraps want and names the element and its area.
func refusedAs(t *testing.T, err error, want error, what, id, area string) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("Reserve = %v, want an error wrapping %v", err, want)
	}
	for _, part := range []string{what + " " + id, "area " + area} {
		if !strings.Contains(err.Error(), part) {
			t.Fatalf("Reserve = %q, want it to name %q", err, part)
		}
	}
}

func allowed(f *fleetmap.FleetMap, r, what, id string) bool {
	_, refused := f.Refused(r, what, id)
	return !refused
}

// A closing area admits only a robot inside it: one in its list of insiders, or one already holding
// an element of it. An outsider is refused every free element of the area with ErrAreaClosed that
// names the area and the element, reserves nothing, and waits for the area itself, not for a robot.
func TestAClosingAreaAdmitsOnlyARobotInsideIt(t *testing.T) {
	f := fleetmap.NewFleetMap(mustMap(t, grid()))
	mustReserve(t, f, r1, []string{"N2"}, nil) // inside before the area closed
	f.SetClosing("A1", []string{r2})
	if got := f.Closing(); !reflect.DeepEqual(got, []string{"A1"}) {
		t.Fatalf("Closing() = %q, want [A1]", got)
	}
	refusedAs(t, f.Reserve(r3, []string{"N1"}, nil), fleetmap.ErrAreaClosed, "node", "N1", "A1")
	refusedAs(t, f.Reserve(r3, []string{"N3"}, []string{"N1-N2"}), fleetmap.ErrAreaClosed, "edge", "N1-N2", "A1")
	if n, e := f.Held(r3); len(n) != 0 || len(e) != 0 {
		t.Fatalf("a refused reservation kept %v %v: reservations are all or nothing", n, e)
	}
	for _, c := range []struct{ what, id string }{{"node", "N1"}, {"node", "N2"}, {"edge", "N1-N2"}} {
		if b, refused := f.Refused(r3, c.what, c.id); !refused || b != "area:A1" {
			t.Fatalf("Refused(R3, %s %s) = %q %v, want the blocker area:A1", c.what, c.id, b, refused)
		}
	}
	for _, c := range []struct{ what, id string }{{"node", "N3"}, {"edge", "N1-N3"}, {"node", "N9"}} {
		if !allowed(f, r3, c.what, c.id) {
			t.Fatalf("Refused(R3, %s %s): not an element of the area, want allowed", c.what, c.id)
		}
	}
	mustReserve(t, f, r2, []string{"N1"}, nil)    // in the list of insiders, holding nothing there
	mustReserve(t, f, r1, nil, []string{"N1-N2"}) // already holding an element of the area
	if !allowed(f, r2, "edge", "N1-N2") || !allowed(f, r1, "node", "N1") {
		t.Fatal("a robot inside a closing area is refused an element of it")
	}
}

// SetOpen lifts the closure: the area's robot limit, if any, is all that applies again.
func TestSetOpenLiftsTheClosure(t *testing.T) {
	f := fleetmap.NewFleetMap(mustMap(t, grid()))
	mustReserve(t, f, r1, []string{"N2"}, nil)
	f.SetClosing("A1", []string{r2})
	mustReserve(t, f, r2, []string{"N1"}, nil) // full too: R1 and R2 are inside
	f.SetOpen("A1")
	if got := f.Closing(); got == nil || len(got) != 0 {
		t.Fatalf("Closing() after SetOpen = %#v, want an empty slice", got)
	}
	if b, refused := f.Refused(r3, "node", "N2"); !refused || b != r1 { // open again, but full
		t.Fatalf("Refused(R3, node N2) after SetOpen = %q %v, want refused by the lower key inside %s", b, refused, r1)
	}
	f.Retain(r1, nil, nil)
	if !allowed(f, r3, "node", "N2") {
		t.Fatal("SetOpen did not lift the closure")
	}
	mustReserve(t, f, r3, []string{"N2"}, []string{"N1-N2"})
}

// Closing lists the closing areas sorted; an unknown area id closes and opens nothing.
func TestClosingListsTheAreasSortedAndIgnoresAnUnknownArea(t *testing.T) {
	f := fleetmap.NewFleetMap(mustMap(t, twoAreas()))
	f.SetClosing("A2", nil)
	f.SetClosing("A1", []string{r1})
	f.SetClosing("NOPE", []string{r1})
	f.SetOpen("N1") // a node id is not an area id
	if got := f.Closing(); !reflect.DeepEqual(got, []string{"A1", "A2"}) {
		t.Fatalf("Closing() = %q, want [A1 A2]", got)
	}
	refusedAs(t, f.Reserve(r2, []string{"N3"}, nil), fleetmap.ErrAreaClosed, "node", "N3", "A2")
	f.SetOpen("A1")
	f.SetOpen("A1")
	f.SetOpen("NOPE")
	if got := f.Closing(); !reflect.DeepEqual(got, []string{"A2"}) {
		t.Fatalf("Closing() = %q, want [A2]", got)
	}
	if !allowed(f, r1, "node", "N1") || allowed(f, r1, "node", "N4") {
		t.Fatal("after SetOpen(A1): N1 must be allowed and N4, in the closing A2, refused")
	}
}

// A full area (MaxRobots 2, two robots inside) refuses a third robot with ErrAreaFull and the
// lower key inside as its blocker, whichever entered first; one of the two may reserve more
// elements inside; once one has left the area entirely the third is admitted.
func TestAFullAreaAdmitsOnlyARobotInsideItOrWhileItHasRoom(t *testing.T) {
	const first = "EMU/R9" // entered first
	f := fleetmap.NewFleetMap(mustMap(t, grid()))
	mustReserve(t, f, first, []string{"N2"}, nil)
	if !allowed(f, r3, "node", "N1") {
		t.Fatal("one robot inside an area of two: a second must be admitted")
	}
	mustReserve(t, f, r2, []string{"N1"}, nil) // the lower key, entered second: the area is full
	refusedAs(t, f.Reserve(r3, nil, []string{"N1-N2"}), fleetmap.ErrAreaFull, "edge", "N1-N2", "A1")
	if n, e := f.Held(r3); len(n) != 0 || len(e) != 0 {
		t.Fatalf("a refused reservation kept %v %v: reservations are all or nothing", n, e)
	}
	for _, c := range []struct{ what, id string }{{"node", "N1"}, {"node", "N2"}, {"edge", "N1-N2"}} {
		if b, refused := f.Refused(r3, c.what, c.id); !refused || b != r2 {
			t.Fatalf("Refused(R3, %s %s) = %q %v, want refused by the lower key inside, %s", c.what, c.id, b, refused, r2)
		}
	}
	mustReserve(t, f, r2, nil, []string{"N1-N2"}) // one of the two may take more inside
	if !allowed(f, first, "edge", "N1-N2") {
		t.Fatal("a robot inside a full area is refused an element of it")
	}
	f.Retain(first, nil, nil) // left the area entirely
	if !allowed(f, r3, "node", "N2") {
		t.Fatal("one robot inside an area of two: the third must be admitted")
	}
	mustReserve(t, f, r3, []string{"N2"}, nil)
	if b, refused := f.Refused("EMU/R4", "node", "N2"); !refused || b != r2 { // full again: R2 and R3
		t.Fatalf("Refused(R4, node N2) = %q %v, want refused by the lower key inside, %s", b, refused, r2)
	}
}

// An area without a robot limit never refuses: three robots hold elements of it and a fourth is
// admitted.
func TestAnAreaWithoutARobotLimitNeverRefuses(t *testing.T) {
	f := fleetmap.NewFleetMap(mustMap(t, twoAreas())) // A2 has no limit
	mustReserve(t, f, r1, []string{"N3"}, nil)
	mustReserve(t, f, r2, []string{"N4"}, nil)
	if !allowed(f, r3, "edge", "N3-N4") {
		t.Fatal("Refused by an area without a robot limit")
	}
	mustReserve(t, f, r3, nil, []string{"N3-N4"})
}

// A closing area that is also full refuses as closed: the closure comes first in the rule, so an
// insider is admitted although the area holds its limit, and nobody else is.
func TestAClosingAreaThatIsAlsoFullRefusesAsClosed(t *testing.T) {
	const listed = "EMU/R0" // in the insiders, holding nothing
	f := fleetmap.NewFleetMap(mustMap(t, grid()))
	mustReserve(t, f, r1, []string{"N1"}, nil)
	mustReserve(t, f, r2, []string{"N2"}, nil) // full
	f.SetClosing("A1", []string{r1, listed})
	err := f.Reserve(r3, nil, []string{"N1-N2"})
	refusedAs(t, err, fleetmap.ErrAreaClosed, "edge", "N1-N2", "A1")
	if errors.Is(err, fleetmap.ErrAreaFull) {
		t.Fatalf("Reserve = %v, want ErrAreaClosed only: the closure comes first", err)
	}
	if b, refused := f.Refused(r3, "edge", "N1-N2"); !refused || b != "area:A1" {
		t.Fatalf("Refused(R3, edge) = %q %v, want the blocker area:A1", b, refused)
	}
	mustReserve(t, f, listed, nil, []string{"N1-N2"}) // an insider, although the area is full
	if !allowed(f, r1, "edge", "N1-N2") || !allowed(f, r2, "edge", "N1-N2") {
		t.Fatal("a robot holding an element of the area is refused another one")
	}
}

// The closing areas are runtime state the closure rows own: neither State() (whose JSON key set is
// the one the stored-snapshot test pins) nor Rehydrate carry them.
func TestTheClosingAreasAreNeitherInTheStateNorRehydrated(t *testing.T) {
	m := mustMap(t, grid())
	f := fleetmap.NewFleetMap(m)
	mustReserve(t, f, r1, []string{"N1"}, nil)
	f.SetClosing("A1", []string{r1})
	s := f.State()
	if !reflect.DeepEqual(s, fleetmap.State{Nodes: map[string]string{"N1": r1}, Edges: map[string]string{},
		Waits: map[string]fleetmap.Wait{}, Deadlocks: []string{}}) {
		t.Fatalf("State() = %+v", s)
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if want := []string{"Deadlocks", "Edges", "Nodes", "Waits"}; !reflect.DeepEqual(keys, want) {
		t.Fatalf("the JSON keys of State() = %v, want %v", keys, want)
	}
	g, err := fleetmap.Rehydrate(m, s)
	if err != nil {
		t.Fatal(err)
	}
	if got := g.Closing(); got == nil || len(got) != 0 {
		t.Fatalf("Closing() after Rehydrate = %q, want an empty slice: a closure is never persisted", got)
	}
	mustReserve(t, g, r2, []string{"N2"}, nil)
}
