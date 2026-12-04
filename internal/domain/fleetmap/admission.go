package fleetmap

import (
	"errors"
	"fmt"
)

// The admission rule (ADR 0007 decision 5): one rule decides whether a robot may reserve a map
// element, enforced by FleetMap.Reserve and consulted by the advisory window, route planning and
// target selection, so a refused robot waits outside an area instead of failing. In this order:
// an element of a closing area is allowed only to a robot inside that area (it holds an element of
// it, or is one of its insiders); else an element of an area with a robot limit is allowed only to
// a robot inside it, or while fewer than the limit are; else it is allowed.
var (
	// ErrAreaClosed is returned for an element of a closing area the robot is not inside.
	ErrAreaClosed = errors.New("the element is in a closing area the robot is not inside")
	// ErrAreaFull is returned for an element of an area that already holds its robot limit.
	ErrAreaFull = errors.New("the area already holds its maximum number of robots")
)

// SetClosing marks the area closing with the robots allowed inside it besides the ones holding an
// element of it: the robots reported standing in it that hold nothing there. An unknown area id
// changes nothing. Not persisted: State() carries no closure, the closure rows own them and every
// unit of work applies them again after it loaded.
func (f *FleetMap) SetClosing(areaID string, insiders []string) {
	if _, ok := f.m.Area(areaID); !ok {
		return
	}
	set := map[string]bool{}
	for _, r := range insiders {
		set[r] = true
	}
	f.closing[areaID] = set
}

// SetOpen marks the area open again: its robot limit, if any, is all that applies.
func (f *FleetMap) SetOpen(areaID string) { delete(f.closing, areaID) }

// Occupy records that the robot stands on the node. Where a robot stands is a fact, not a request, so the
// admission rule does not apply: a robot found in a full or a closing area (after a restart, a map change
// that lowered a limit, or a push) still holds the node it stands on and nobody else is sent there. A node
// another robot holds is still refused.
func (f *FleetMap) Occupy(robot, node string) error {
	if robot == "" {
		return fmt.Errorf("%w: a reservation needs a robot", ErrUnknownElement)
	}
	if !f.m.hasNode(node) {
		return fmt.Errorf("%w: node %s", ErrUnknownElement, node)
	}
	if h, ok := f.nodes[node]; ok && h != robot {
		return fmt.Errorf("%w: node %s is held by %s", ErrReserved, node, h)
	}
	f.nodes[node] = robot
	return nil
}

// Closing returns the ids of the closing areas, sorted; never nil.
func (f *FleetMap) Closing() []string { return sortedKeys(f.closing) }

// Refused reports whether the admission rule refuses robot the element id (what is "node" or
// "edge"), and who it waits for: `area:<areaId>` for a closing area, the first robot inside by
// key for a full one. A pure read of the reservations and the closures.
func (f *FleetMap) Refused(robot, what, id string) (string, bool) {
	a, err := f.refusal(robot, what, id)
	if err == nil {
		return "", false
	}
	if errors.Is(err, ErrAreaClosed) {
		return "area:" + a.ID, true
	}
	return f.Inside(a.ID)[0], true
}

// refusal applies the admission rule to one element: the area that refuses it, with ErrAreaClosed
// or ErrAreaFull, or a nil error when nothing does. An if chain, not a switch (MUTATION.md).
func (f *FleetMap) refusal(robot, what, id string) (Area, error) {
	a, in := f.areaOf(what, id)
	if !in || f.HoldsAny(robot, a) {
		return Area{}, nil
	}
	if insiders, closing := f.closing[a.ID]; closing {
		if !insiders[robot] {
			return a, ErrAreaClosed
		}
		return Area{}, nil
	}
	if a.MaxRobots > 0 && len(f.Inside(a.ID)) >= a.MaxRobots {
		return a, ErrAreaFull
	}
	return Area{}, nil
}

func (f *FleetMap) areaOf(what, id string) (Area, bool) {
	if what == "node" {
		return f.m.AreaOfNode(id)
	}
	return f.m.AreaOfEdge(id)
}

// admit is the admission rule's answer for one element of a reservation: nil, or the rule's error
// naming the element and its area.
func (f *FleetMap) admit(robot, what, id string) error {
	a, err := f.refusal(robot, what, id)
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %s %s in area %s", err, what, id, a.ID)
}
