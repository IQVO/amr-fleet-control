package memory

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
)

// Closures is the in-memory ports.Closures: one state per fleet and area, like the area_closures table.
type Closures struct{ s *Store }

func NewClosures(s *Store) *Closures { return &Closures{s: s} }

type closureKey struct{ fleet, area string }

// List answers the fleet's closures ordered by area id.
func (r *Closures) List(_ context.Context, fleetID string) ([]closure.State, error) {
	var out []closure.State
	r.s.with(func(t *tables) {
		for k, st := range t.closures {
			if k.fleet == fleetID {
				out = append(out, cloneClosure(st))
			}
		}
	})
	slices.SortFunc(out, func(a, b closure.State) int { return strings.Compare(a.AreaID, b.AreaID) })
	return out, nil
}

// Save stores the state under its fleet and area. Like the Postgres adapter, stalled is derived on the way
// in: it holds only while the closure is CLEARING and has a stall time. Times are cut to the microsecond the
// way TIMESTAMPTZ does, so a row reads back the same from both adapters.
func (r *Closures) Save(_ context.Context, s closure.State) error {
	s = cloneClosure(s)
	s.RequestedAt, s.ClearedAt = s.RequestedAt.Truncate(time.Microsecond), s.ClearedAt.Truncate(time.Microsecond)
	s.ReopenedAt, s.StalledAt = s.ReopenedAt.Truncate(time.Microsecond), s.StalledAt.Truncate(time.Microsecond)
	s.ClearingSince = s.ClearingSince.Truncate(time.Microsecond)
	s.Stalled = !s.StalledAt.IsZero() && s.Status == closure.StatusClearing
	r.s.with(func(t *tables) { t.closures[closureKey{s.FleetID, s.AreaID}] = s })
	return nil
}

func cloneClosure(s closure.State) closure.State {
	s.HandoffPointIDs = slices.Clone(s.HandoffPointIDs)
	if s.HandoffPointIDs == nil {
		s.HandoffPointIDs = []string{}
	}
	return s
}
