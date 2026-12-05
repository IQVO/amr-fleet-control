package usecases

import (
	"context"
	"slices"
	"sync"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// loadClosures reads the fleet's closure rows into the unit, keyed by area id, and tells the fleet map which
// areas are closing. A map without areas has no rows, so it pays no query. A row whose area is not in this map
// version is kept as loaded and changes nothing else (the fleet map and the tick ignore it).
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
	u.applyClosures()
	return nil
}

// missingAreaWarned remembers the area ids already reported as missing from the map, once per process.
var missingAreaWarned sync.Map

// applyClosures tells the fleet map about every loaded closure, by area id. The closing state is runtime
// state: it is never part of the persisted fleet row.
func (u *unit) applyClosures() {
	for _, id := range u.closureIDs() {
		u.applyClosure(u.closures[id])
	}
}

// applyClosure marks the closure's area closing (CLEARING or CLOSED) with the robots standing in it that hold
// nothing there, or open (OPEN). A row whose area is not in the map is ignored and reported once.
func (u *unit) applyClosure(c *closure.AreaClosure) {
	a, ok := u.s.m.Area(c.AreaID())
	if !ok {
		if _, seen := missingAreaWarned.LoadOrStore(c.AreaID(), true); !seen {
			u.s.d.Log.Warn("a closure row names an area the map does not have; it is ignored", "area", sanitizeLog(c.AreaID()))
		}
		return
	}
	if c.Status() == closure.StatusOpen {
		u.fm.SetOpen(a.ID)
		return
	}
	u.fm.SetClosing(a.ID, u.insiders(a))
}

// closureIDs are the area ids of the loaded closures, sorted.
func (u *unit) closureIDs() []string {
	ids := make([]string, 0, len(u.closures))
	for id := range u.closures {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// insideOf are the robots inside the area, registered ones only and online or not (a robot of unknown
// whereabouts is never assumed gone), sorted by key, never nil.
func (u *unit) insideOf(a fleetmap.Area) []robot.ID {
	out := []robot.ID{}
	for _, k := range u.keys {
		if u.inside(k, a) {
			out = append(out, u.robots[k].ID())
		}
	}
	return out
}

// insiders are the keys of the robots inside the area that hold nothing of it: they stand there and may stay.
func (u *unit) insiders(a fleetmap.Area) []string {
	out := []string{}
	for _, id := range u.insideOf(a) {
		if !u.fm.HoldsAny(id.Key(), a) {
			out = append(out, id.Key())
		}
	}
	return out
}

// flushClosures saves every touched closure, by area id, inside the unit's transaction and before the
// outbox append.
func (u *unit) flushClosures() error {
	for _, id := range u.closureIDs() {
		if !u.dirtyC[id] {
			continue
		}
		if err := u.s.d.Closures.Save(u.ctx, u.closures[id].State()); err != nil {
			return err
		}
	}
	return nil
}

// touchC marks a closure to be saved when the unit of work ends.
func (u *unit) touchC(c *closure.AreaClosure) { u.dirtyC[c.AreaID()] = true }
