package usecases

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// areaBlockerPrefix starts the blocker of a robot waiting for a closing area: the text fleetmap.Refused answers.
const areaBlockerPrefix = "area:"

// Closure reads the closure of the fleet that carries the id, whatever its status. A closure of an area the map
// no longer has is read too, with nobody inside, so an operator can reopen it by id.
func (s *Service) Closure(ctx context.Context, fleetID, closureID string) (ClosureView, error) {
	rows, err := s.closureRows(ctx, fleetID)
	if err != nil {
		return ClosureView{}, err
	}
	i := slices.IndexFunc(rows, func(r closure.State) bool { return r.ClosureID == closureID })
	if i < 0 {
		return ClosureView{}, fmt.Errorf("%w: %s", ErrClosureNotFound, closureID)
	}
	views, err := s.closureViews(ctx, fleetID, rows[i:i+1])
	if err != nil {
		return ClosureView{}, err
	}
	return views[0], nil
}

// Closures lists every closure row of the fleet in area id order, the OPEN ones too (a row is never deleted: an
// OPEN row is the history of its area), never nil.
func (s *Service) Closures(ctx context.Context, fleetID string) ([]ClosureView, error) {
	rows, err := s.closureRows(ctx, fleetID)
	if err != nil {
		return nil, err
	}
	return s.closureViews(ctx, fleetID, rows)
}

// closureRows are the fleet's rows sorted by area id, whatever order the adapter answers in.
func (s *Service) closureRows(ctx context.Context, fleetID string) ([]closure.State, error) {
	if err := s.fleet(fleetID); err != nil {
		return nil, err
	}
	rows, err := s.d.ClosureReader.List(ctx, fleetID)
	if err != nil {
		return nil, err
	}
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b closure.State) int { return cmp.Compare(a.AreaID, b.AreaID) })
	return rows, nil
}

// closureViews renders the rows with the robots inside their areas, from the registry and the fleet row.
func (s *Service) closureViews(ctx context.Context, fleetID string, rows []closure.State) ([]ClosureView, error) {
	rs, err := s.d.Robots.List(ctx)
	if err != nil {
		return nil, err
	}
	fm, err := s.reservations(ctx, fleetID)
	if err != nil {
		return nil, err
	}
	out := make([]ClosureView, 0, len(rows))
	for _, st := range rows {
		var inside []robot.ID
		if a, ok := s.m.Area(st.AreaID); ok {
			inside = robotsInside(fm, a, rs)
		}
		out = append(out, closureView(closure.Rehydrate(st), inside))
	}
	return out, nil
}

// robotsInside are the registered robots inside the area, online or not (a robot of unknown whereabouts is never
// assumed gone): those holding an element of it and those whose last node is in it. Sorted by key, never nil. It
// is the one definition of "inside" the tick and the closure read share.
func robotsInside(fm *fleetmap.FleetMap, a fleetmap.Area, rs []*robot.Robot) []robot.ID {
	out := []robot.ID{}
	for _, r := range rs {
		if standsIn(fm, r.ID().Key(), r.Node(), a) {
			out = append(out, r.ID())
		}
	}
	slices.SortFunc(out, func(x, y robot.ID) int { return strings.Compare(x.Key(), y.Key()) })
	return out
}

// standsIn tells whether the robot with this key and last node is inside the area.
func standsIn(fm *fleetmap.FleetMap, key, node string, a fleetmap.Area) bool {
	return fm.HoldsAny(key, a) || a.ContainsNode(node)
}

// areaOfBlocker is the area id a wait blocker names, false when the robot waits for a robot.
func areaOfBlocker(blocker string) (string, bool) {
	return strings.CutPrefix(blocker, areaBlockerPrefix)
}

// areaReads is what the area and closure parts of the fleet and robot reads need: the fleet row's reservations and
// the closure rows by area id. The zero value is a map without areas, which pays no read for it.
type areaReads struct {
	fm   *fleetmap.FleetMap
	rows map[string]closure.State
}

func (s *Service) loadAreaReads(ctx context.Context, fleetID string) (areaReads, error) {
	if len(s.m.Areas()) == 0 {
		return areaReads{}, nil
	}
	fm, err := s.reservations(ctx, fleetID)
	if err != nil {
		return areaReads{}, err
	}
	rows, err := s.d.ClosureReader.List(ctx, fleetID)
	if err != nil {
		return areaReads{}, err
	}
	byArea := make(map[string]closure.State, len(rows))
	for _, st := range rows {
		byArea[st.AreaID] = st
	}
	return areaReads{fm: fm, rows: byArea}, nil
}

// waiting is the wait of the robot with this key for a CLEARING or CLOSED area, nil when it waits for a robot, for
// nothing or for an area that is OPEN again (a wait left behind by a reopening shows nothing until the next tick
// clears it).
func (a areaReads) waiting(key string) *WaitingView {
	if a.fm == nil {
		return nil
	}
	w, ok := a.fm.WaitOf(key)
	if !ok {
		return nil
	}
	id, ok := areaOfBlocker(w.Blocker)
	if !ok {
		return nil
	}
	st, ok := a.rows[id]
	if !ok || st.Status == closure.StatusOpen {
		return nil
	}
	return &WaitingView{AreaID: id, NodeID: w.Node, Since: w.Since, ClosureID: st.ClosureID, ClosureStatus: string(st.Status)}
}
