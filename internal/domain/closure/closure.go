// Package closure is the AreaClosure aggregate: one fleet's decision to close one traffic area (ADR 0008).
// It keeps the closure's status and its times; the robots inside the area are never stored, the caller
// passes them in when a command needs them.
package closure

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// Status is where a closure stands: OPEN (no closure in force), CLEARING (asked, robots may still be inside)
// or CLOSED (no robot inside).
type Status string

const (
	StatusOpen     Status = "OPEN"
	StatusClearing Status = "CLEARING"
	StatusClosed   Status = "CLOSED"
)

var (
	// ErrInvalidClosure is answered for an argument or a status a command cannot work with.
	ErrInvalidClosure = errors.New("invalid area closure")
	// ErrAlreadyClosing is answered by Request when the area already has a closure with another id.
	ErrAlreadyClosing = errors.New("the area already has an open closure")

	errZeroTime = fmt.Errorf("%w: the time is zero", ErrInvalidClosure)
)

// MaxReasonLength is the longest reason, counted in runes.
const MaxReasonLength = 200

// State is the persisted form of one area's closure.
type State struct {
	FleetID, AreaID, ClosureID string
	Status                     Status
	Reason, MapVersion         string
	HandoffPointIDs            []string
	RequestedAt, ClearedAt     time.Time
	ReopenedAt, StalledAt      time.Time
	// ClearingSince is the start of the current CLEARING period: the request, or the last revert. A closed or
	// reopened closure keeps it as history.
	ClearingSince time.Time
	Stalled       bool
}

// AreaClosure is the closure of one area of one fleet.
type AreaClosure struct{ s State }

// Open builds the OPEN aggregate of an area. It cannot fail, so an empty fleet or area id is not refused
// here: Request on such an aggregate answers ErrInvalidClosure naming the id.
func Open(fleetID, areaID string) *AreaClosure {
	return Rehydrate(State{FleetID: fleetID, AreaID: areaID, Status: StatusOpen})
}

// Rehydrate rebuilds an aggregate from its persisted state, copying it.
func Rehydrate(s State) *AreaClosure {
	s.HandoffPointIDs = slices.Clone(s.HandoffPointIDs)
	if s.HandoffPointIDs == nil {
		s.HandoffPointIDs = []string{}
	}
	s.RequestedAt, s.ClearedAt = s.RequestedAt.UTC(), s.ClearedAt.UTC()
	s.ReopenedAt, s.StalledAt = s.ReopenedAt.UTC(), s.StalledAt.UTC()
	s.ClearingSince = s.ClearingSince.UTC()
	return &AreaClosure{s: s}
}

// State returns a deep copy of the persisted form.
func (c *AreaClosure) State() State {
	s := c.s
	s.HandoffPointIDs = slices.Clone(s.HandoffPointIDs)
	return s
}

func (c *AreaClosure) FleetID() string           { return c.s.FleetID }
func (c *AreaClosure) AreaID() string            { return c.s.AreaID }
func (c *AreaClosure) ClosureID() string         { return c.s.ClosureID }
func (c *AreaClosure) Status() Status            { return c.s.Status }
func (c *AreaClosure) Reason() string            { return c.s.Reason }
func (c *AreaClosure) MapVersion() string        { return c.s.MapVersion }
func (c *AreaClosure) HandoffPointIDs() []string { return slices.Clone(c.s.HandoffPointIDs) }
func (c *AreaClosure) RequestedAt() time.Time    { return c.s.RequestedAt }
func (c *AreaClosure) ClearedAt() time.Time      { return c.s.ClearedAt }
func (c *AreaClosure) ReopenedAt() time.Time     { return c.s.ReopenedAt }
func (c *AreaClosure) StalledAt() time.Time      { return c.s.StalledAt }
func (c *AreaClosure) ClearingSince() time.Time  { return c.s.ClearingSince }
func (c *AreaClosure) Stalled() bool             { return c.s.Stalled }

// Request moves OPEN to CLEARING and records the closure. It publishes nothing. While the area is CLEARING or
// CLOSED, the current closure id is a no-op and another id is ErrAlreadyClosing. On an OPEN area the id of its
// last, reopened closure is refused: a delayed repeat of an old request must never close the area again. The
// handoff points are copied and sorted.
func (c *AreaClosure) Request(closureID, reason, mapVersion string, handoffs []string, at time.Time) ([]any, error) {
	if err := c.checkRequest(closureID, reason, mapVersion, at); err != nil {
		return nil, err
	}
	if c.s.Status == StatusClearing || c.s.Status == StatusClosed {
		if closureID == c.s.ClosureID {
			return nil, nil
		}
		return nil, fmt.Errorf("%w: %s is closing under %s", ErrAlreadyClosing, c.s.AreaID, c.s.ClosureID)
	}
	if c.s.Status != StatusOpen {
		return nil, fmt.Errorf("%w: status %q", ErrInvalidClosure, c.s.Status)
	}
	if closureID == c.s.ClosureID && !c.s.ReopenedAt.IsZero() {
		return nil, fmt.Errorf("%w: the closure id was used and reopened: %s", ErrInvalidClosure, closureID)
	}
	hp := sortedStrings(handoffs)
	c.s.ClosureID, c.s.Reason, c.s.MapVersion, c.s.HandoffPointIDs = closureID, reason, mapVersion, hp
	c.s.Status, c.s.RequestedAt, c.s.ClearingSince = StatusClearing, at.UTC(), at.UTC()
	c.s.ClearedAt, c.s.ReopenedAt, c.s.StalledAt, c.s.Stalled = time.Time{}, time.Time{}, time.Time{}, false
	return nil, nil
}

func (c *AreaClosure) checkRequest(closureID, reason, mapVersion string, at time.Time) error {
	if c.s.FleetID == "" {
		return fmt.Errorf("%w: the fleet id is empty", ErrInvalidClosure)
	}
	if c.s.AreaID == "" {
		return fmt.Errorf("%w: the area id is empty", ErrInvalidClosure)
	}
	if closureID == "" {
		return fmt.Errorf("%w: the closure id is empty", ErrInvalidClosure)
	}
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("%w: the reason is empty", ErrInvalidClosure)
	}
	if utf8.RuneCountInString(reason) > MaxReasonLength {
		return fmt.Errorf("%w: the reason is longer than %d characters", ErrInvalidClosure, MaxReasonLength)
	}
	if mapVersion == "" {
		return fmt.Errorf("%w: the map version is empty", ErrInvalidClosure)
	}
	if at.IsZero() {
		return errZeroTime
	}
	return nil
}

// Cleared moves CLEARING to CLOSED once no robot is inside; the caller checks that.
func (c *AreaClosure) Cleared(at time.Time) ([]any, error) {
	if c.s.Status != StatusClearing {
		return nil, c.wrongStatus("cleared")
	}
	if at.IsZero() {
		return nil, errZeroTime
	}
	c.s.Status, c.s.ClearedAt, c.s.Stalled = StatusClosed, at.UTC(), false
	return []any{TrafficAreaClosed{FleetID: c.s.FleetID, AreaID: c.s.AreaID, ClosureID: c.s.ClosureID,
		MapVersion: c.s.MapVersion, HandoffPointIDs: slices.Clone(c.s.HandoffPointIDs), ClosedAt: c.s.ClearedAt}}, nil
}

// Revert moves CLOSED back to CLEARING because a robot is inside again, and names the robots.
func (c *AreaClosure) Revert(at time.Time, inside []robot.ID) ([]any, error) {
	if c.s.Status != StatusClosed {
		return nil, c.wrongStatus("reverted")
	}
	if at.IsZero() {
		return nil, errZeroTime
	}
	c.s.Status, c.s.Stalled, c.s.StalledAt, c.s.ClearingSince = StatusClearing, false, time.Time{}, at.UTC()
	return []any{TrafficAreaClosureReverted{FleetID: c.s.FleetID, AreaID: c.s.AreaID, ClosureID: c.s.ClosureID,
		MapVersion: c.s.MapVersion, HandoffPointIDs: slices.Clone(c.s.HandoffPointIDs),
		RobotsInside: sortedRobots(inside), RevertedAt: at.UTC()}}, nil
}

// Reopen moves CLEARING or CLOSED to OPEN. An OPEN area is a no-op. The closure's other fields stay: the row is
// the last closure of the area.
func (c *AreaClosure) Reopen(at time.Time) ([]any, error) {
	if c.s.Status == StatusOpen {
		return nil, nil
	}
	if c.s.Status != StatusClearing && c.s.Status != StatusClosed {
		return nil, c.wrongStatus("reopened")
	}
	if at.IsZero() {
		return nil, errZeroTime
	}
	c.s.Status, c.s.ReopenedAt, c.s.Stalled = StatusOpen, at.UTC(), false
	return []any{TrafficAreaReopened{FleetID: c.s.FleetID, AreaID: c.s.AreaID, ClosureID: c.s.ClosureID,
		MapVersion: c.s.MapVersion, HandoffPointIDs: slices.Clone(c.s.HandoffPointIDs), ReopenedAt: c.s.ReopenedAt}}, nil
}

// Stall records that a CLEARING area is not clear after its timeout, once per CLEARING period. In any other
// status, or when already stalled, it is a no-op: the tick may call it every second.
func (c *AreaClosure) Stall(at time.Time, inside []robot.ID) ([]any, error) {
	if c.s.Status != StatusClearing {
		return nil, nil
	}
	if c.s.Stalled {
		return nil, nil
	}
	if at.IsZero() {
		return nil, errZeroTime
	}
	c.s.Stalled, c.s.StalledAt = true, at.UTC()
	return []any{TrafficAreaClearanceStalled{FleetID: c.s.FleetID, AreaID: c.s.AreaID, ClosureID: c.s.ClosureID,
		MapVersion: c.s.MapVersion, HandoffPointIDs: slices.Clone(c.s.HandoffPointIDs),
		RobotsInside: sortedRobots(inside), StalledAt: c.s.StalledAt}}, nil
}

func (c *AreaClosure) wrongStatus(what string) error {
	return fmt.Errorf("%w: area %s is %s and cannot be %s", ErrInvalidClosure, c.s.AreaID, c.s.Status, what)
}

func sortedStrings(in []string) []string {
	out := slices.Clone(in)
	if out == nil {
		out = []string{}
	}
	slices.Sort(out)
	return out
}

func sortedRobots(in []robot.ID) []robot.ID {
	out := make([]robot.ID, len(in))
	copy(out, in)
	slices.SortFunc(out, func(a, b robot.ID) int { return strings.Compare(a.Key(), b.Key()) })
	return out
}
