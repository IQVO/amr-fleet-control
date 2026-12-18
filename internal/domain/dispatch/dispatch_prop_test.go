package dispatch_test

import (
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/IQVO/amr-fleet-control/internal/domain/dispatch"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/mission"
)

func pbtJoins(e fleetmap.Edge, a, b string) bool {
	return (e.A == a && e.B == b) || (e.A == b && e.B == a)
}

// pbtCheckPlan asserts a plan chains over map edges, reaches the targets in order with their actions,
// and ends on the last target.
func pbtCheckPlan(rt *rapid.T, m *fleetmap.Map, start string, targets []dispatch.Target, steps []mission.Step) {
	if steps[0].Node != start || steps[0].Edge != "" {
		rt.Fatalf("plan starts at %+v, not %s", steps[0], start)
	}
	for i := 1; i < len(steps); i++ {
		e, found := m.Edge(steps[i].Edge)
		if !found || !pbtJoins(e, steps[i-1].Node, steps[i].Node) {
			rt.Fatalf("step %d: edge %s does not join %s and %s", i, steps[i].Edge, steps[i-1].Node, steps[i].Node)
		}
	}
	at := 0
	for _, tg := range targets {
		i := slices.IndexFunc(steps[at:], func(s mission.Step) bool { return s.Node == tg.Node })
		if i < 0 {
			rt.Fatalf("target %s is not reached in order in %v", tg.Node, steps)
		}
		at += i
		if tg.Action != "" && steps[at].Action != tg.Action {
			rt.Fatalf("target %s should carry %q, the plan has %q", tg.Node, tg.Action, steps[at].Action)
		}
	}
	if len(targets) > 0 && steps[len(steps)-1].Node != targets[len(targets)-1].Node {
		rt.Fatalf("plan ends at %s, the last target is %s", steps[len(steps)-1].Node, targets[len(targets)-1].Node)
	}
}

// TestPlanChainsTargetsInOrderProp: for any start and targets on the floor, the plan starts at start,
// every step is joined to the previous one by an edge of the map, each target's action sits on a step
// at its node, the targets are reached in order, and the plan ends on the last target.
func TestPlanChainsTargetsInOrderProp(t *testing.T) {
	m := floor(t)
	rapid.Check(t, func(rt *rapid.T) {
		ids := m.NodeIDs()
		start := rapid.SampledFrom(ids).Draw(rt, "start")
		actions := rapid.SampledFrom([]string{"", "", mission.ActionPick, mission.ActionDrop})
		targets := rapid.SliceOfN(rapid.Custom(func(rt *rapid.T) dispatch.Target {
			return dispatch.Target{Node: rapid.SampledFrom(ids).Draw(rt, "node"), Action: actions.Draw(rt, "action")}
		}), 0, 4).Draw(rt, "targets")
		steps, ok := dispatch.Plan(m, start, targets, nil)
		// the floor is connected and nothing is avoided: only two actions landing on one step refuse a plan
		if refused := pbtDoubleAction(targets, start); ok == refused {
			rt.Fatalf("Plan(%s, %v) ok=%v, but two actions on one step = %v", start, targets, ok, refused)
		}
		if ok {
			pbtCheckPlan(rt, m, start, targets, steps)
		}
	})
}

// pbtDoubleAction reports whether two actions are asked of the same step: consecutive targets on one node
// (or the start node) share a step, which carries one action only (the documented refusal).
func pbtDoubleAction(targets []dispatch.Target, start string) bool {
	cur, has := start, false
	for _, tg := range targets {
		if tg.Node != cur {
			cur, has = tg.Node, false
		}
		if tg.Action != "" {
			if has {
				return true
			}
			has = true
		}
	}
	return false
}

// pbtWindowCase is one Window call: a route of numbered steps, who holds what, and the cursor.
type pbtWindowCase struct {
	route                       []mission.Step
	holders                     map[string]string
	baseEnd, reached, ahead, nn int
}

func pbtDrawWindow(rt *rapid.T) pbtWindowCase {
	n := rapid.IntRange(2, 8).Draw(rt, "steps")
	route := make([]mission.Step, n)
	for i := range route {
		route[i] = mission.Step{Node: "n" + string(rune('0'+i))}
		if i > 0 {
			route[i].Edge = "e" + string(rune('0'+i))
		}
	}
	holders := rapid.MapOf(rapid.SampledFrom(append(nodeIDs(route), edgeIDs(route)...)), rapid.SampledFrom([]string{"me", "you", "them"})).Draw(rt, "holders")
	baseEnd := rapid.IntRange(0, n-1).Draw(rt, "baseEnd")
	return pbtWindowCase{route: route, holders: holders, baseEnd: baseEnd, reached: rapid.IntRange(0, baseEnd).Draw(rt, "reached"),
		ahead: rapid.IntRange(0, 5).Draw(rt, "ahead"), nn: n}
}

// free reports whether the robot "me" may enter step i: neither its node nor its edge is another robot's.
func (c pbtWindowCase) free(i int) bool {
	for _, id := range []string{c.route[i].Node, c.route[i].Edge} {
		if h, ok := c.holders[id]; ok && h != "me" {
			return false
		}
	}
	return true
}

// checkStop: at the limit there is no blocker; short of it the next step is held by the named robot.
func (c pbtWindowCase) checkStop(rt *rapid.T, end, limit int, blocker, wanted string) {
	if end >= limit {
		if blocker != "" || wanted != "" {
			rt.Fatalf("reached the limit but reports a blocker %q %q", blocker, wanted)
		}
		return
	}
	next := c.route[end+1]
	if c.free(end + 1) {
		rt.Fatalf("stopped at %d although step %d is free", end, end+1)
	}
	if blocker == "" || wanted != next.Node || (blocker != c.holders[next.Node] && blocker != c.holders[next.Edge]) {
		rt.Fatalf("stopped at %d: blocker %q wanted %q, next %+v", end, blocker, wanted, next)
	}
}

// TestWindowReleasesOnlyFreeElementsProp: the released end never moves back or past reached+ahead / the
// last step; every step it releases is free or the robot's own; and when it stops early it names the
// robot that holds the next node or edge (and the node it wanted).
func TestWindowReleasesOnlyFreeElementsProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		c := pbtDrawWindow(rt)
		get := func(id string) (string, bool) { h, ok := c.holders[id]; return h, ok }
		end, blocker, wanted := dispatch.Window(c.route, c.baseEnd, c.reached, c.ahead, "me", get, get)
		limit := min(c.reached+c.ahead, c.nn-1)
		if end < c.baseEnd || (limit >= c.baseEnd && end > limit) {
			rt.Fatalf("end %d outside [%d, %d]", end, c.baseEnd, limit)
		}
		for i := c.baseEnd + 1; i <= end; i++ {
			if !c.free(i) {
				rt.Fatalf("released step %d held by another robot: %+v", i, c.route[i])
			}
		}
		c.checkStop(rt, end, limit, blocker, wanted)
	})
}

func nodeIDs(r []mission.Step) []string {
	var out []string
	for _, s := range r {
		out = append(out, s.Node)
	}
	return out
}

func edgeIDs(r []mission.Step) []string {
	var out []string
	for _, s := range r[1:] {
		out = append(out, s.Edge)
	}
	return out
}
