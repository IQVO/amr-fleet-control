package usecases

import (
	"context"
	"errors"
	"fmt"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
)

// ClosureRequest asks to close one traffic area. ClosureID is the caller's own id: repeating it is a no-op.
type ClosureRequest struct{ FleetID, ClosureID, AreaID, Reason string }

// RequestClosure starts closing an area: the closure is CLEARING and the tick closes it once no robot is inside
// (ADR 0008). The same closure id again changes nothing; another id on a closing area is ErrAlreadyClosing.
func (s *Service) RequestClosure(ctx context.Context, req ClosureRequest) (ClosureView, error) {
	if err := s.fleet(req.FleetID); err != nil {
		return ClosureView{}, err
	}
	if req.AreaID == "" {
		return ClosureView{}, fmt.Errorf("%w: area_id is required", ErrInvalidRequest)
	}
	area, ok := s.m.Area(req.AreaID)
	if !ok {
		return ClosureView{}, fmt.Errorf("%w: %s", ErrAreaNotFound, req.AreaID)
	}
	var view ClosureView
	err := s.inFleet(ctx, func(u *unit) error {
		c, err := u.requestClosure(req, area)
		if err != nil {
			return err
		}
		view = closureView(c, u.insideOf(area))
		return nil
	})
	return view, err
}

// requestClosure records the request on the area's closure, creating it OPEN first when the area has none. The
// closure is saved only when the call changed it.
func (u *unit) requestClosure(req ClosureRequest, area fleetmap.Area) (*closure.AreaClosure, error) {
	if other := u.closureHolding(req.ClosureID); other != nil && other.AreaID() != area.ID {
		return nil, fmt.Errorf("%w: closure id %s belongs to area %s", ErrInvalidRequest, req.ClosureID, other.AreaID())
	}
	c := u.closures[area.ID]
	if c == nil {
		c = closure.Open(u.s.m.FleetID(), area.ID)
		u.closures[area.ID] = c
	}
	wasOpen := c.Status() == closure.StatusOpen
	if _, err := c.Request(req.ClosureID, req.Reason, u.s.m.Version(), area.HandoffPoints(), u.now); errors.Is(err, closure.ErrAlreadyClosing) {
		return nil, err
	} else if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	if wasOpen {
		u.touchC(c)
	}
	return c, nil
}

// closureHolding is the loaded closure that carries the id (by area id order), nil for no id or no closure.
func (u *unit) closureHolding(closureID string) *closure.AreaClosure {
	if closureID == "" {
		return nil
	}
	for _, id := range u.closureIDs() {
		if u.closures[id].ClosureID() == closureID {
			return u.closures[id]
		}
	}
	return nil
}

// ReopenClosure opens the area of the closure again. The queued legs and the parked robots move in the same
// unit. Reopening a closure that is already OPEN changes nothing.
func (s *Service) ReopenClosure(ctx context.Context, fleetID, closureID string) (ClosureView, error) {
	if err := s.fleet(fleetID); err != nil {
		return ClosureView{}, err
	}
	var view ClosureView
	err := s.inFleet(ctx, func(u *unit) error {
		c := u.closureHolding(closureID)
		if c == nil {
			return fmt.Errorf("%w: %s", ErrClosureNotFound, closureID)
		}
		evs, err := c.Reopen(u.now)
		if err != nil {
			return err
		}
		if len(evs) > 0 {
			u.raise(evs...)
			u.touchC(c)
			u.applyClosure(c)
			if err := u.schedule(); err != nil {
				return err
			}
		}
		view = closureView(c, nil)
		return nil
	})
	return view, err
}
