package mcp_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	inboundmcp "github.com/IQVO/amr-fleet-control/internal/adapters/inbound/mcp"
	"github.com/IQVO/amr-fleet-control/internal/adapters/outbound/memory"
	"github.com/IQVO/amr-fleet-control/internal/application/fleetrow"
	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
	mapfile "github.com/IQVO/amr-fleet-control/internal/config"
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/mission"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// realReader is usecases.NewReader (the Reads cmd/mcp wires) over the memory repositories: the example
// map plus one traffic area DOCK over P1-P2, the fleet row of that map's version holding P1 for
// EMU/R1, the robot EMU/R1 at P1 and one QUEUED leg ST1 -> ASRS1-IN1 of container C1.
func realReader(t *testing.T, rows ...closure.State) inboundmcp.Reads {
	t.Helper()
	m := mapWithDock(t)
	store := memory.NewStore()
	r, _ := robot.New(robot.ID{Manufacturer: "EMU", SerialNumber: "R1"}, t0)
	r.ApplyReport(robot.Report{At: t0, LastNodeID: "P1", MapID: m.MapID(), Battery: 80}, "P1", t0)
	if err := memory.NewRobots(store).Save(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	leg, err := mission.NewLeg(mission.LegSpec{ID: "leg-1", MapVersion: m.Version(), ContainerID: "C1", From: "ST1", To: "ASRS1-IN1",
		PickupNode: "ST1", DropNode: "ASRS1-IN1", At: t0})
	if err != nil {
		t.Fatal(err)
	}
	if err := memory.NewMissions(store).Insert(context.Background(), leg); err != nil {
		t.Fatal(err)
	}
	closures := memory.NewClosures(store)
	for _, row := range rows {
		if err := closures.Save(context.Background(), row); err != nil {
			t.Fatal(err)
		}
	}
	fleets := memory.NewFleets(store)
	if err := fleets.Save(context.Background(), "AMR1", fleetrow.Record{MapVersion: m.Version(),
		Reservations: fleetmap.State{Nodes: map[string]string{"P1": "EMU/R1"}}}); err != nil {
		t.Fatal(err)
	}
	reads, err := usecases.NewReader(m, usecases.DefaultConfig(), memory.NewRobots(store), memory.NewMissions(store), fleets, closures, memory.NewClock(t0))
	if err != nil {
		t.Fatal(err)
	}
	return reads
}

// mapWithDock is config/map.example.yaml plus one traffic area DOCK over the parking nodes P1 and P2
// (robot-only, 0.5 m/s, at most 2 robots). The example file itself carries none, by the deploy-safety
// rule (ADR 0007, known limits), so the area is appended to a copy under a temp dir.
func mapWithDock(t *testing.T) *fleetmap.Map {
	t.Helper()
	src, err := os.ReadFile("../../../../config/map.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "map-with-dock.yaml")
	area := "\nareas:\n  - {id: DOCK, kind: ROBOT_ONLY, nodes: [P1, P2], maxSpeed: 0.5, maxRobots: 2}\n"
	if err := os.WriteFile(path, []byte(string(src)+area), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := mapfile.LoadMap(path)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// The tools over the real Reader: what is stored reads back (the areas included, from the map and the
// fleet row), and an unknown id on EVERY tool (the list tool included) is its not-found slug, never an
// empty answer.
func TestTheToolsReadThroughTheRealReader(t *testing.T) {
	s := sessionWith(t, realReader(t))
	o, isErr := call(t, s, "list_open_legs", map[string]any{"fleetId": "AMR1"})
	if legs, _ := o["legs"].([]any); isErr || len(legs) != 1 || legs[0].(map[string]any)["legId"] != "leg-1" ||
		legs[0].(map[string]any)["status"] != "QUEUED" {
		t.Fatalf("list_open_legs = %v", o)
	}
	f, isErr := call(t, s, "get_fleet", map[string]any{"fleetId": "AMR1"})
	if robots, _ := f["robots"].([]any); isErr || f["mapVersion"] != "2026-11-22.1" || len(robots) != 1 ||
		f["capacity"].(map[string]any)["legsQueued"] != 1.0 {
		t.Fatalf("get_fleet = %v", f)
	}
	assertTheDockArea(t, f["areas"])
	for _, c := range []struct {
		tool string
		args map[string]any
		slug string
	}{
		{"list_open_legs", map[string]any{"fleetId": "AMR9"}, "fleet-not-found"},
		{"get_fleet", map[string]any{"fleetId": ""}, "fleet-not-found"},
		{"get_leg", map[string]any{"fleetId": "AMR9", "legId": "leg-1"}, "fleet-not-found"},
		{"get_leg", map[string]any{"fleetId": "AMR1", "legId": "leg-9"}, "leg-not-found"},
		{"get_robot", map[string]any{"fleetId": "AMR9", "manufacturer": "EMU", "serialNumber": "R1"}, "fleet-not-found"},
		{"get_robot", map[string]any{"fleetId": "AMR1", "manufacturer": "EMU", "serialNumber": "R9"}, "robot-not-found"},
	} {
		if e, isErr := call(t, s, c.tool, c.args); !isErr || !strings.HasPrefix(e["error"].(string), c.slug+":") {
			t.Errorf("%s %v = %v, want %s", c.tool, c.args, e, c.slug)
		}
	}
}

// assertTheDockArea pins get_fleet's areas through the real reader: the map's one area DOCK, with
// EMU/R1 inside through the fleet row's reservation of P1.
func assertTheDockArea(t *testing.T, got any) {
	t.Helper()
	areas, _ := got.([]any)
	if len(areas) != 1 {
		t.Fatalf("areas = %v, want DOCK", got)
	}
	dock := areas[0].(map[string]any)
	if dock["areaId"] != "DOCK" || dock["kind"] != "ROBOT_ONLY" || dock["maxSpeed"] != 0.5 || dock["maxRobots"] != 2.0 ||
		!reflect.DeepEqual(dock["robotsInside"], []any{"EMU/R1"}) {
		t.Fatalf("DOCK = %v, want robot-only, 0.5 m/s, 2 robots, EMU/R1 inside", dock)
	}
}

// ruling P3-R13: fleet-not-found and robot-not-found are RETRYABLE (a map deploy, a robot's first report),
// so a description names each not-found slug its inputs can meet and never calls one final.
func TestToolDescriptionsNameTheirNotFoundSlugsWithoutFinality(t *testing.T) {
	tools, err := session(t).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"get_fleet":          {"fleet-not-found"},
		"list_open_legs":     {"fleet-not-found"},
		"get_leg":            {"fleet-not-found", "leg-not-found"},
		"get_robot":          {"fleet-not-found", "robot-not-found"},
		"get_area_closure":   {"fleet-not-found", "closure-not-found"},
		"list_area_closures": {"fleet-not-found"},
	}
	for _, tool := range tools.Tools {
		for _, slug := range want[tool.Name] {
			if !strings.Contains(tool.Description, slug) {
				t.Errorf("%s does not name %s: %q", tool.Name, slug, tool.Description)
			}
		}
		for _, word := range []string{"final", "permanent", "never exist", "do not retry"} {
			if strings.Contains(strings.ToLower(tool.Description), word) {
				t.Errorf("%s claims finality (%q): %q", tool.Name, word, tool.Description)
			}
		}
	}
}
