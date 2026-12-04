package usecases

import (
	"context"

	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// areaViews lists the map's traffic areas by id with the robots holding an element of each
// (fleetmap.Inside on the fleet row's reservations), never nil. The fleet row is read through
// ports.Reservations: a writer's Fleets, a reader's (cmd/mcp, cmd/a2a) lock-free Get.
func (s *Service) areaViews(ctx context.Context, fleetID string, rs []*robot.Robot) ([]AreaView, error) {
	out := []AreaView{}
	fm, err := s.reservations(ctx, fleetID)
	if err != nil {
		return nil, err
	}
	ids := map[string]robot.ID{}
	for _, r := range rs {
		ids[r.ID().Key()] = r.ID()
	}
	for _, a := range s.m.Areas() {
		v := AreaView{AreaID: a.ID, Kind: string(a.Kind), MaxSpeed: optional(a.MaxSpeed), MaxRobots: optional(a.MaxRobots),
			RobotsInside: []robot.ID{}}
		for _, key := range fm.Inside(a.ID) {
			if id, ok := ids[key]; ok {
				v.RobotsInside = append(v.RobotsInside, id)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// reservations rehydrates the fleet row's reservations into a FleetMap of this map version, as the
// unit of work does: no row, or a row of another version, starts with nothing reserved.
func (s *Service) reservations(ctx context.Context, fleetID string) (*fleetmap.FleetMap, error) {
	rec, found, err := s.d.Reservations.Get(ctx, fleetID)
	if err != nil {
		return nil, err
	}
	fm := fleetmap.NewFleetMap(s.m)
	if found && rec.MapVersion == s.m.Version() {
		if fm, err = fleetmap.Rehydrate(s.m, rec.Reservations); err != nil {
			return nil, err
		}
	}
	return fm, nil
}

// optional publishes a limit of the map as itself, and no limit (0) as nil.
func optional[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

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
