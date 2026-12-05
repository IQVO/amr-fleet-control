package usecases

import (
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// clearance is the tick's closing step (ADR 0008): by area id, a CLEARING area with nobody inside is closed,
// one that is still not clear after the clearance timeout raises the stall once, and a CLOSED area a robot
// is inside again is reverted. A closure changes at most once per tick, so a quiet tick writes nothing.
// Rows whose area is not in the map are skipped.
func (u *unit) clearance() error {
	for _, id := range u.closureIDs() {
		a, ok := u.s.m.Area(id)
		if !ok { // a row whose area the map no longer has
			continue
		}
		c := u.closures[id]
		evs, err := u.transition(c, u.insideOf(a))
		if err != nil {
			return err
		}
		if len(evs) > 0 {
			u.raise(evs...)
			u.touchC(c)
		}
	}
	return nil
}

// transition is the one change the closure's status allows now. Cleared is called only on CLEARING and Revert
// only on CLOSED, so the aggregate's refusal of a repeated command cannot happen here and is never hidden.
func (u *unit) transition(c *closure.AreaClosure, inside []robot.ID) ([]any, error) {
	if c.Status() == closure.StatusClearing {
		return u.settle(c, inside)
	}
	if c.Status() == closure.StatusClosed && len(inside) > 0 {
		return c.Revert(u.now, inside)
	}
	return nil, nil
}

// settle closes a CLEARING area nobody is inside, else stalls it when its clearing period outlasted the timeout.
func (u *unit) settle(c *closure.AreaClosure, inside []robot.ID) ([]any, error) {
	if len(inside) == 0 {
		return c.Cleared(u.now)
	}
	if u.now.Sub(c.ClearingSince()) > u.s.cfg.ClearanceTimeout {
		return c.Stall(u.now, inside)
	}
	return nil, nil
}
