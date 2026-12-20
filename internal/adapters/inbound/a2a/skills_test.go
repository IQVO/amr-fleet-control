package a2a_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdk "github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

	inbounda2a "github.com/IQVO/amr-fleet-control/internal/adapters/inbound/a2a"
	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

var t0 = time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)

type reads struct{}

func (reads) Fleet(_ context.Context, id string) (usecases.FleetView, error) {
	if id != "AMR1" {
		return usecases.FleetView{}, usecases.ErrFleetNotFound
	}
	speed, robots := 0.5, 2
	return usecases.FleetView{FleetID: "AMR1", MapID: "S1", MapVersion: "v1", HandoffPoints: []string{"ST1"},
		Areas: []usecases.AreaView{{AreaID: "AISLE", Kind: "SHARED", RobotsInside: []robot.ID{}},
			{AreaID: "DOCK", Kind: "ROBOT_ONLY", MaxSpeed: &speed, MaxRobots: &robots, RobotsInside: []robot.ID{{Manufacturer: "EMU", SerialNumber: "R1"}},
				Closure: func() *usecases.ClosureView { c := dockClosure(); return &c }()}}}, nil
}

func (reads) Leg(_ context.Context, _, id string) (usecases.LegView, error) {
	if id != "leg-1" {
		return usecases.LegView{}, usecases.ErrLegNotFound
	}
	return usecases.LegView{LegID: "leg-1", FleetID: "AMR1", ContainerID: "C1", From: "ST1", To: "ST2", Status: "ASSIGNED",
		Robot: robot.ID{Manufacturer: "EMU", SerialNumber: "R1"}, MapVersion: "v1", AcceptedAt: t0, AssignedAt: t0}, nil
}

func (reads) OpenLegs(context.Context, string) ([]usecases.LegView, error) {
	return nil, nil
}

func (reads) Robot(_ context.Context, _ string, id robot.ID) (usecases.RobotView, error) {
	if id.SerialNumber == "R1" {
		return usecases.RobotView{ID: id, State: "IDLE", Connection: "ONLINE", LastSeenAt: t0,
			WaitingForArea: &usecases.WaitingView{AreaID: "DOCK", NodeID: "P1", Since: t0.Add(time.Second), ClosureID: "cl-1", ClosureStatus: "CLEARING"}}, nil
	}
	return usecases.RobotView{}, usecases.ErrRobotNotFound
}

func (reads) Closure(_ context.Context, fleetID, closureID string) (usecases.ClosureView, error) {
	if fleetID != "AMR1" {
		return usecases.ClosureView{}, usecases.ErrFleetNotFound
	}
	if closureID != "cl-1" {
		return usecases.ClosureView{}, usecases.ErrClosureNotFound
	}
	return dockClosure(), nil
}

func (reads) Closures(_ context.Context, fleetID string) ([]usecases.ClosureView, error) {
	if fleetID != "AMR1" {
		return nil, usecases.ErrFleetNotFound
	}
	return []usecases.ClosureView{dockClosure()}, nil
}

func dockClosure() usecases.ClosureView {
	return usecases.ClosureView{ClosureID: "cl-1", AreaID: "DOCK", Status: "CLEARING", Reason: "maintenance", RequestedAt: t0, Stalled: true,
		RobotsInside: []robot.ID{{Manufacturer: "EMU", SerialNumber: "R1"}}}
}

func ask(t *testing.T, payload string) map[string]any {
	t.Helper()
	exec := inbounda2a.NewExecutor(inbounda2a.Deps{Reads: reads{}})
	var raw any
	_ = json.Unmarshal([]byte(payload), &raw)
	msg := sdk.NewMessage(sdk.MessageRoleUser, sdk.NewDataPart(raw))
	ec := &a2asrv.ExecutorContext{Message: msg}
	var out map[string]any
	for ev, err := range exec.Execute(context.Background(), ec) {
		if err != nil {
			t.Fatal(err)
		}
		m := ev.(*sdk.Message)
		b, _ := json.Marshal(m.Parts[0].Content.(sdk.Data).Value)
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func TestSkillsAnswerInTheEnvelope(t *testing.T) {
	got := ask(t, `{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1","view":"leg","legId":"leg-1"}}`)
	leg := got["data"].(map[string]any)["leg"].(map[string]any)
	if got["skill"] != "read_fleet_state" || leg["status"] != "ASSIGNED" || leg["robot"] != "EMU/R1" {
		t.Fatalf("view leg = %v", got)
	}
	f := ask(t, `{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1","view":"fleet"}}`)
	fleet := f["data"].(map[string]any)["fleet"].(map[string]any)
	if fleet["mapVersion"] != "v1" {
		t.Fatalf("view fleet = %v", f)
	}
	checkFleetAreas(t, fleet["areas"].([]any))
	for payload, want := range map[string]string{
		`{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1","view":"leg","legId":"nope"}}`:                             "not-found",
		`{"skill":"read_fleet_state","arguments":{"fleetId":"AMR9","view":"fleet"}}`:                                          "not-found",
		`{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1","view":"robot","manufacturer":"EMU","serialNumber":"R9"}}`: "not-found",
		`{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1","view":"robot"}}`:                                          "invalid-argument",
		`{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1","view":"leg","legId":"leg-1","x":1}}`:                      "invalid-argument",
		`{"skill":"request_leg","arguments":{}}`:                                                                              "unknown-skill",
		`{"arguments":{}}`:                                                                                                    "malformed-skill-request",
	} {
		p, ok := ask(t, payload)["problem"].(map[string]any)
		if !ok || p["type"] != want {
			t.Errorf("%s = %v, want %s", payload, p, want)
		}
	}
}

// checkFleetAreas pins the fleet-view areas: by id, with their kind, their limits (null when none)
// and the robots inside each as keys.
func checkFleetAreas(t *testing.T, areas []any) {
	t.Helper()
	if len(areas) != 2 {
		t.Fatalf("areas = %v", areas)
	}
	aisle, dock := areas[0].(map[string]any), areas[1].(map[string]any)
	if aisle["areaId"] != "AISLE" || aisle["kind"] != "SHARED" || aisle["maxSpeed"] != nil || aisle["maxRobots"] != nil || len(aisle["robotsInside"].([]any)) != 0 {
		t.Fatalf("AISLE = %v", aisle)
	}
	inside := dock["robotsInside"].([]any)
	if dock["areaId"] != "DOCK" || dock["kind"] != "ROBOT_ONLY" || dock["maxSpeed"] != 0.5 || dock["maxRobots"] != 2.0 || len(inside) != 1 || inside[0] != "EMU/R1" {
		t.Fatalf("DOCK = %v", dock)
	}
}

func TestTheCardIsReadOnlyAtL1(t *testing.T) {
	card := inbounda2a.Card(inbounda2a.Config{AgentURL: "http://amr-fleet-control-a2a:8093/a2a", Version: "0.1.0"})
	if card.Name != "amr-fleet-control" || card.Capabilities.Streaming || len(card.SupportedInterfaces) != 1 ||
		card.SupportedInterfaces[0].URL != "http://amr-fleet-control-a2a:8093/a2a" {
		t.Fatalf("card = %+v", card)
	}
	ids := map[string]bool{}
	for _, s := range card.Skills {
		ids[s.ID] = true
		if !strings.Contains(strings.Join(s.Tags, ","), "authority:L1") || len(s.Examples) == 0 {
			t.Errorf("skill %s = %+v", s.ID, s)
		}
	}
	// fleet rule: at most two goal-shaped skills per context (ADR 0009), never one per endpoint.
	if len(card.Skills) != 2 || len(ids) != 2 || !ids["read_fleet_state"] || !ids["read_area_closures"] {
		t.Fatalf("skills = %v", ids)
	}
}

// carry (Task 19 review): the card declares no security (fleet rule: no auth on REST, MCP or A2A) and carries the
// configured version, never a constant. Mutants m_security (SecurityRequirements added) and m_version_ignored
// survived every unit test before this pin.
func TestTheCardDeclaresNoSecurityAndTheConfiguredVersion(t *testing.T) {
	for _, v := range []string{"0.1.0", "dev"} {
		card := inbounda2a.Card(inbounda2a.Config{AgentURL: "http://amr-fleet-control-a2a:8093/a2a", Version: v})
		if card.SecuritySchemes != nil || card.SecurityRequirements != nil {
			t.Errorf("card security = %+v / %+v, want none", card.SecuritySchemes, card.SecurityRequirements)
		}
		if card.Version != v {
			t.Errorf("card.Version = %q, want the configured %q", card.Version, v)
		}
		for _, s := range card.Skills {
			if s.SecurityRequirements != nil {
				t.Errorf("skill %s security = %+v, want none", s.ID, s.SecurityRequirements)
			}
		}
	}
}
