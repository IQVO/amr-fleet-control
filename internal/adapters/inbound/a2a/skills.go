package a2a

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
)

const (
	tracerName      = "github.com/IQVO/amr-fleet-control/internal/adapters/inbound/a2a"
	contentTypeJSON = "application/json"
)

type skillRequest struct {
	Skill     string          `json:"skill"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type args struct {
	FleetID      string `json:"fleetId"`
	LegID        string `json:"legId,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	SerialNumber string `json:"serialNumber,omitempty"`
	View         string `json:"view,omitempty"`
}

// closureArgs are the arguments of read_area_closures; ClosureID nil means "list them all".
type closureArgs struct {
	FleetID   string  `json:"fleetId"`
	ClosureID *string `json:"closureId,omitempty"`
}

// decodeArgs decodes the skill's own arguments strictly: unknown or case-folded keys are invalid-argument.
func decodeArgs(raw json.RawMessage, dst any) *problem {
	if err := decodeStrict(raw, dst); err != nil { // carry (plan 04 Task 21 lesson): EOF + exact keys
		return problemInvalidArgument(fmt.Sprintf("arguments: %v", err))
	}
	return nil
}

func answer(ctx context.Context, deps Deps, ec *a2asrv.ExecutorContext) a2a.Event {
	req, p := parse(ec)
	if p != nil {
		return reply(ec, envelope{Problem: p}, p.summary())
	}
	// carry (plan 04 Task 20/21 review lessons, MCP parity): one "a2a.skill <id>" span per run with the GenAI
	// operation and the authority every skill declares, named by a skill the card OFFERS or "unknown" (the
	// caller-chosen id is never recorded: no unbounded span names, no caller text in telemetry). A problem answer
	// records the problem's slug only and marks the span Error.
	label := spanSkill(req.Skill)
	ctx, span := otel.Tracer(tracerName).Start(ctx, "a2a.skill "+label, trace.WithAttributes(
		attribute.String("a2a.skill", label), attribute.String("gen_ai.operation.name", "execute_tool"),
		attribute.String("gen_ai.tool.name", label), attribute.String("warehouse.authority", authorityL1)))
	defer span.End()
	data, summary, p := run(ctx, deps, req)
	if p != nil {
		span.RecordError(errors.New(p.Code))
		span.SetStatus(codes.Error, p.Code)
		return reply(ec, envelope{Skill: req.Skill, Problem: p}, p.summary())
	}
	return reply(ec, envelope{Skill: req.Skill, Data: data}, summary)
}

func run(ctx context.Context, d Deps, req skillRequest) (map[string]any, string, *problem) {
	// deviation (Task 19 D2, brief bug): an id the card does not offer is unknown-skill BEFORE the arguments are
	// read; the brief checked fleetId first, so {"skill":"request_leg","arguments":{}} answered invalid-argument.
	if !offered(req.Skill) {
		return nil, "", problemUnknownSkill(req.Skill)
	}
	if req.Skill == skillFleetState {
		var a args
		if p := decodeArgs(req.Arguments, &a); p != nil {
			return nil, "", p
		}
		if a.FleetID == "" {
			return nil, "", problemInvalidArgument("fleetId is required")
		}
		return runFleetState(ctx, d, a)
	}
	var a closureArgs
	if p := decodeArgs(req.Arguments, &a); p != nil {
		return nil, "", p
	}
	if a.FleetID == "" {
		return nil, "", problemInvalidArgument("fleetId is required")
	}
	return runClosure(ctx, d, req.Skill, a)
}

// skillUnknown labels the span of a skill id the card does not offer.
const skillUnknown = "unknown"

// authorityL1 is the authority every skill declares (its card tag is authority:L1): a pure read.
const authorityL1 = "L1"

// spanSkill is id when the card offers it, else skillUnknown.
func spanSkill(id string) string {
	if offered(id) {
		return id
	}
	return skillUnknown
}

// offered reports whether the card lists skill id.
func offered(id string) bool {
	return id == skillFleetState || id == skillAreaClosures
}

func parse(ec *a2asrv.ExecutorContext) (skillRequest, *problem) {
	if ec.Message == nil || len(ec.Message.Parts) == 0 {
		return skillRequest{}, problemMalformed("the message carries no parts")
	}
	var raw []byte
	switch c := ec.Message.Parts[0].Content.(type) {
	case a2a.Data:
		raw, _ = json.Marshal(c.Value)
	case a2a.Text:
		raw = []byte(string(c))
	default:
		return skillRequest{}, problemMalformed("the first part is neither data nor text")
	}
	var req skillRequest
	if err := decodeStrict(raw, &req); err != nil { // carry (plan 04 Task 21 lesson): EOF + exact keys
		return skillRequest{}, problemMalformed(fmt.Sprintf("the skill request is not valid: %v", err))
	}
	if req.Skill == "" {
		return skillRequest{}, problemMalformed(`the skill request carries no "skill" field`)
	}
	return req, nil
}

// reply is the agent Message of one run, bound to the caller's contextId only. carry (plan 04 Task 21 review
// lesson): no taskId; NewMessageForTask stamps the id the SDK mints for every run, but a message-only agent creates
// no Task, so naming it would point a client at a task no store holds.
func reply(ec *a2asrv.ExecutorContext, env envelope, summary string) a2a.Event {
	msg := a2a.NewMessage(a2a.MessageRoleAgent, a2a.NewDataPart(env), a2a.NewTextPart(summary))
	msg.ContextID = ec.ContextID
	return msg
}

func stamp(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func legDTO(v usecases.LegView) map[string]any {
	out := map[string]any{"legId": v.LegID, "fleetId": v.FleetID, "containerId": v.ContainerID, "from": v.From, "to": v.To,
		"status": v.Status, "mapVersion": v.MapVersion, "acceptedAt": stamp(v.AcceptedAt), "reason": v.Reason, "robotError": v.RobotError}
	if !v.Robot.IsZero() {
		out["robot"] = v.Robot.Key()
	}
	return out
}

func robotDTO(v usecases.RobotView) map[string]any {
	out := map[string]any{"robot": v.ID.Key(), "connection": v.Connection, "state": v.State, "batteryPercent": v.Battery,
		"charging": v.Charging, "available": v.Available, "nodeId": v.Node, "missionId": v.MissionID, "errorTypes": v.ErrorTypes,
		"lastSeenAt": stamp(v.LastSeenAt)}
	if w := v.WaitingForArea; w != nil {
		out["waitingForArea"] = map[string]any{"areaId": w.AreaID, "nodeId": w.NodeID, "since": stamp(w.Since), "closureId": w.ClosureID,
			"closureStatus": w.ClosureStatus}
	}
	return out
}

func fleetDTO(v usecases.FleetView) map[string]any {
	robots := make([]map[string]any, 0, len(v.Robots))
	for _, r := range v.Robots {
		robots = append(robots, robotDTO(r))
	}
	areas := make([]map[string]any, 0, len(v.Areas))
	for _, a := range v.Areas {
		inside := make([]string, 0, len(a.RobotsInside))
		for _, id := range a.RobotsInside {
			inside = append(inside, id.Key())
		}
		area := map[string]any{"areaId": a.AreaID, "kind": a.Kind, "maxSpeed": a.MaxSpeed, "maxRobots": a.MaxRobots, "robotsInside": inside}
		if a.Closure != nil {
			area["closure"] = closureDTO(*a.Closure)
		}
		areas = append(areas, area)
	}
	c := v.Capacity
	return map[string]any{"fleetId": v.FleetID, "mapId": v.MapID, "mapVersion": v.MapVersion, "handoffPoints": v.HandoffPoints,
		"robots": robots, "areas": areas, "capacity": map[string]any{"robotsTotal": c.RobotsTotal, "robotsOnline": c.RobotsOnline,
			"robotsAvailable": c.RobotsAvailable, "robotsCharging": c.RobotsCharging, "robotsHeld": c.RobotsHeld,
			"legsQueued": c.LegsQueued, "legsActive": c.LegsActive}}
}
