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
