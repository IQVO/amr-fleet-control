package a2a

import (
	"context"
	"fmt"
	"strings"

	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// skillFleetState is the one fleet-state skill (ADR 0009): the required view argument selects the read.
const skillFleetState = "read_fleet_state"

// The views of skillFleetState; each delegates to the use case its former one-per-endpoint skill used.
const (
	viewFleet    = "fleet"
	viewRobot    = "robot"
	viewLeg      = "leg"
	viewOpenLegs = "open_legs"
)

var fleetViews = []string{viewFleet, viewRobot, viewLeg, viewOpenLegs}

// runFleetState answers the view the caller selected; a missing or unknown view is invalid-argument.
func runFleetState(ctx context.Context, d Deps, a args) (map[string]any, string, *problem) {
	switch a.View {
	case viewFleet:
		return getFleet(ctx, d, a)
	case viewOpenLegs:
		return listOpenLegs(ctx, d, a)
	case viewLeg:
		return getLeg(ctx, d, a)
	case viewRobot:
		return getRobot(ctx, d, a)
	case "":
		return nil, "", problemInvalidArgument("view is required (one of " + strings.Join(fleetViews, ", ") + ")")
	default:
		return nil, "", problemInvalidArgument("view must be one of " + strings.Join(fleetViews, ", "))
	}
}

func getFleet(ctx context.Context, d Deps, a args) (map[string]any, string, *problem) {
	v, err := d.Reads.Fleet(ctx, a.FleetID)
	if err != nil {
		return nil, "", problemFromUseCase(ctx, err)
	}
	return map[string]any{"fleet": fleetDTO(v)}, fmt.Sprintf("Fleet %s on map %s version %s: %d robots, %d available, %d legs queued.",
		v.FleetID, v.MapID, v.MapVersion, v.Capacity.RobotsTotal, v.Capacity.RobotsAvailable, v.Capacity.LegsQueued), nil
}

func listOpenLegs(ctx context.Context, d Deps, a args) (map[string]any, string, *problem) {
	ls, err := d.Reads.OpenLegs(ctx, a.FleetID)
	if err != nil {
		return nil, "", problemFromUseCase(ctx, err)
	}
	out := make([]map[string]any, 0, len(ls))
	for _, l := range ls {
		out = append(out, legDTO(l))
	}
	return map[string]any{"legs": out}, fmt.Sprintf("%d open legs.", len(out)), nil
}

func getLeg(ctx context.Context, d Deps, a args) (map[string]any, string, *problem) {
	if a.LegID == "" {
		return nil, "", problemInvalidArgument("legId is required")
	}
	v, err := d.Reads.Leg(ctx, a.FleetID, a.LegID)
	if err != nil {
		return nil, "", problemFromUseCase(ctx, err)
	}
	return map[string]any{"leg": legDTO(v)}, fmt.Sprintf("Leg %s (%s, %s to %s) is %s.", v.LegID, v.ContainerID, v.From, v.To, v.Status), nil
}

func getRobot(ctx context.Context, d Deps, a args) (map[string]any, string, *problem) {
	if a.Manufacturer == "" || a.SerialNumber == "" {
		return nil, "", problemInvalidArgument("manufacturer and serialNumber are required")
	}
	v, err := d.Reads.Robot(ctx, a.FleetID, robot.ID{Manufacturer: a.Manufacturer, SerialNumber: a.SerialNumber})
	if err != nil {
		return nil, "", problemFromUseCase(ctx, err)
	}
	return map[string]any{"robot": robotDTO(v)}, fmt.Sprintf("Robot %s is %s at %.0f%%.", v.ID.Key(), v.State, v.Battery), nil
}
