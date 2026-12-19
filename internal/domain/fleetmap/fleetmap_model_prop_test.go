package fleetmap_test

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
)

// ---- FleetMap: deadlocks and admission answers of the reservation model (wave 2) ----

// cycleOf is the model's cycle through robot: the robots met by following "waits for the robot holding
// the node" from robot until it comes back to robot, sorted; nil when the walk never returns.
func (h *reserveHarness) cycleOf(robot string) []string {
	seen := map[string]bool{}
	for cur := robot; ; {
		w, waiting := h.waits[cur]
		if !waiting || seen[cur] {
			return nil
		}
		seen[cur] = true
		if w.Blocker == robot {
			return slices.Sorted(maps.Keys(seen))
		}
		cur = w.Blocker
	}
}

// modelCycles is every cycle of the wait-for graph once, ordered by its first robot.
func (h *reserveHarness) modelCycles() [][]string {
	byKey := map[string][]string{}
	for r := range h.waits {
		if c := h.cycleOf(r); c != nil {
			byKey[strings.Join(c, ",")] = c
		}
	}
	out := slices.Collect(maps.Values(byKey))
	slices.SortFunc(out, func(a, b []string) int { return strings.Compare(a[0], b[0]) })
	return out
}

// detectDeadlocks: one DeadlockDetected per cycle not reported before, in cycle order, each with a fresh
// id; a dissolved cycle is forgotten, so it is reported again when it forms again.
func (h *reserveHarness) detectDeadlocks(t *rapid.T) {
	at := time.Date(2026, 11, 20, 9, rapid.IntRange(0, 59).Draw(t, "min"), 0, 0, time.UTC)
	var want []fleetmap.DeadlockDetected
	current := map[string]bool{}
	next := h.ids
	for _, c := range h.modelCycles() {
		k := strings.Join(c, ",")
		current[k] = true
		if h.reported[k] {
			continue
		}
		next++
		nodes := make([]string, len(c))
		for i, r := range c {
			nodes[i] = h.waits[r].Node
		}
		want = append(want, fleetmap.DeadlockDetected{DeadlockID: fmt.Sprintf("dl-%d", next), Robots: c, Nodes: nodes, At: at})
	}
	minted := h.ids
	got := h.f.DetectDeadlocks(at, func() string { minted++; return fmt.Sprintf("dl-%d", minted) })
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DetectDeadlocks = %+v, want %+v (waits %v)", got, want, h.waits)
	}
	h.ids, h.reported = next, current
}

// refusedWant is the model's answer to Refused: who the robot waits for, or nothing.
func (h *reserveHarness) refusedWant(robot, id string, edge bool) (string, bool) {
	err := h.refusal(robot, id, edge)
	if err == nil {
		return "", false
	}
	if errors.Is(err, fleetmap.ErrAreaClosed) {
		return "area:" + h.areaOf(id, edge), true
	}
	return slices.Sorted(maps.Keys(h.inside(h.areaOf(id, edge))))[0], true
}

// observe asks the read side of the admission rule and of the reservations, as the window, the planner
// and the read model do; every answer must be the model's.
func (h *reserveHarness) observe(t *rapid.T) {
	robot := rapid.SampledFrom(pbtRobotKeys).Draw(t, "robot")
	edge := rapid.Bool().Draw(t, "edge")
	ids := h.allNodes
	what := "node"
	if edge {
		ids, what = h.allEdges, "edge"
	}
	id := rapid.SampledFrom(ids).Draw(t, "id")
	gotBy, gotRefused := h.f.Refused(robot, what, id)
	if wantBy, wantRefused := h.refusedWant(robot, id, edge); gotBy != wantBy || gotRefused != wantRefused {
		t.Fatalf("Refused(%s, %s %s) = %q/%v, model %q/%v", robot, what, id, gotBy, gotRefused, wantBy, wantRefused)
	}
	for _, name := range []string{"ZONE", "LANE"} {
		a, _ := h.f.Map().Area(name)
		if got, want := h.f.HoldsAny(robot, a), h.inside(name)[robot]; got != want {
			t.Fatalf("HoldsAny(%s, %s) = %v, model %v", robot, name, got, want)
		}
	}
	nodes, edges := h.f.Held(robot)
	if !slices.Equal(nodes, pbtHeldBy(h.nodes, robot)) || !slices.Equal(edges, pbtHeldBy(h.edges, robot)) {
		t.Fatalf("Held(%s) = %v %v, model %v %v", robot, nodes, edges, pbtHeldBy(h.nodes, robot), pbtHeldBy(h.edges, robot))
	}
}

func pbtHeldBy(held map[string]string, robot string) []string {
	var out []string
	for id, r := range held {
		if r == robot {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// checkDeadlocks: the persisted deadlock keys are the model's, the closing areas are listed sorted (never
// nil), and every cycle started when its latest wait did.
func (h *reserveHarness) checkDeadlocks(t *rapid.T) {
	if got, want := h.f.State().Deadlocks, slices.Sorted(maps.Keys(h.reported)); !slices.Equal(got, want) || got == nil {
		t.Fatalf("deadlocks %v, model %v", got, want)
	}
	if got, want := h.f.Closing(), slices.Sorted(maps.Keys(h.closing)); !slices.Equal(got, want) || got == nil {
		t.Fatalf("Closing() = %v, model %v", got, want)
	}
	for _, c := range h.modelCycles() {
		var latest time.Time
		for _, r := range c {
			if s := h.waits[r].Since; s.After(latest) {
				latest = s
			}
		}
		if got := h.f.CycleSince(c); !got.Equal(latest) {
			t.Fatalf("CycleSince(%v) = %v, model %v", c, got, latest)
		}
	}
}

func (h *reserveHarness) labels() []string {
	var out []string
	add := func(on bool, label string) {
		if on {
			out = append(out, label)
		}
	}
	add(len(h.nodes)+len(h.edges) > 0, "RESERVED")
	add(len(h.inside("ZONE")) >= 1, "ZONE_FULL")
	add(len(h.closing) > 0, "CLOSING")
	add(len(h.waits) > 0, "WAITING")
	add(len(h.reported) > 0, "DEADLOCK_REPORTED")
	for _, c := range h.lastCauses {
		add(errors.Is(c, fleetmap.ErrAreaFull), "REFUSED_FULL")
		add(errors.Is(c, fleetmap.ErrAreaClosed), "REFUSED_CLOSED")
		add(errors.Is(c, fleetmap.ErrReserved), "REFUSED_RESERVED")
	}
	return out
}

func runFleetMapModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(rt *rapid.T) {
		h := newReserveHarness(rt)
		cov.repeat(rt, map[string]func(*rapid.T){
			"reserve": h.reserve, "retain": h.retain, "release": h.release, "setWait": h.setWait, "clearWait": h.clearWait,
			"setClosing": h.setClosing, "setOpen": h.setOpen, "occupy": h.occupy, "detectDeadlocks": h.detectDeadlocks,
			"observe": h.observe,
		}, func(t *rapid.T) {
			h.check(t)
			h.checkDeadlocks(t)
		}, h.labels)
	})
}

// TestFleetMapReservationsMatchTheModelPropCoverage: every command runs, and a full and a closing area, a
// reported deadlock and each kind of refusal are reached at rapid's default 100 checks.
func TestFleetMapReservationsMatchTheModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runFleetMapModel(t, cov)
	cov.require(t, "RESERVED", "ZONE_FULL", "CLOSING", "WAITING", "DEADLOCK_REPORTED", "REFUSED_FULL", "REFUSED_CLOSED", "REFUSED_RESERVED")
}
