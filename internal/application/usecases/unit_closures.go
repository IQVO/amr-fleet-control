package usecases

import (
	"context"
	"slices"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
)

// loadClosures reads the fleet's closure rows into the unit, keyed by area id. A map without areas has
// none, so it pays no query. A row whose area is not in this map version is kept as loaded: what it means
// is for the use cases that drive the closures.
func (u *unit) loadClosures(ctx context.Context) error {
	u.closures, u.dirtyC = map[string]*closure.AreaClosure{}, map[string]bool{}
	if len(u.s.m.Areas()) == 0 {
		return nil
	}
	rows, err := u.s.d.Closures.List(ctx, u.s.m.FleetID())
	if err != nil {
		return err
	}
	for _, s := range rows {
		u.closures[s.AreaID] = closure.Rehydrate(s)
	}
	return nil
}

// flushClosures saves every touched closure, by area id, inside the unit's transaction and before the
// outbox append.
func (u *unit) flushClosures() error {
	ids := make([]string, 0, len(u.dirtyC))
	for id := range u.dirtyC {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if err := u.s.d.Closures.Save(u.ctx, u.closures[id].State()); err != nil {
			return err
		}
	}
	return nil
}

// touchC marks a closure to be saved when the unit of work ends.
func (u *unit) touchC(c *closure.AreaClosure) { u.dirtyC[c.AreaID()] = true }
