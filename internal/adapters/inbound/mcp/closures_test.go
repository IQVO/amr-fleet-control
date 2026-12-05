package mcp_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

const (
	stampT0 = "2026-11-20T08:00:00Z"
	stampT1 = "2026-11-20T08:01:00Z"
)

func wantClosures() []any {
	return []any{
		map[string]any{"closureId": "cl-1", "areaId": "A1", "status": "CLEARING", "reason": "maintenance", "requestedAt": stampT0, "clearedAt": nil,
			"stalled": true, "robotsInside": []any{"EMU/R1"}},
		map[string]any{"closureId": "cl-2", "areaId": "A2", "status": "CLOSED", "reason": "floor work", "requestedAt": stampT0, "clearedAt": stampT1,
			"stalled": false, "robotsInside": []any{}},
	}
}

func TestGetAreaClosureAnswersEachOfTwoClosuresInFull(t *testing.T) {
	s := session(t)
	for i, id := range []string{"cl-1", "cl-2"} {
		got, isErr := call(t, s, "get_area_closure", map[string]any{"fleetId": "AMR1", "closureId": id})
		if isErr || !reflect.DeepEqual(got, wantClosures()[i]) {
			t.Errorf("get_area_closure %s = %v, want %v", id, got, wantClosures()[i])
		}
	}
}

func TestListAreaClosuresAnswersBothClosuresAndAnEmptyListWhenThereAreNone(t *testing.T) {
	got, isErr := call(t, session(t), "list_area_closures", map[string]any{"fleetId": "AMR1"})
	if isErr || !reflect.DeepEqual(got, map[string]any{"closures": wantClosures()}) {
		t.Fatalf("list_area_closures = %v", got)
	}
	got, isErr = call(t, sessionWith(t, noClosureReads{}), "list_area_closures", map[string]any{"fleetId": "AMR1"})
	if closures, ok := got["closures"].([]any); isErr || !ok || closures == nil || len(closures) != 0 {
		t.Fatalf("no closure = %v, want closures: []", got)
	}
}

// Unknown fleet, unknown closure and an empty id are each their own slug; the tools read through the one closure
// read and the list read, and write nothing.
func TestTheClosureToolsRefuseWithTheirSlugs(t *testing.T) {
	s := session(t)
	for _, c := range []struct {
		tool, slug, text string
		args             map[string]any
	}{
		{"get_area_closure", "fleet-not-found", "fleet-not-found: fleet not found", map[string]any{"fleetId": "AMR9", "closureId": "cl-1"}},
		{"get_area_closure", "closure-not-found", "closure-not-found: closure not found", map[string]any{"fleetId": "AMR1", "closureId": "cl-9"}},
		{"get_area_closure", "validation-failed", "validation-failed: closureId is required", map[string]any{"fleetId": "AMR1", "closureId": ""}},
		{"list_area_closures", "fleet-not-found", "fleet-not-found: fleet not found", map[string]any{"fleetId": "AMR9"}},
	} {
		e, isErr := call(t, s, c.tool, c.args)
		if !isErr || e["error"] != c.text {
			t.Errorf("%s %v = %v, want %q", c.tool, c.args, e, c.text)
		}
	}
}

// An argument the tool does not declare is refused before the tool runs.
func TestTheClosureToolsRefuseAnUnknownArgument(t *testing.T) {
	s := session(t)
	for tool, args := range map[string]map[string]any{
		"get_area_closure":   {"fleetId": "AMR1", "closureId": "cl-1", "areaId": "A1"},
		"list_area_closures": {"fleetId": "AMR1", "closureId": "cl-1"},
	} {
		res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: tool, Arguments: args})
		if err == nil && !res.IsError {
			t.Errorf("%s with %v answered %+v", tool, args, res)
		}
	}
}

// noClosureReads is the fixture without closures: no row, an area without a closure, a robot waiting for nothing.
type noClosureReads struct{ fakeReads }

func (noClosureReads) Closures(context.Context, string) ([]usecases.ClosureView, error) {
	return []usecases.ClosureView{}, nil
}

func (n noClosureReads) Fleet(ctx context.Context, fleetID string) (usecases.FleetView, error) {
	f, err := n.fakeReads.Fleet(ctx, fleetID)
	for i := range f.Areas {
		f.Areas[i].Closure = nil
	}
	for i := range f.Robots {
		f.Robots[i].WaitingForArea = nil
	}
	return f, err
}

func (n noClosureReads) Robot(ctx context.Context, fleetID string, id robot.ID) (usecases.RobotView, error) {
	r, err := n.fakeReads.Robot(ctx, fleetID, id)
	r.WaitingForArea = nil
	return r, err
}

func TestGetFleetShowsTheClosureOfAnAreaAndTheRobotWaitingAtIt(t *testing.T) {
	f, _ := call(t, session(t), "get_fleet", map[string]any{"fleetId": "AMR1"})
	areas := f["areas"].([]any)
	if _, has := areas[0].(map[string]any)["closure"]; has {
		t.Errorf("AISLE has no closure: %v", areas[0])
	}
	wantClosure := map[string]any{"closureId": "cl-1", "areaId": "DOCK", "status": "CLEARING", "reason": "maintenance", "requestedAt": stampT0, "clearedAt": nil,
		"stalled": true, "robotsInside": []any{"EMU/R1"}}
	if got := areas[1].(map[string]any)["closure"]; !reflect.DeepEqual(got, wantClosure) {
		t.Errorf("DOCK closure = %v, want %v", got, wantClosure)
	}
	wantWait := map[string]any{"areaId": "DOCK", "nodeId": "P1", "since": "2026-11-20T08:00:01Z", "closureId": "cl-1", "closureStatus": "CLEARING"}
	robots := f["robots"].([]any)
	if got := robots[0].(map[string]any)["waitingForArea"]; !reflect.DeepEqual(got, wantWait) {
		t.Errorf("R1 waitingForArea = %v, want %v", got, wantWait)
	}
	if _, has := robots[1].(map[string]any)["waitingForArea"]; has {
		t.Errorf("R2 waits for nothing: %v", robots[1])
	}
}

func TestGetRobotShowsTheAreaTheRobotWaitsFor(t *testing.T) {
	args := map[string]any{"fleetId": "AMR1", "manufacturer": "EMU", "serialNumber": "R1"}
	r, _ := call(t, session(t), "get_robot", args)
	wantWait := map[string]any{"areaId": "DOCK", "nodeId": "P1", "since": "2026-11-20T08:00:01Z", "closureId": "cl-1", "closureStatus": "CLEARING"}
	if got := r["waitingForArea"]; !reflect.DeepEqual(got, wantWait) {
		t.Errorf("waitingForArea = %v, want %v", got, wantWait)
	}
	quiet, _ := call(t, sessionWith(t, noClosureReads{}), "get_robot", args)
	if _, has := quiet["waitingForArea"]; has {
		t.Errorf("a robot waiting for nothing = %v", quiet)
	}
	f, _ := call(t, sessionWith(t, noClosureReads{}), "get_fleet", map[string]any{"fleetId": "AMR1"})
	for _, a := range f["areas"].([]any) {
		if _, has := a.(map[string]any)["closure"]; has {
			t.Errorf("an area without a closure = %v", a)
		}
	}
	for _, r := range f["robots"].([]any) {
		if _, has := r.(map[string]any)["waitingForArea"]; has {
			t.Errorf("a robot waiting for nothing = %v", r)
		}
	}
}

func TestTheServerInstructionsAndDescriptionsNameTheClosureReads(t *testing.T) {
	tools, err := session(t).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == "get_fleet" && (!strings.Contains(tool.Description, "closure") || !strings.Contains(tool.Description, "waitingForArea")) {
			t.Errorf("get_fleet does not name closure and waitingForArea: %q", tool.Description)
		}
	}
}

// Through the real reader: the DOCK area is CLEARING with R1 inside (it holds P1), a row of an area the map dropped is
// listed with nobody inside, and every read says what the rows say.
func TestTheClosureToolsReadThroughTheRealReader(t *testing.T) {
	dock := closure.State{FleetID: "AMR1", AreaID: "DOCK", ClosureID: "cl-dock", Status: closure.StatusClearing, Reason: "maintenance", MapVersion: "2026-11-22.1",
		HandoffPointIDs: []string{}, RequestedAt: t0, ClearingSince: t0}
	gone := closure.State{FleetID: "AMR1", AreaID: "ANNEX", ClosureID: "cl-annex", Status: closure.StatusClosed, Reason: "retired", MapVersion: "2026-11-01.1",
		HandoffPointIDs: []string{}, RequestedAt: t0, ClearedAt: t0.Add(time.Minute)}
	s := sessionWith(t, realReader(t, gone, dock))
	list, isErr := call(t, s, "list_area_closures", map[string]any{"fleetId": "AMR1"})
	want := []any{
		map[string]any{"closureId": "cl-dock", "areaId": "DOCK", "status": "CLEARING", "reason": "maintenance", "requestedAt": stampT0, "clearedAt": nil,
			"stalled": false, "robotsInside": []any{"EMU/R1"}},
		map[string]any{"closureId": "cl-annex", "areaId": "ANNEX", "status": "CLOSED", "reason": "retired", "requestedAt": stampT0, "clearedAt": stampT1,
			"stalled": false, "robotsInside": []any{}},
	}
	if got := list["closures"].([]any); isErr || !reflect.DeepEqual([]any{got[1], got[0]}, want) {
		t.Fatalf("list = %v", list)
	}
	one, isErr := call(t, s, "get_area_closure", map[string]any{"fleetId": "AMR1", "closureId": "cl-annex"})
	if isErr || !reflect.DeepEqual(one, want[1]) {
		t.Fatalf("get_area_closure = %v", one)
	}
	if e, isErr := call(t, s, "get_area_closure", map[string]any{"fleetId": "AMR1", "closureId": "nope"}); !isErr || e["error"] != "closure-not-found: closure not found: nope" {
		t.Fatalf("an unknown id = %v", e)
	}
	f, _ := call(t, s, "get_fleet", map[string]any{"fleetId": "AMR1"})
	if got := f["areas"].([]any)[0].(map[string]any)["closure"]; got == nil || got.(map[string]any)["closureId"] != "cl-dock" {
		t.Fatalf("DOCK closure = %v", got)
	}
}

// spyReads counts which closure read each tool calls.
type spyReads struct {
	fakeReads
	closure, closures int
}

func (r *spyReads) Closure(ctx context.Context, fleetID, closureID string) (usecases.ClosureView, error) {
	r.closure++
	return r.fakeReads.Closure(ctx, fleetID, closureID)
}

func (r *spyReads) Closures(ctx context.Context, fleetID string) ([]usecases.ClosureView, error) {
	r.closures++
	return r.fakeReads.Closures(ctx, fleetID)
}

// One closure is read by its id, the list by the list read: neither filters the other's answer.
func TestEachClosureToolCallsItsOwnRead(t *testing.T) {
	spy := &spyReads{}
	s := sessionWith(t, spy)
	call(t, s, "get_area_closure", map[string]any{"fleetId": "AMR1", "closureId": "cl-1"})
	if spy.closure != 1 || spy.closures != 0 {
		t.Fatalf("get_area_closure: Closure %d times, Closures %d times, want 1 and 0", spy.closure, spy.closures)
	}
	call(t, s, "list_area_closures", map[string]any{"fleetId": "AMR1"})
	if spy.closure != 1 || spy.closures != 1 {
		t.Fatalf("list_area_closures: Closure %d times, Closures %d times, want 1 and 1", spy.closure, spy.closures)
	}
}
