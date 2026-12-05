// Package dispatch holds the pure policies of fleet control: which robot takes a leg (decision
// D6), the route a mission drives, how far its base may be released (decision D7), and the
// nearest free charger or parking node (decisions D10, D11).
package dispatch

import (
	"strings"

	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/mission"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

const eps = 1e-9

// Candidate is an assignable robot and the node it stands on.
type Candidate struct {
	Robot   robot.ID
	Node    string
	Battery float64
}

// Choose returns the candidate with the shortest route to pickup, then the higher battery, then
// the lower robot key. Unreachable candidates are skipped, and so is one whose every route to the
// pickup crosses a node of its own avoid set (avoidFor answers it per robot key; a nil avoidFor, or
// a nil set, avoids nothing).
func Choose(m *fleetmap.Map, pickup string, cands []Candidate, avoidFor func(string) map[string]bool) (Candidate, bool) {
	var best Candidate
	bestLen, found := 0.0, false
	for _, c := range cands {
		p, ok := m.Route(c.Node, pickup, avoidSet(avoidFor, c.Robot.Key()))
		if !ok {
			continue
		}
		if !found || better(p.Length, c, bestLen, best) {
			best, bestLen, found = c, p.Length, true
		}
	}
	return best, found
}

// avoidSet is the avoid set avoidFor answers for key; nothing when there is no avoidFor.
func avoidSet(avoidFor func(string) map[string]bool, key string) map[string]bool {
	if avoidFor == nil {
		return nil
	}
	return avoidFor(key)
}

// better: an if-chain (cover does not instrument the case expressions of a tagless switch), the battery compared
// both ways (a `!=` guard before `>` made the `>=` mutant unobservable) and the key by strings.Compare (robot keys
// of the candidates are unique, so `<` and `<=` chose alike).
func better(length float64, c Candidate, bestLen float64, best Candidate) bool {
	if length < bestLen-eps {
		return true
	}
	if length > bestLen+eps {
		return false
	}
	if c.Battery > best.Battery {
		return true
	}
	if c.Battery < best.Battery {
		return false
	}
	return strings.Compare(c.Robot.Key(), best.Robot.Key()) == -1
}

// Target is a node a route must reach, with the action to run there ("" for none).
type Target struct{ Node, Action string }

// Plan chains shortest paths (avoiding avoid) from start through every target in order; step 0 is
// start. A target equal to the current node puts its action on the current step.
func Plan(m *fleetmap.Map, start string, targets []Target, avoid map[string]bool) ([]mission.Step, bool) {
	if _, ok := m.Node(start); !ok {
		return nil, false
	}
	steps := []mission.Step{{Node: start}}
	cur := start
	for _, t := range targets {
		p, ok := m.Route(cur, t.Node, avoid)
		if !ok {
			return nil, false
		}
		for i := 1; i < len(p.Nodes); i++ {
			steps = append(steps, mission.Step{Node: p.Nodes[i], Edge: p.Edges[i-1]})
		}
		if t.Action != "" {
			last := &steps[len(steps)-1]
			if last.Action != "" {
				return nil, false
			}
			last.Action = t.Action
		}
		cur = t.Node
	}
	return steps, true
}

// Window extends a base from baseEnd towards reached+ahead (capped at the last step) while the
// next node and the edge into it are free or held by self. When it stops at an element held by
// another robot it returns that robot and the node it wanted.
func Window(route []mission.Step, baseEnd, reached, ahead int, self string, nodeHolder, edgeHolder func(string) (string, bool)) (int, string, string) {
	limit := min(reached+ahead, len(route)-1)
	end := baseEnd
	for end < limit {
		next := route[end+1]
		if h, ok := nodeHolder(next.Node); ok && h != self {
			return end, h, next.Node
		}
		if h, ok := edgeHolder(next.Edge); ok && h != self {
			return end, h, next.Node
		}
		end++
	}
	return end, "", ""
}

// NearestFree returns the node of kind with the shortest route from from among those free says
// are free, never through a node of avoid (the nodes of an area the robot may not enter; a route
// never avoids its own end); equal distances resolve to the lower id.
func NearestFree(m *fleetmap.Map, from string, kind fleetmap.NodeKind, avoid map[string]bool, free func(node string) bool) (string, bool) {
	best, bestLen := "", 0.0
	for _, id := range m.NodeIDs() {
		if n, _ := m.Node(id); n.Kind != kind || !free(id) {
			continue
		}
		p, ok := m.Route(from, id, avoid)
		if !ok {
			continue
		}
		if best == "" || p.Length < bestLen-eps {
			best, bestLen = id, p.Length
		}
	}
	return best, best != ""
}
