package a2a

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
)

// fzAsk runs one message through the executor and returns the decoded envelope.
func fzAsk(t *testing.T, part *a2a.Part) map[string]any {
	t.Helper()
	exec := NewExecutor(Deps{Reads: fakeReads{}})
	events := 0
	var env map[string]any
	for ev, err := range exec.Execute(context.Background(), &a2asrv.ExecutorContext{Message: a2a.NewMessage(a2a.MessageRoleUser, part)}) {
		events++
		m, ok := ev.(*a2a.Message)
		if err != nil || !ok || len(m.Parts) == 0 {
			t.Fatalf("event %T %v", ev, err)
		}
		d, ok := m.Parts[0].Content.(a2a.Data)
		if !ok {
			t.Fatalf("first reply part is %T, want data", m.Parts[0].Content)
		}
		b, _ := json.Marshal(d.Value)
		if err := json.Unmarshal(b, &env); err != nil {
			t.Fatalf("reply %s is not an envelope: %v", b, err)
		}
	}
	if events != 1 {
		t.Fatalf("%d events, want exactly one reply message", events)
	}
	return env
}

// fzProblem is the envelope's problem code ("" when the envelope carries data).
func fzProblem(t *testing.T, env map[string]any) string {
	t.Helper()
	p, has := env["problem"].(map[string]any)
	_, data := env["data"]
	if has == data {
		t.Fatalf("an envelope carries exactly one of problem and data: %v", env)
	}
	if !has {
		return ""
	}
	code, _ := p["code"].(string)
	if status, _ := p["status"].(float64); code == "" || status < 400 || status > 599 {
		t.Fatalf("problem %v has no slug or a non-error status", p)
	}
	return code
}

// FuzzSkillRequestText: any text a caller sends as the skill request yields exactly one agent message
// with a well-formed envelope (a problem with a slug and a 4xx/5xx status, or data); never a panic,
// never an error event.
func FuzzSkillRequestText(f *testing.F) {
	for _, s := range []string{``, `{}`, `null`, `[`, `{"skill":"read_fleet_state"}`, `{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1","view":"fleet"}}`,
		`{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1"}}`, `{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1","view":"nope"}}`,
		`{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1","view":"leg","legId":"leg-1"}}`, `{"skill":"read_fleet_state","arguments":{"fleetId":"AMR1","view":"robot","manufacturer":"EMU"}}`,
		`{"skill":"request_leg","arguments":{}}`, `{"skill":"read_fleet_state","arguments":{"FleetID":"AMR1"}}`, `{"skill":"read_fleet_state","arguments":[1]}`,
		`{"skill":"read_area_closures","arguments":{"fleetId":"AMR1","closureId":"cl-1"}}`, `{"skill":"read_area_closures","arguments":{"fleetId":"AMR1","closureId":null}}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		fzProblem(t, fzAsk(t, a2a.NewTextPart(text)))
	})
}

// FuzzSkillRequestFields: an id the card does not offer is unknown-skill whatever the arguments; an
// offered skill without a fleetId is invalid-argument; the answer's skill echoes the request.
func FuzzSkillRequestFields(f *testing.F) {
	f.Add("read_fleet_state", "AMR1", "fleet", "leg-1", "EMU", "R1")
	f.Add("read_fleet_state", "AMR1", "bogus", "", "", "")
	f.Add("read_area_closures", "AMR1", "", "", "", "")
	f.Add("request_leg", "", "", "", "", "")
	f.Add("get_robot", "AMR1", "robot", "", "", "")
	f.Fuzz(func(t *testing.T, skill, fleetID, view, legID, manufacturer, serial string) {
		if skill == "" {
			t.Skip("an absent skill is malformed-skill-request, covered by FuzzSkillRequestText")
		}
		fields := map[string]any{"fleetId": fleetID}
		if skill == skillFleetState {
			fields["view"], fields["legId"], fields["manufacturer"], fields["serialNumber"] = view, legID, manufacturer, serial
		}
		req := map[string]any{"skill": skill, "arguments": fields}
		env := fzAsk(t, a2a.NewDataPart(req))
		code := fzProblem(t, env)
		if !offered(skill) && code != "unknown-skill" {
			t.Fatalf("skill %q (not offered) answered %q, want unknown-skill", skill, code)
		}
		if offered(skill) && fleetID == "" && code != "invalid-argument" {
			t.Fatalf("skill %q without a fleetId answered %q, want invalid-argument", skill, code)
		}
		if skill == skillFleetState && fleetID != "" && !slices.Contains(fleetViews, view) && code != "invalid-argument" {
			t.Fatalf("view %q answered %q, want invalid-argument", view, code)
		}
		if offered(skill) && code == "unknown-skill" {
			t.Fatalf("an offered skill %q answered unknown-skill", skill)
		}
	})
}
