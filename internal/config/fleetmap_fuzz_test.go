package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/config"
)

// FuzzLoadMap: any bytes in AMR_MAP_FILE either load into a map the fleet can drive or are refused
// with an error; never a panic. An accepted map has nodes, every node is reachable from every other
// (the map is connected, ADR 0002 / plan 06 D3), and every handoff point names a node that carries it.
func FuzzLoadMap(f *testing.F) {
	example, err := os.ReadFile(filepath.Join("..", "..", "config", "map.example.yaml"))
	if err != nil {
		f.Fatal(err)
	}
	for _, s := range [][]byte{example, nil, []byte("{}"), []byte("nodes: []"), []byte("[]"), []byte("fleetId: A\nmapId: M\nversion: v\nnodes:\n- {id: a, x: 0, y: 0, kind: PARKING}\n"),
		[]byte("fleetId: A\nmapId: M\nversion: v\nnodes:\n- {id: a, x: 0, y: 0, kind: PARKING}\n- {id: b, x: .nan, y: 0, kind: PARKING}\n"), []byte("a: &x [*x]"),
		[]byte("fleetId: A\nmapId: M\nversion: v\nnodes:\n- {id: a, x: 0, y: 0, kind: PARKING}\n- {id: b, x: 1, y: 0, kind: PARKING}\n")} {
		f.Add(s)
	}
	dir := f.TempDir()
	f.Fuzz(func(t *testing.T, raw []byte) {
		path := filepath.Join(dir, "map.yaml")
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		m, err := config.LoadMap(path)
		if err != nil {
			return
		}
		ids := m.NodeIDs()
		if len(ids) == 0 {
			t.Fatal("accepted a map without a node")
		}
		for _, id := range ids {
			if _, ok := m.Route(ids[0], id, nil); !ok {
				t.Fatalf("accepted a map where %s is not reachable from %s", id, ids[0])
			}
		}
		for _, h := range m.HandoffPoints() {
			if n, ok := m.NodeOfHandoff(h); !ok {
				t.Fatalf("handoff point %s has no node", h)
			} else if node, _ := m.Node(n); node.HandoffPoint != h {
				t.Fatalf("handoff point %s resolves to node %s which carries %q", h, n, node.HandoffPoint)
			}
		}
	})
}
