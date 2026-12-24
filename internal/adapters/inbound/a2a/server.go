// Package a2a is amr-fleet-control's read-only A2A agent (agentic standard; ADR 0006): two L1
// skills (ADR 0009; six before it) over the same queries as the REST and MCP adapters. Domain problems travel inside the
// message envelope, never as JSON-RPC errors.
package a2a

import (
	"context"
	"iter"
	"net/http"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// Config is the card's identity.
type Config struct{ AgentURL, Version string }

// Reads is the read side the skills need.
type Reads interface {
	Fleet(ctx context.Context, fleetID string) (usecases.FleetView, error)
	Leg(ctx context.Context, fleetID, legID string) (usecases.LegView, error)
	OpenLegs(ctx context.Context, fleetID string) ([]usecases.LegView, error)
	Robot(ctx context.Context, fleetID string, id robot.ID) (usecases.RobotView, error)
	Closure(ctx context.Context, fleetID, closureID string) (usecases.ClosureView, error)
	Closures(ctx context.Context, fleetID string) ([]usecases.ClosureView, error)
}

// Deps are the adapter's dependencies.
type Deps struct{ Reads Reads }

// Card is the Agent Card served at a2asrv.WellKnownAgentCardPath.
func Card(cfg Config) *a2a.AgentCard {
	return &a2a.AgentCard{
		Name: "amr-fleet-control",
		Description: "AMR Fleet Control agent of the warehouse WCS tier (read-only): the VDA 5050 master control of the " +
			"autonomous mobile robots. It answers where a leg stands, what the robots are doing and how much capacity the " +
			"fleet has. It never changes data: legs are requested and cancelled by material-flow-control over REST.",
		Version:             cfg.Version,
		Provider:            &a2a.AgentProvider{Org: "IQVO", URL: "https://github.com/IQVO/amr-fleet-control"},
		SupportedInterfaces: []*a2a.AgentInterface{a2a.NewAgentInterface(cfg.AgentURL, a2a.TransportProtocolJSONRPC)},
		DefaultInputModes:   []string{contentTypeJSON, "text/plain"},
		DefaultOutputModes:  []string{contentTypeJSON, "text/plain"},
		Capabilities:        a2a.AgentCapabilities{Streaming: false},
		// Every skill is a literal with a literal Tags list: the scaffold's mcp_authority fitness test reads
		// the authority tag statically.
		// carry (P3-R13): each description names its not-found slugs; none calls an unknown id final.
		Skills: []a2a.AgentSkill{
			{
				ID: skillFleetState, Name: "Read the fleet state",
				Description: "The fleet's current state, one view per call. Arguments: fleetId and view (both required; view is one of fleet, robot, leg, open_legs). " +
					"view=fleet: the map version, handoff points, every robot's PackML state, battery and errors, the traffic areas with their kind, limits, the robots inside them and, while an area is closing or closed, its closure, a robot waiting at a closed area (waitingForArea), and the capacity counts. " +
					"view=robot (also manufacturer, serialNumber): one robot's connection, PackML state, battery, charging, availability, node, mission, errors and, while it waits at a closed area, waitingForArea. " +
					"view=leg (also legId): one leg's container, from and to handoff points, status, robot, and once failed the reason and the robot's errorType. " +
					"view=open_legs: the QUEUED, ASSIGNED, PICKED_UP and CANCEL_REQUESTED legs in acceptance order. " +
					"A missing or unknown view, a missing per-view argument or an extra argument answers an invalid-argument problem. Answers a fleet-not-found problem for a fleet the map does not name (never an empty list), a leg-not-found problem for an unknown leg and a robot-not-found problem for a robot not seen yet (a robot appears on its first report, so a later read may find it). Persists nothing.",
				Tags:       []string{"amr-fleet-control", "fleet", "robot", "leg", "capacity", "read", "authority:L1"},
				InputModes: []string{contentTypeJSON},
				Examples: []string{`{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1","view":"fleet"}}`,
					`{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1","view":"open_legs"}}`,
					`{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1","view":"leg","legId":"leg-0f3a91"}}`,
					`{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1","view":"robot","manufacturer":"EMU","serialNumber":"R1"}}`},
			},
			{
				ID: skillAreaClosures, Name: "Read the area closures",
				Description: "The fleet's area closures. Arguments: fleetId (required), closureId (optional). With closureId: that one closure by the id its caller named, with its area, status (CLEARING, CLOSED or OPEN), reason, when it was requested and cleared, whether the clearance stalled and the robots inside. Without it: every closure of the fleet in area id order, the OPEN ones too, each the same shape. Answers a fleet-not-found problem for an unknown fleet (never an empty list) and a closure-not-found problem for an unknown closure. Persists nothing.",
				Tags:        []string{"amr-fleet-control", "area", "closure", "read", "authority:L1"},
				InputModes:  []string{contentTypeJSON},
				Examples: []string{`{"skill":"read_area_closures","arguments":{"fleetId":"AMR1"}}`,
					`{"skill":"read_area_closures","arguments":{"fleetId":"AMR1","closureId":"cl-maintenance-1"}}`},
			},
		},
	}
}

// NewExecutor answers every message with exactly one agent message.
func NewExecutor(deps Deps) a2asrv.AgentExecutor {
	return a2asrv.AgentExecutorFunc(func(ctx context.Context, ec *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
		return func(yield func(a2a.Event, error) bool) {
			yield(answer(ctx, deps, ec), nil)
		}
	})
}

// Handler serves JSON-RPC.
func Handler(executor a2asrv.AgentExecutor) http.Handler {
	return a2asrv.NewJSONRPCHandler(a2asrv.NewHandler(executor))
}
