package closure

import (
	"time"

	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// The four facts of an area closure. They are value types: the wire encoding belongs to the events adapter.
// HandoffPointIDs is sorted and never nil; RobotsInside is sorted by robot key and never nil.

// TrafficAreaClosed is raised when a CLEARING area has no robot inside any more.
type TrafficAreaClosed struct {
	FleetID, AreaID, ClosureID, MapVersion string
	HandoffPointIDs                        []string
	ClosedAt                               time.Time
}

// TrafficAreaClosureReverted is raised when a CLOSED area has a robot inside again.
type TrafficAreaClosureReverted struct {
	FleetID, AreaID, ClosureID, MapVersion string
	HandoffPointIDs                        []string
	RobotsInside                           []robot.ID
	RevertedAt                             time.Time
}

// TrafficAreaReopened is raised when a CLEARING or CLOSED area is reopened by command.
type TrafficAreaReopened struct {
	FleetID, AreaID, ClosureID, MapVersion string
	HandoffPointIDs                        []string
	ReopenedAt                             time.Time
}

// TrafficAreaClearanceStalled is raised once per CLEARING period when the area is not clear after the timeout.
type TrafficAreaClearanceStalled struct {
	FleetID, AreaID, ClosureID, MapVersion string
	HandoffPointIDs                        []string
	RobotsInside                           []robot.ID
	StalledAt                              time.Time
}
