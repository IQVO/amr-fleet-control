package a2a

import (
	"context"
	"fmt"

	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
)

const (
	skillGetAreaClosure   = "get_area_closure"
	skillListAreaClosures = "list_area_closures"
)

// runClosure answers the two closure skills; any other id is not offered.
func runClosure(ctx context.Context, d Deps, skill string, a args) (map[string]any, string, *problem) {
	switch skill {
	case skillGetAreaClosure:
		return getAreaClosure(ctx, d, a)
	case skillListAreaClosures:
		return listAreaClosures(ctx, d, a)
	default:
		return nil, "", problemUnknownSkill(skill)
	}
}

func getAreaClosure(ctx context.Context, d Deps, a args) (map[string]any, string, *problem) {
	if a.ClosureID == "" {
		return nil, "", problemInvalidArgument("closureId is required")
	}
	v, err := d.Reads.Closure(ctx, a.FleetID, a.ClosureID)
	if err != nil {
		return nil, "", problemFromUseCase(ctx, err)
	}
	return map[string]any{"closure": closureDTO(v)}, fmt.Sprintf("Closure %s of area %s is %s.", v.ClosureID, v.AreaID, v.Status), nil
}

func listAreaClosures(ctx context.Context, d Deps, a args) (map[string]any, string, *problem) {
	vs, err := d.Reads.Closures(ctx, a.FleetID)
	if err != nil {
		return nil, "", problemFromUseCase(ctx, err)
	}
	out := make([]map[string]any, 0, len(vs))
	for _, v := range vs {
		out = append(out, closureDTO(v))
	}
	return map[string]any{"closures": out}, fmt.Sprintf("%d area closures.", len(out)), nil
}

// closureDTO is the closure view: the times as RFC 3339 (clearedAt null when none), the robots inside as keys.
func closureDTO(v usecases.ClosureView) map[string]any {
	inside := make([]string, 0, len(v.RobotsInside))
	for _, id := range v.RobotsInside {
		inside = append(inside, id.Key())
	}
	return map[string]any{"closureId": v.ClosureID, "areaId": v.AreaID, "status": v.Status, "reason": v.Reason, "requestedAt": stamp(v.RequestedAt),
		"clearedAt": stamp(v.ClearedAt), "stalled": v.Stalled, "robotsInside": inside}
}
