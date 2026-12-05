package usecases

import (
	"fmt"
	"slices"

	"github.com/IQVO/amr-fleet-control/internal/domain/dispatch"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/mission"
)

// inside reports whether the robot is inside the area (ADR 0007 decision 6): it holds an element
// of the area, or reports standing on a node of it. No permit is stored: the answer is recomputed
// from the reservations and the robot's report on every call.
func (u *unit) inside(key string, a fleetmap.Area) bool {
	if u.fm.HoldsAny(key, a) {
		return true
	}
	r := u.robots[key]
	return r != nil && a.ContainsNode(r.Node())
}

// avoidFor is the avoid set of the robot's routes: every node of every area the admission rule
// refuses to it (FleetMap.Refused on one node of the area answers for the whole area), never an
// area it is inside. nil when nothing is refused, so a map without areas plans exactly as before.
func (u *unit) avoidFor(key string) map[string]bool {
	var avoid map[string]bool
	for _, a := range u.s.m.Areas() {
		if u.inside(key, a) {
			continue
		}
		if _, refused := u.fm.Refused(key, "node", a.NodeIDs()[0]); !refused {
			continue
		}
		if avoid == nil {
			avoid = map[string]bool{}
		}
		for _, n := range a.NodeIDs() {
			avoid[n] = true
		}
	}
	return avoid
}

// holders are the two holder functions the advisory window consults for the robot: the robot
// holding the element, else the admission rule's blocker for an element of an area the robot may
// not enter. So the window stops before such an element and the robot waits there, for the area
// (`area:<areaId>`) or for the first robot inside it by key, instead of failing.
func (u *unit) holders(key string) (nodeHolder, edgeHolder func(string) (string, bool)) {
	return func(id string) (string, bool) {
			if h, ok := u.fm.NodeHolder(id); ok {
				return h, true
			}
			return u.fm.Refused(key, "node", id)
		}, func(id string) (string, bool) {
			if h, ok := u.fm.EdgeHolder(id); ok {
				return h, true
			}
			return u.fm.Refused(key, "edge", id)
		}
}

// serve picks the robot for a queued leg and plans its whole route: the candidate nearest to the pickup by
// its own way, and, when that robot cannot plan on to the drop (an area it must avoid lies on the way), the
// next nearest, so a leg does not wait on a robot that cannot serve it while another one can. Without areas
// every candidate plans the same pickup-to-drop stretch, so the answer is the one of the nearest robot.
func (u *unit) serve(ms *mission.Mission, cands []dispatch.Candidate) (dispatch.Candidate, []mission.Step, bool) {
	targets := []dispatch.Target{{Node: ms.PickupNode(), Action: mission.ActionPick}, {Node: ms.DropNode(), Action: mission.ActionDrop}}
	pool := slices.Clone(cands)
	for len(pool) > 0 {
		c, ok := dispatch.Choose(u.s.m, ms.PickupNode(), pool, u.avoidFor)
		if !ok {
			return dispatch.Candidate{}, nil, false
		}
		if route, planned := dispatch.Plan(u.s.m, c.Node, targets, u.avoidFor(c.Robot.Key())); planned {
			return c, route, true
		}
		pool = slices.DeleteFunc(pool, func(x dispatch.Candidate) bool { return x.Robot == c.Robot })
	}
	return dispatch.Candidate{}, nil, false
}

// closingAreaOf is the id of the node's area when that area is closing.
func (u *unit) closingAreaOf(node string) (string, bool) {
	a, in := u.s.m.AreaOfNode(node)
	if !in || !slices.Contains(u.fm.Closing(), a.ID) {
		return "", false
	}
	return a.ID, true
}

// heldByClosure reports whether a queued leg touches a closing area at its pickup or its drop: it waits QUEUED
// until the area is open again.
func (u *unit) heldByClosure(ms *mission.Mission) bool {
	_, pickup := u.closingAreaOf(ms.PickupNode())
	_, drop := u.closingAreaOf(ms.DropNode())
	return pickup || drop
}

// refuseClosingHandoffs refuses a new leg whose pickup or drop (in this order) is in a closing area.
func (u *unit) refuseClosingHandoffs(from, pickup, to, drop string) error {
	for _, h := range []struct{ handoff, node string }{{from, pickup}, {to, drop}} {
		if area, closing := u.closingAreaOf(h.node); closing {
			return fmt.Errorf("%w: %s is in closing area %s", ErrAreaClosed, h.handoff, area)
		}
	}
	return nil
}
