package a2a

import (
	"strings"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
)

// The view argument of read_fleet_state is a required enum: every other value is invalid-argument, naming the
// accepted ones, and never reaches a read.
func TestTheViewIsARequiredEnum(t *testing.T) {
	client := agent(t, busyReads{})
	for name, c := range map[string]struct {
		part   *a2a.Part
		detail string
	}{
		"absent":         {skill("read_fleet_state", map[string]any{"fleetId": "AMR1"}), "view is required"},
		"empty":          {fleetState("", map[string]any{"fleetId": "AMR1"}), "view is required"},
		"unknown":        {fleetState("robots", map[string]any{"fleetId": "AMR1"}), "view must be one of"},
		"case-folded":    {fleetState("Fleet", map[string]any{"fleetId": "AMR1"}), "view must be one of"},
		"a legacy skill": {fleetState("get_fleet", map[string]any{"fleetId": "AMR1"}), "view must be one of"},
		"not a string":   {skill("read_fleet_state", map[string]any{"fleetId": "AMR1", "view": 1}), "arguments:"},
	} {
		env, _ := send(t, client, c.part)
		p, _ := env["problem"].(map[string]any)
		if p == nil || p["code"] != "invalid-argument" || !strings.Contains(p["detail"].(string), c.detail) || env["skill"] != "read_fleet_state" {
			t.Errorf("%s: envelope %v, want invalid-argument %q", name, env, c.detail)
		}
	}
}

// Each view answers the shape its former one-per-endpoint skill answered, under the new skill id.
func TestEachViewKeepsTheFormerReplyShape(t *testing.T) {
	client := agent(t, busyReads{})
	for view, key := range map[string]string{"fleet": "fleet", "open_legs": "legs", "leg": "leg", "robot": "robot"} {
		env, _ := send(t, client, fleetState(view, map[string]any{"fleetId": "AMR1", "legId": "leg-1", "manufacturer": "EMU", "serialNumber": "R1"}))
		if _, ok := dataOf(env)[key]; !ok || env["skill"] != "read_fleet_state" {
			t.Errorf("view %s = %v, want data.%s", view, env, key)
		}
	}
}

// The six former ids are no longer offered: they answer unknown-skill like any other id.
func TestTheSixFormerSkillIdsAreUnknown(t *testing.T) {
	client := agent(t, busyReads{})
	for _, id := range []string{"get_fleet", "list_open_legs", "get_leg", "get_robot", "get_area_closure", "list_area_closures"} {
		if offered(id) {
			t.Errorf("%s is still offered", id)
		}
		if env, _ := send(t, client, skill(id, map[string]any{"fleetId": "AMR1"})); problemType(env) != "unknown-skill" {
			t.Errorf("%s = %v, want unknown-skill", id, env)
		}
	}
}
