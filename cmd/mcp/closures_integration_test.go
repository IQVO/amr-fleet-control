//go:build integration

package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/IQVO/amr-fleet-control/internal/adapters/outbound/postgres"
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/testing/pgtest"
)

// seedClosures writes two closure rows through the write repository on a writer pool (the MCP binary has no write
// seam): DOCK CLEARING under cl-dock, AISLE reopened under cl-aisle.
func seedClosures(t *testing.T, url string) {
	t.Helper()
	ctx := context.Background()
	pool, err := postgres.NewPool(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	repo := postgres.NewClosures(pool)
	rows := []closure.State{
		{FleetID: "AMR1", AreaID: "DOCK", ClosureID: "cl-dock", Status: closure.StatusClearing, Reason: "maintenance", MapVersion: "2026-11-20.1",
			HandoffPointIDs: []string{}, RequestedAt: seedAt, ClearingSince: seedAt},
		{FleetID: "AMR1", AreaID: "AISLE", ClosureID: "cl-aisle", Status: closure.StatusOpen, Reason: "sweeping", MapVersion: "2026-11-20.1",
			HandoffPointIDs: []string{}, RequestedAt: seedAt, ClearedAt: seedAt.Add(time.Minute), ReopenedAt: seedAt.Add(2 * time.Minute)},
	}
	for _, s := range rows {
		if err := repo.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
}

// The REAL composition root over two closure rows: the tools answer exactly what the rows say through the List-only
// reader of the read-only pool, and the binary still writes nothing.
func TestTheMCPBinaryReadsTheClosureRowsAndWritesNothing(t *testing.T) {
	url := pgtest.URL(t)
	seed(t, url)
	seedClosures(t, url)
	before := fingerprints(t, url)
	if v := before["area_closures"]; v == "" || v[:2] != "2:" {
		t.Fatalf("the seed left area_closures = %q, want two rows", v)
	}
	path := filepath.Join(t.TempDir(), "areas-map.yaml")
	if err := os.WriteFile(path, []byte(areasMap), 0o644); err != nil {
		t.Fatal(err)
	}
	addr := freeAddr(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, io.Discard, env(map[string]string{"MCP_ADDR": addr, "DATABASE_URL": url, "AMR_MAP_FILE": path}))
	}()
	waitHealthy(t, "http://"+addr)
	s, err := sdk.NewClient(&sdk.Implementation{Name: "it", Version: "0"}, nil).
		Connect(context.Background(), &sdk.StreamableClientTransport{Endpoint: "http://" + addr + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	assertTheClosureReads(t, s)
	if after := fingerprints(t, url); !maps(before, after) {
		t.Fatalf("the MCP binary changed the database:\nbefore %v\nafter  %v", before, after)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run after SIGTERM-equivalent = %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("run did not return within 15 s of the context ending")
	}
}

func assertTheClosureReads(t *testing.T, s *sdk.ClientSession) {
	t.Helper()
	const t0, t1 = "2026-11-20T08:00:00Z", "2026-11-20T08:01:00Z"
	aisle := map[string]any{"closureId": "cl-aisle", "areaId": "AISLE", "status": "OPEN", "reason": "sweeping", "requestedAt": t0, "clearedAt": t1,
		"stalled": false, "robotsInside": []any{}}
	dock := map[string]any{"closureId": "cl-dock", "areaId": "DOCK", "status": "CLEARING", "reason": "maintenance", "requestedAt": t0, "clearedAt": nil,
		"stalled": false, "robotsInside": []any{"EMU/R1"}}
	if got, isErr := callTool(t, s, "list_area_closures", `{"fleetId":"AMR1"}`); isErr || !reflect.DeepEqual(got, map[string]any{"closures": []any{aisle, dock}}) {
		t.Fatalf("list_area_closures = %v", got)
	}
	if got, isErr := callTool(t, s, "get_area_closure", `{"fleetId":"AMR1","closureId":"cl-dock"}`); isErr || !reflect.DeepEqual(got, dock) {
		t.Fatalf("get_area_closure cl-dock = %v", got)
	}
	if got, isErr := callTool(t, s, "get_area_closure", `{"fleetId":"AMR1","closureId":"cl-aisle"}`); isErr || !reflect.DeepEqual(got, aisle) {
		t.Fatalf("get_area_closure cl-aisle = %v", got)
	}
	if e, isErr := callTool(t, s, "get_area_closure", `{"fleetId":"AMR1","closureId":"nope"}`); !isErr || e["error"] != "closure-not-found: closure not found: nope" {
		t.Fatalf("an unknown closure = %v", e)
	}
	f, _ := callTool(t, s, "get_fleet", `{"fleetId":"AMR1"}`)
	areas := f["areas"].([]any)
	if _, has := areas[0].(map[string]any)["closure"]; has {
		t.Fatalf("AISLE is open and carries no closure: %v", areas[0])
	}
	if got := areas[1].(map[string]any)["closure"]; !reflect.DeepEqual(got, dock) {
		t.Fatalf("DOCK closure = %v, want %v", got, dock)
	}
}
