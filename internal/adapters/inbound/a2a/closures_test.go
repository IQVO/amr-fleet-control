package a2a

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

const (
	a2aT0 = "2026-11-20T08:00:00Z"
	a2aT1 = "2026-11-20T08:01:00Z"
)

func wantA2AClosures() []any {
	return []any{
		map[string]any{"closureId": "cl-1", "areaId": "A1", "status": "CLEARING", "reason": "maintenance", "requestedAt": a2aT0, "clearedAt": nil,
			"stalled": true, "robotsInside": []any{"EMU/R1"}},
		map[string]any{"closureId": "cl-2", "areaId": "A2", "status": "CLOSED", "reason": "floor work", "requestedAt": a2aT0, "clearedAt": a2aT1,
			"stalled": false, "robotsInside": []any{}},
	}
}

func dataOf(env map[string]any) map[string]any {
	d, _ := env["data"].(map[string]any)
	return d
}

func TestReadAreaClosuresWithAnIdAnswersEachOfTwoClosuresWithItsSummary(t *testing.T) {
	client := agent(t, fakeReads{})
	for i, c := range []struct{ id, text string }{{"cl-1", "Closure cl-1 of area A1 is CLEARING."}, {"cl-2", "Closure cl-2 of area A2 is CLOSED."}} {
		env, text := send(t, client, skill("read_area_closures", map[string]any{"fleetId": "AMR1", "closureId": c.id}))
		if env["skill"] != "read_area_closures" || !reflect.DeepEqual(dataOf(env)["closure"], wantA2AClosures()[i]) || text != c.text {
			t.Errorf("read_area_closures %s = %v %q, want %v %q", c.id, env, text, wantA2AClosures()[i], c.text)
		}
	}
}

type noClosures struct{ fakeReads }

func (noClosures) Closures(context.Context, string) ([]usecases.ClosureView, error) {
	return []usecases.ClosureView{}, nil
}

func TestReadAreaClosuresWithoutAnIdAnswersBothAndAnEmptyListWhenThereAreNone(t *testing.T) {
	env, text := send(t, agent(t, fakeReads{}), skill("read_area_closures", map[string]any{"fleetId": "AMR1"}))
	if !reflect.DeepEqual(dataOf(env), map[string]any{"closures": wantA2AClosures()}) || text != "2 area closures." {
		t.Fatalf("list = %v %q", env, text)
	}
	env, text = send(t, agent(t, noClosures{}), skill("read_area_closures", map[string]any{"fleetId": "AMR1"}))
	if closures, ok := dataOf(env)["closures"].([]any); !ok || closures == nil || len(closures) != 0 || text != "0 area closures." {
		t.Fatalf("none = %v %q, want closures: []", env, text)
	}
}

func TestTheClosureSkillAnswersItsProblems(t *testing.T) {
	client := agent(t, fakeReads{})
	for _, c := range []struct {
		skill  string
		args   map[string]any
		typ    string
		code   string
		detail string
	}{
		{"read_area_closures", map[string]any{"fleetId": "AMR9", "closureId": "cl-1"}, "not-found", "fleet-not-found", "fleet not found"},
		{"read_area_closures", map[string]any{"fleetId": "AMR1", "closureId": "cl-9"}, "not-found", "closure-not-found", "closure not found"},
		{"read_area_closures", map[string]any{"fleetId": "AMR1", "closureId": ""}, "invalid-argument", "invalid-argument", "closureId must not be empty"},
		{"read_area_closures", map[string]any{"fleetId": "AMR1", "closureId": "cl-1", "extra": 1}, "invalid-argument", "invalid-argument", ""},
		{"read_area_closures", map[string]any{"fleetId": "AMR9"}, "not-found", "fleet-not-found", "fleet not found"},
		{"read_area_closures", map[string]any{"fleetId": "AMR1", "closureId": "cl-1"}, "", "", ""},
		{"read_area_closures", map[string]any{"fleetId": "AMR1", "view": "fleet"}, "invalid-argument", "invalid-argument", ""},
		{"read_area_closures", map[string]any{}, "invalid-argument", "invalid-argument", "fleetId is required"},
	} {
		env, _ := send(t, client, skill(c.skill, c.args))
		p, _ := env["problem"].(map[string]any)
		if c.typ == "" {
			if p != nil { // a closureId selects the one-closure read
				t.Errorf("%s %v = problem %v", c.skill, c.args, p)
			}
			continue
		}
		if p == nil || p["type"] != c.typ || p["code"] != c.code || !strings.HasPrefix(p["detail"].(string), c.detail) {
			t.Errorf("%s %v = %v, want %s/%s %q", c.skill, c.args, p, c.typ, c.code, c.detail)
		}
	}
}

func TestGetFleetShowsTheClosureOfAnAreaAndRobotsShowTheWaitAtIt(t *testing.T) {
	two := twoRobotReads{}
	env, _ := send(t, agent(t, two), fleetState("fleet", map[string]any{"fleetId": "AMR1"}))
	fleet := dataOf(env)["fleet"].(map[string]any)
	areas := fleet["areas"].([]any)
	if _, has := areas[0].(map[string]any)["closure"]; has {
		t.Errorf("AISLE has no closure: %v", areas[0])
	}
	if got := areas[1].(map[string]any)["closure"]; !reflect.DeepEqual(got, wantA2AClosures()[0]) {
		t.Errorf("DOCK closure = %v", got)
	}
	wantWait := map[string]any{"areaId": "A1", "nodeId": "S0", "since": "2026-11-20T08:00:01Z", "closureId": "cl-1", "closureStatus": "CLEARING"}
	robots := fleet["robots"].([]any)
	if got := robots[0].(map[string]any)["waitingForArea"]; !reflect.DeepEqual(got, wantWait) {
		t.Errorf("R1 waitingForArea = %v, want %v", got, wantWait)
	}
	if _, has := robots[1].(map[string]any)["waitingForArea"]; has {
		t.Errorf("R2 waits for nothing: %v", robots[1])
	}
	one, _ := send(t, agent(t, two), fleetState("robot", map[string]any{"fleetId": "AMR1", "manufacturer": "EMU", "serialNumber": "R1"}))
	if got := dataOf(one)["robot"].(map[string]any)["waitingForArea"]; !reflect.DeepEqual(got, wantWait) {
		t.Errorf("view robot waitingForArea = %v, want %v", got, wantWait)
	}
	quiet, _ := send(t, agent(t, two), fleetState("robot", map[string]any{"fleetId": "AMR1", "manufacturer": "EMU", "serialNumber": "R2"}))
	if _, has := dataOf(quiet)["robot"].(map[string]any)["waitingForArea"]; has {
		t.Errorf("view robot R2 = %v", quiet)
	}
}

// twoRobotReads is a fleet with one area carrying a closure, one without, R1 waiting at the closed A1 and R2 waiting for nothing.
type twoRobotReads struct{ fakeReads }

func (twoRobotReads) Fleet(context.Context, string) (usecases.FleetView, error) {
	c := fixtureClosures()[0]
	return usecases.FleetView{FleetID: "AMR1", MapID: "S1", MapVersion: "v1",
		Robots: []usecases.RobotView{waitingRobot("R1"), {ID: robot.ID{Manufacturer: "EMU", SerialNumber: "R2"}}},
		Areas: []usecases.AreaView{{AreaID: "AISLE", Kind: "SHARED", RobotsInside: []robot.ID{}},
			{AreaID: "DOCK", Kind: "ROBOT_ONLY", RobotsInside: []robot.ID{}, Closure: &c}}}, nil
}

func (twoRobotReads) Robot(_ context.Context, _ string, id robot.ID) (usecases.RobotView, error) {
	if id.SerialNumber == "R1" {
		return waitingRobot("R1"), nil
	}
	return usecases.RobotView{ID: id}, nil
}

func waitingRobot(serial string) usecases.RobotView {
	return usecases.RobotView{ID: robot.ID{Manufacturer: "EMU", SerialNumber: serial},
		WaitingForArea: &usecases.WaitingView{AreaID: "A1", NodeID: "S0", Since: at0.Add(time.Second), ClosureID: "cl-1", ClosureStatus: "CLEARING"}}
}

func TestTheClosureSkillIsInTheCardWithExamplesAndEveryRunIsOneSpan(t *testing.T) {
	sr := recordSpans(t)
	client := agent(t, fakeReads{})
	send(t, client, skill("read_area_closures", map[string]any{"fleetId": "AMR1", "closureId": "cl-1"}))
	send(t, client, skill("read_area_closures", map[string]any{"fleetId": "AMR1"}))
	send(t, client, skill("read_area_closures", map[string]any{"fleetId": "AMR1", "closureId": "cl-raw-id-9"}))
	spans := skillSpans(sr)
	if got := spanNames(spans); !reflect.DeepEqual(got, []string{"a2a.skill read_area_closures", "a2a.skill read_area_closures", "a2a.skill read_area_closures"}) {
		t.Fatalf("spans = %v", got)
	}
	assertSkillAttributes(t, spans, "read_area_closures")
	if spans[2].Status().Description != "closure-not-found" || strings.Contains(spanValues(spans[2]), "cl-raw-id-9") {
		t.Errorf("the failed run = %+v values %q", spans[2].Status(), spanValues(spans[2]))
	}
	for _, id := range []string{skillAreaClosures} {
		if !offered(id) {
			t.Errorf("%s is not offered", id)
		}
	}
	if offered("close_area") || offered("reopen_area_closure") {
		t.Error("a write skill is offered")
	}
}

// spyReads counts which closure read each skill calls.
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
func TestEachClosureReadCallsItsOwnUseCase(t *testing.T) {
	spy := &spyReads{}
	client := agent(t, spy)
	send(t, client, skill("read_area_closures", map[string]any{"fleetId": "AMR1", "closureId": "cl-1"}))
	if spy.closure != 1 || spy.closures != 0 {
		t.Fatalf("closureId given: Closure %d times, Closures %d times, want 1 and 0", spy.closure, spy.closures)
	}
	send(t, client, skill("read_area_closures", map[string]any{"fleetId": "AMR1"}))
	if spy.closure != 1 || spy.closures != 1 {
		t.Fatalf("closureId absent: Closure %d times, Closures %d times, want 1 and 1", spy.closure, spy.closures)
	}
}
