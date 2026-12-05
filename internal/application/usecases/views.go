package usecases

import (
	"time"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/mission"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// LegView is the relationship-4 read model of a leg (zero values are absent).
type LegView struct {
	LegID, FleetID, ContainerID, From, To, Reference, Status string
	Robot                                                    robot.ID
	Reason, RobotError, MapVersion                           string
	AcceptedAt, AssignedAt, PickedUpAt, EndedAt              time.Time
}

// AreaView is the read model of one traffic area of the fleet's map (ADR 0007): its kind, its
// limits (nil: no limit) and the robots holding an element of it, by key (never nil).
type AreaView struct {
	AreaID, Kind string
	MaxSpeed     *float64
	MaxRobots    *int
	RobotsInside []robot.ID
}

func legView(fleetID string, m *mission.Mission) LegView {
	return LegView{LegID: m.ID(), FleetID: fleetID, ContainerID: m.ContainerID(), From: m.From(), To: m.To(),
		Reference: m.Reference(), Status: string(m.Status()), Robot: m.Robot(), Reason: string(m.Reason()),
		RobotError: m.RobotError(), MapVersion: m.MapVersion(), AcceptedAt: m.AcceptedAt(), AssignedAt: m.AssignedAt(),
		PickedUpAt: m.PickedUpAt(), EndedAt: m.EndedAt()}
}

// ClosureView is the read model of one area's closure (ADR 0008). Status is OPEN, CLEARING or CLOSED; a zero
// time is none; RobotsInside is never nil.
type ClosureView struct {
	ClosureID, AreaID, Status, Reason string
	RequestedAt, ClearedAt            time.Time
	RobotsInside                      []robot.ID
}

// closureView renders a closure with the robots inside its area. An OPEN closure has none inside.
func closureView(c *closure.AreaClosure, inside []robot.ID) ClosureView {
	in := []robot.ID{}
	if c.Status() != closure.StatusOpen {
		in = append(in, inside...)
	}
	return ClosureView{ClosureID: c.ClosureID(), AreaID: c.AreaID(), Status: string(c.Status()), Reason: c.Reason(),
		RequestedAt: c.RequestedAt(), ClearedAt: c.ClearedAt(), RobotsInside: in}
}
