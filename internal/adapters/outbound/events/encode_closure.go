package events

import (
	"fmt"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// The four facts of an area closure (apis/asyncapi.yaml). Entity `trafficarea`; subject and Kafka key
// = the area id, so every fact of one area lands on one partition in order. Both lists are arrays and
// never null.

type trafficAreaClosed struct {
	FleetID         string    `json:"fleet_id"`
	AreaID          string    `json:"area_id"`
	ClosureID       string    `json:"closure_id"`
	MapVersion      string    `json:"map_version"`
	HandoffPointIDs []string  `json:"handoff_point_ids"`
	ClosedAt        time.Time `json:"closed_at"`
}

type trafficAreaClosureReverted struct {
	FleetID         string     `json:"fleet_id"`
	AreaID          string     `json:"area_id"`
	ClosureID       string     `json:"closure_id"`
	MapVersion      string     `json:"map_version"`
	HandoffPointIDs []string   `json:"handoff_point_ids"`
	RobotsInside    []robotRef `json:"robots_inside"`
	RevertedAt      time.Time  `json:"reverted_at"`
}

type trafficAreaReopened struct {
	FleetID         string    `json:"fleet_id"`
	AreaID          string    `json:"area_id"`
	ClosureID       string    `json:"closure_id"`
	MapVersion      string    `json:"map_version"`
	HandoffPointIDs []string  `json:"handoff_point_ids"`
	ReopenedAt      time.Time `json:"reopened_at"`
}

type trafficAreaClearanceStalled struct {
	FleetID         string     `json:"fleet_id"`
	AreaID          string     `json:"area_id"`
	ClosureID       string     `json:"closure_id"`
	MapVersion      string     `json:"map_version"`
	HandoffPointIDs []string   `json:"handoff_point_ids"`
	RobotsInside    []robotRef `json:"robots_inside"`
	StalledAt       time.Time  `json:"stalled_at"`
}

func describeClosure(fleetID string, e any) (occurrence, error) {
	const entity = "trafficarea"
	switch ev := e.(type) {
	case closure.TrafficAreaClosed:
		return occurrence{entity, "TrafficAreaClosed", ev.AreaID, ev.ClosedAt.UTC(), trafficAreaClosed{fleetID, ev.AreaID, ev.ClosureID,
			ev.MapVersion, nonNil(ev.HandoffPointIDs), ev.ClosedAt.UTC()}}, nil
	case closure.TrafficAreaClosureReverted:
		return occurrence{entity, "TrafficAreaClosureReverted", ev.AreaID, ev.RevertedAt.UTC(), trafficAreaClosureReverted{fleetID, ev.AreaID,
			ev.ClosureID, ev.MapVersion, nonNil(ev.HandoffPointIDs), refs(ev.RobotsInside), ev.RevertedAt.UTC()}}, nil
	case closure.TrafficAreaReopened:
		return occurrence{entity, "TrafficAreaReopened", ev.AreaID, ev.ReopenedAt.UTC(), trafficAreaReopened{fleetID, ev.AreaID, ev.ClosureID,
			ev.MapVersion, nonNil(ev.HandoffPointIDs), ev.ReopenedAt.UTC()}}, nil
	case closure.TrafficAreaClearanceStalled:
		return occurrence{entity, "TrafficAreaClearanceStalled", ev.AreaID, ev.StalledAt.UTC(), trafficAreaClearanceStalled{fleetID, ev.AreaID,
			ev.ClosureID, ev.MapVersion, nonNil(ev.HandoffPointIDs), refs(ev.RobotsInside), ev.StalledAt.UTC()}}, nil
	default:
		return occurrence{}, errNoEncoder(e)
	}
}

// refs is the robot reference list of a payload: never nil, so it encodes as [].
func refs(ids []robot.ID) []robotRef {
	out := make([]robotRef, 0, len(ids))
	for _, id := range ids {
		out = append(out, ref(id))
	}
	return out
}

// errNoEncoder is the one refusal of an event the outbox cannot encode, shared by every describe.
func errNoEncoder(e any) error {
	return fmt.Errorf("events: no CloudEvents encoder for %T", e)
}
