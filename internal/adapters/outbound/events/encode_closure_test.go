package events

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

var (
	r2 = robot.ID{Manufacturer: "EMU", SerialNumber: "R2"}
	// local is not UTC: every closure time must leave in UTC.
	local = time.Date(2026, 11, 20, 5, 0, 1, 0, time.FixedZone("BRT", -3*3600))
)

func closureCases() []struct {
	name, typ string
	ev        any
	data      string
} {
	return []struct {
		name, typ string
		ev        any
		data      string
	}{
		{"closed", "TrafficAreaClosed",
			closure.TrafficAreaClosed{FleetID: "AMR1", AreaID: "hall-a", ClosureID: "cl-1", MapVersion: "v1", HandoffPointIDs: []string{"H1", "H2"}, ClosedAt: local},
			`{"fleet_id":"AMR1","area_id":"hall-a","closure_id":"cl-1","map_version":"v1","handoff_point_ids":["H1","H2"],"closed_at":"2026-11-20T08:00:01Z"}`},
		{"reverted", "TrafficAreaClosureReverted",
			closure.TrafficAreaClosureReverted{FleetID: "AMR1", AreaID: "hall-a", ClosureID: "cl-1", MapVersion: "v1", HandoffPointIDs: []string{"H1", "H2"},
				RobotsInside: []robot.ID{r1, r2}, RevertedAt: local},
			`{"fleet_id":"AMR1","area_id":"hall-a","closure_id":"cl-1","map_version":"v1","handoff_point_ids":["H1","H2"],"robots_inside":[{"manufacturer":"EMU","serial_number":"R1"},{"manufacturer":"EMU","serial_number":"R2"}],"reverted_at":"2026-11-20T08:00:01Z"}`},
		{"reopened", "TrafficAreaReopened",
			closure.TrafficAreaReopened{FleetID: "AMR1", AreaID: "hall-a", ClosureID: "cl-1", MapVersion: "v1", HandoffPointIDs: []string{"H1", "H2"}, ReopenedAt: local},
			`{"fleet_id":"AMR1","area_id":"hall-a","closure_id":"cl-1","map_version":"v1","handoff_point_ids":["H1","H2"],"reopened_at":"2026-11-20T08:00:01Z"}`},
		{"stalled", "TrafficAreaClearanceStalled",
			closure.TrafficAreaClearanceStalled{FleetID: "AMR1", AreaID: "hall-a", ClosureID: "cl-1", MapVersion: "v1", HandoffPointIDs: []string{"H1", "H2"},
				RobotsInside: []robot.ID{r2}, StalledAt: local},
			`{"fleet_id":"AMR1","area_id":"hall-a","closure_id":"cl-1","map_version":"v1","handoff_point_ids":["H1","H2"],"robots_inside":[{"manufacturer":"EMU","serial_number":"R2"}],"stalled_at":"2026-11-20T08:00:01Z"}`},
	}
}

func TestClosureFactsDescribeEntityNameSubjectTimeAndData(t *testing.T) {
	for _, c := range closureCases() {
		o, err := describe("AMR1", c.ev)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if o.entity != "trafficarea" || o.name != c.typ || o.subject != "hall-a" {
			t.Fatalf("%s: entity %q name %q subject %q", c.name, o.entity, o.name, o.subject)
		}
		if !o.at.Equal(at) || o.at.Location() != time.UTC {
			t.Fatalf("%s: time %v (%v), want %v in UTC", c.name, o.at, o.at.Location(), at)
		}
		got, _ := json.Marshal(o.data)
		var g, w any
		_ = json.Unmarshal(got, &g)
		_ = json.Unmarshal([]byte(c.data), &w)
		if !reflect.DeepEqual(g, w) {
			t.Fatalf("%s: data\n%s\nwant\n%s", c.name, got, c.data)
		}
	}
}

func TestClosureFactsEncodeEmptyListsAsArrays(t *testing.T) {
	evs := []any{
		closure.TrafficAreaClosed{AreaID: "a", ClosedAt: at},
		closure.TrafficAreaClosureReverted{AreaID: "a", RevertedAt: at},
		closure.TrafficAreaReopened{AreaID: "a", ReopenedAt: at},
		closure.TrafficAreaClearanceStalled{AreaID: "a", StalledAt: at},
	}
	for _, e := range evs {
		o, err := describe("AMR1", e)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(o.data)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		if h, ok := m["handoff_point_ids"].([]any); !ok || len(h) != 0 {
			t.Fatalf("%s: handoff_point_ids = %v, want []", o.name, m["handoff_point_ids"])
		}
		if r, has := m["robots_inside"]; has {
			if a, ok := r.([]any); !ok || len(a) != 0 {
				t.Fatalf("%s: robots_inside = %v, want []", o.name, r)
			}
		} else if o.name == "TrafficAreaClosureReverted" || o.name == "TrafficAreaClearanceStalled" {
			t.Fatalf("%s: robots_inside missing", o.name)
		}
	}
}

func TestSinkWritesEachClosureFactTwiceUnderOneId(t *testing.T) {
	out := &rec{}
	n := 0
	s := NewSink(out, func() string { n++; return "id-" + string(rune('0'+n)) }, "AMR1")
	var evs []any
	for _, c := range closureCases() {
		evs = append(evs, c.ev)
	}
	if err := s.Append(context.Background(), evs...); err != nil {
		t.Fatal(err)
	}
	if len(out.msgs) != 8 {
		t.Fatalf("rows = %d, want 8", len(out.msgs))
	}
	for i, c := range closureCases() {
		a, b := out.msgs[2*i], out.msgs[2*i+1]
		want := "com.warehouse.wes.amr-fleet-control.trafficarea." + c.typ
		if a.Topic != TopicEvents || b.Topic != TopicAnalytics || a.EventID != b.EventID || a.EventID != "id-"+string(rune('1'+i)) ||
			a.EventType != want || b.EventType != want || string(a.Key) != "hall-a" || string(b.Key) != "hall-a" {
			t.Fatalf("%s: rows %+v / %+v", c.typ, a, b)
		}
	}
}

func TestAnUnknownClosureLikeEventStillFailsWithTheSameText(t *testing.T) {
	_, err := describe("AMR1", struct{}{})
	if err == nil || err.Error() != "events: no CloudEvents encoder for struct {}" {
		t.Fatalf("err = %v", err)
	}
}

func TestClosureEnvelopeTimeIsTheEventsOwnInUTC(t *testing.T) {
	for _, c := range closureCases() {
		out := &rec{}
		s := NewSink(out, func() string { return "id" }, "AMR1")
		if err := s.Append(context.Background(), c.ev); err != nil {
			t.Fatal(err)
		}
		for k, m := range out.msgs {
			var env map[string]any
			if err := json.Unmarshal(m.Value, &env); err != nil {
				t.Fatal(err)
			}
			if env["time"] != "2026-11-20T08:00:01Z" {
				t.Fatalf("%s row %d: envelope time %v, want 2026-11-20T08:00:01Z", c.typ, k, env["time"])
			}
		}
	}
}

func TestDescribeClosureRefusesWhatIsNotAClosureFact(t *testing.T) {
	_, err := describeClosure("AMR1", struct{}{})
	if err == nil || err.Error() != "events: no CloudEvents encoder for struct {}" {
		t.Fatalf("err = %v", err)
	}
}

// The fleet of the payload is the fleet of the sink, which is built once per fleet from its map: an event that names
// another one does not change it.
func TestTheFleetOfTheFactIsTheSinksNotTheEvents(t *testing.T) {
	events := []any{
		closure.TrafficAreaClosed{FleetID: "OTHER", AreaID: "hall-a", ClosedAt: at},
		closure.TrafficAreaClosureReverted{FleetID: "OTHER", AreaID: "hall-a", RevertedAt: at},
		closure.TrafficAreaReopened{FleetID: "OTHER", AreaID: "hall-a", ReopenedAt: at},
		closure.TrafficAreaClearanceStalled{FleetID: "OTHER", AreaID: "hall-a", StalledAt: at},
	}
	for _, ev := range events {
		o, err := describe("AMR1", ev)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(o.data)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		if m["fleet_id"] != "AMR1" {
			t.Fatalf("%s: fleet_id = %v, want the sink's AMR1", o.name, m["fleet_id"])
		}
	}
}
