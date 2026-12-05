package mcp

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
)

type closureInput struct {
	FleetID   string `json:"fleetId" jsonschema:"the fleet id, e.g. AMR1"`
	ClosureID string `json:"closureId" jsonschema:"the closure id the caller named when it closed the area, e.g. cl-maintenance-1"`
}

// registerClosureTools declares the two closure reads as literals, like the other tools (the authority sensor reads
// the Annotations and the Meta statically).
func (d Deps) registerClosureTools(server *mcp.Server) {
	closedWorld := false
	addTool(server, &mcp.Tool{Name: "get_area_closure", Meta: authorityMeta(authorityL1),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closedWorld},
		Description: "Read one area closure by the id its caller named: its area, status (CLEARING: closing with a robot possibly " +
			"inside, CLOSED: nobody inside and no robot enters, OPEN: reopened), reason, when it was requested and cleared, " +
			"whether the clearance stalled (a robot still inside after the timeout) and the robots inside. Read-only; an " +
			"unknown fleet fails with fleet-not-found, an unknown closure with closure-not-found."}, d.getAreaClosure)
	addTool(server, &mcp.Tool{Name: "list_area_closures", Meta: authorityMeta(authorityL1),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closedWorld},
		Description: "List every area closure of the fleet in area id order, each the same shape as get_area_closure; an OPEN closure " +
			"is the history of a reopened area. Read-only; an unknown fleet fails with fleet-not-found (never an empty list)."}, d.listAreaClosures)
}

func (d Deps) getAreaClosure(ctx context.Context, in closureInput) (any, error) {
	if in.ClosureID == "" {
		return nil, toolError("validation-failed", "closureId is required")
	}
	v, err := d.Reads.Closure(ctx, in.FleetID, in.ClosureID)
	if err != nil {
		return nil, mapError(ctx, err)
	}
	return closurePayload(v), nil
}

func (d Deps) listAreaClosures(ctx context.Context, in fleetInput) (any, error) {
	vs, err := d.Reads.Closures(ctx, in.FleetID)
	if err != nil {
		return nil, mapError(ctx, err)
	}
	out := make([]map[string]any, 0, len(vs))
	for _, v := range vs {
		out = append(out, closurePayload(v))
	}
	return map[string]any{"closures": out}, nil
}

// closurePayload is the closure view: the times as RFC 3339 (clearedAt null when none), the robots inside as keys.
func closurePayload(v usecases.ClosureView) map[string]any {
	inside := make([]string, 0, len(v.RobotsInside))
	for _, id := range v.RobotsInside {
		inside = append(inside, id.Key())
	}
	return map[string]any{"closureId": v.ClosureID, "areaId": v.AreaID, "status": v.Status, "reason": v.Reason, "requestedAt": stamp(v.RequestedAt),
		"clearedAt": stamp(v.ClearedAt), "stalled": v.Stalled, "robotsInside": inside}
}
