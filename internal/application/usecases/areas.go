package usecases

import (
	"context"

	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// areaViews lists the map's traffic areas by id with the robots holding an element of each
// (fleetmap.Inside on the fleet row's reservations), never nil. The service of a reader (cmd/mcp,
// cmd/a2a) has no fleet row and lists none.
func (s *Service) areaViews(ctx context.Context, fleetID string, rs []*robot.Robot) ([]AreaView, error) {
	out := []AreaView{}
	if s.d.Fleets == nil {
		return out, nil
	}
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
	rec, found, err := s.d.Fleets.Get(ctx, fleetID)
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
