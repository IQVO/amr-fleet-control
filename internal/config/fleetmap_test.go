package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/config"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
)

func TestTheExampleMapLoads(t *testing.T) {
	m, err := config.LoadMap(filepath.Join("..", "..", "config", "map.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if m.FleetID() != "AMR1" || m.MapID() != "S1" || m.Version() != "2026-11-22.1" || len(m.NodeIDs()) != 21 {
		t.Fatalf("map = %s %s %s %d nodes", m.FleetID(), m.MapID(), m.Version(), len(m.NodeIDs()))
	}
	if n, ok := m.NodeOfHandoff("ASRS1-OUT1"); !ok || n != "ASRS1-OUT1" {
		t.Fatalf("port handoff = %q %v", n, ok)
	}
	if p, ok := m.Route("P1", "ST1", nil); !ok || p.Length != 8 {
		t.Fatalf("route = %+v %v", p, ok)
	}
	if n, _ := m.Node("CH1"); n.Kind != fleetmap.Charger {
		t.Fatalf("CH1 = %+v", n)
	}
}

// Task 1 (plan 06): a map file whose graph is an island is refused at load, wrapped with the
// file path (the loader's existing `map file %s: %w` convention).
func TestLoadMapRefusesADisconnectedMap(t *testing.T) {
	p := write(t, "fleetId: A\nmapId: S\nversion: \"1\"\nnodes:\n  - {id: A, x: 0, y: 0, kind: PARKING}\n  - {id: B, x: 3, y: 4, kind: STATION, handoffPoint: B1}\nedges: []\n")
	_, err := config.LoadMap(p)
	if err == nil || !errors.Is(err, fleetmap.ErrInvalidMap) || !strings.Contains(err.Error(), p) {
		t.Fatalf("LoadMap = %v, want ErrInvalidMap naming island node B with the path %s", err, p)
	}
	if err != nil && !strings.Contains(err.Error(), "node B is not reachable from A") {
		t.Fatalf("LoadMap = %v, want the unreachable pair in the error", err)
	}
}

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "map.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadMapRefusesUnknownFieldsBadYAMLAndInvalidMaps(t *testing.T) {
	if _, err := config.LoadMap(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("a missing file loaded")
	}
	if _, err := config.LoadMap(write(t, "fleetId: [")); err == nil {
		t.Fatal("bad YAML loaded")
	}
	if _, err := config.LoadMap(write(t, "fleetId: A\nmapId: S\nversion: \"1\"\ncolour: red\nnodes: [{id: P, x: 0, y: 0, kind: PARKING}]\n")); err == nil {
		t.Fatal("an unknown field was accepted")
	}
	if _, err := config.LoadMap(write(t, "fleetId: A\nmapId: S\nversion: \"1\"\nnodes: []\n")); err == nil {
		t.Fatal("an empty map loaded")
	}
	m, err := config.LoadMap(write(t, "fleetId: A\nmapId: S\nversion: \"1\"\nnodes:\n  - {id: P, x: 0, y: 0, kind: PARKING}\n  - {id: Q, x: 3, y: 4, kind: STATION, handoffPoint: Q1}\nedges:\n  - {id: P-Q, a: P, b: Q, maxSpeed: 1.2}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if e, _ := m.Edge("P-Q"); e.MaxSpeed != 1.2 {
		t.Fatalf("maxSpeed = %v", e.MaxSpeed)
	}
	if p, _ := m.Route("P", "Q", nil); p.Length != 5 {
		t.Fatalf("length = %v", p.Length)
	}
}

// ringMap is a four-node map file body whose `areas:` block the cases append.
const ringMap = `fleetId: A
mapId: S
version: "1"
nodes:
  - {id: P, x: 0, y: 0, kind: PARKING}
  - {id: Q, x: 3, y: 0, kind: STATION, handoffPoint: Q1}
  - {id: R, x: 3, y: 4, kind: WAYPOINT}
  - {id: S, x: 0, y: 4, kind: WAYPOINT}
edges:
  - {id: P-Q, a: P, b: Q}
  - {id: Q-R, a: Q, b: R}
  - {id: R-S, a: R, b: S}
  - {id: S-P, a: S, b: P}
`

// ADR 0007: the `areas:` block decodes into the map's areas with their kind and limits.
func TestLoadMapDecodesTheAreasBlock(t *testing.T) {
	m := mustLoadMap(t, ringMap+`areas:
  - id: RACK_FACE
    kind: ROBOT_ONLY
    nodes: [P, Q]
    edges: [P-Q]
    maxSpeed: 0.5
    maxRobots: 2
  - {id: DOCK, kind: SHARED, nodes: [R]}
`)
	got := m.Areas()
	if len(got) != 2 || got[0].ID != "DOCK" || got[1].ID != "RACK_FACE" {
		t.Fatalf("Areas = %+v, want DOCK then RACK_FACE", got)
	}
	a, ok := m.Area("RACK_FACE")
	if !ok || a.Kind != fleetmap.AreaRobotOnly || a.MaxSpeed != 0.5 || a.MaxRobots != 2 || !a.ContainsEdge("P-Q") {
		t.Fatalf("RACK_FACE = %+v %v", a, ok)
	}
	if a, ok := m.Area("DOCK"); !ok || a.Kind != fleetmap.AreaShared || a.MaxSpeed != 0 || a.MaxRobots != 0 {
		t.Fatalf("DOCK = %+v %v", a, ok)
	}
	if _, ok := m.Area("NOPE"); ok {
		t.Fatal("an unknown area was found")
	}
}

// ADR 0007 decision 4 through the file loader: the area's speed limit reaches its edges and no other, and
// AreaOfNode answers for a member, for a node outside every area and for an unknown node.
func TestLoadMapBakesTheAreaSpeedAndAnswersAreaOfNode(t *testing.T) {
	m := mustLoadMap(t, ringMap+`areas:
  - {id: RACK_FACE, kind: ROBOT_ONLY, nodes: [P, Q], edges: [P-Q], maxSpeed: 0.5, maxRobots: 2}
`)
	if a, ok := m.AreaOfNode("Q"); !ok || a.ID != "RACK_FACE" {
		t.Fatalf("AreaOfNode(Q) = %+v %v, want RACK_FACE", a, ok)
	}
	if _, ok := m.AreaOfNode("S"); ok {
		t.Fatal("S is in no area")
	}
	if _, ok := m.AreaOfNode("N9"); ok {
		t.Fatal("an unknown node resolved to an area")
	}
	if a, ok := m.AreaOfEdge("P-Q"); !ok || a.ID != "RACK_FACE" {
		t.Fatalf("AreaOfEdge(P-Q) = %+v %v, want RACK_FACE", a, ok)
	}
	if e, _ := m.Edge("P-Q"); e.MaxSpeed != 0.5 {
		t.Fatalf("P-Q maxSpeed = %v, want the area's 0.5", e.MaxSpeed)
	}
	for _, id := range []string{"Q-R", "R-S", "S-P"} {
		if e, _ := m.Edge(id); e.MaxSpeed != 0 {
			t.Fatalf("%s maxSpeed = %v, want 0: the edge is outside every area", id, e.MaxSpeed)
		}
	}
}

func mustLoadMap(t *testing.T, body string) *fleetmap.Map {
	t.Helper()
	m, err := config.LoadMap(write(t, body))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// ADR 0007: an unknown key inside an area is refused like any other unknown key, a maxRobots with a
// fractional part is refused by the decoder, and the domain refusals arrive wrapped with ErrInvalidMap
// and the file path.
func TestLoadMapRefusesBadAreas(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		want       string
		invalidMap bool
	}{
		{"unknown key inside an area", "  - {id: A, kind: SHARED, nodes: [P], colour: red}\n", "colour", false},
		{"fractional maxRobots", "  - {id: A, kind: SHARED, nodes: [P], maxRobots: 2.5}\n", "maxRobots", false},
		{"maxRobots is not a number", "  - {id: A, kind: SHARED, nodes: [P], maxRobots: two}\n", "maxRobots", false},
		{"negative maxRobots", "  - {id: A, kind: SHARED, nodes: [P], maxRobots: -1}\n", "area A has a negative maxRobots", true},
		{"unknown kind", "  - {id: A, kind: PEDESTRIAN, nodes: [P]}\n", `area A has kind "PEDESTRIAN"`, true},
		{"lowercase id", "  - {id: a, kind: SHARED, nodes: [P]}\n", `area id "a" must match [A-Z0-9_]+`, true},
		{"node in two areas", "  - {id: A, kind: SHARED, nodes: [P]}\n  - {id: B, kind: ROBOT_ONLY, nodes: [P]}\n", "node P is in areas A and B", true},
		{"infinite maxSpeed", "  - {id: A, kind: SHARED, nodes: [P], maxSpeed: .inf}\n", "area A has a non-finite maxSpeed", true},
		{"edge leaving the area", "  - {id: A, kind: SHARED, nodes: [P], edges: [P-Q]}\n", "edge P-Q of area A ends at node Q outside the area", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := write(t, ringMap+"areas:\n"+c.body)
			_, err := config.LoadMap(p)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("LoadMap = %v, want an error containing %q", err, c.want)
			}
			if errors.Is(err, fleetmap.ErrInvalidMap) != c.invalidMap {
				t.Fatalf("LoadMap = %v, want errors.Is(ErrInvalidMap) = %v", err, c.invalidMap)
			}
			if c.invalidMap && !strings.Contains(err.Error(), p) {
				t.Fatalf("LoadMap = %v, want the file path %s", err, p)
			}
		})
	}
}

// A map file with no areas block (every map before ADR 0007) still loads and answers no area.
func TestLoadMapWithoutAreasAnswersNoArea(t *testing.T) {
	m, err := config.LoadMap(write(t, ringMap))
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Areas(); len(got) != 0 {
		t.Fatalf("Areas = %+v, want none", got)
	}
	if _, ok := m.AreaOfNode("P"); ok {
		t.Fatal("P is in an area")
	}
	if e, _ := m.Edge("P-Q"); e.MaxSpeed != 0 {
		t.Fatalf("P-Q maxSpeed = %v, want 0", e.MaxSpeed)
	}
}
