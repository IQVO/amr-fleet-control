package closure_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

var (
	t0 = time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC)
	t1 = t0.Add(time.Minute)
	t2 = t0.Add(2 * time.Minute)
)

func r(serial string) robot.ID { return robot.ID{Manufacturer: "EMU", SerialNumber: serial} }

func clearing(t *testing.T) *closure.AreaClosure {
	t.Helper()
	c := closure.Open("AMR1", "HALL")
	if evs, err := c.Request("cl-1", "maintenance", "v1", []string{"PK1", "CLR1"}, t0); err != nil || len(evs) != 0 {
		t.Fatalf("request = %v %v", evs, err)
	}
	return c
}

func closed(t *testing.T) *closure.AreaClosure {
	t.Helper()
	c := clearing(t)
	if _, err := c.Cleared(t1); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestOpenIsAnOpenClosureWithoutFields(t *testing.T) {
	c := closure.Open("AMR1", "HALL")
	want := closure.State{FleetID: "AMR1", AreaID: "HALL", Status: closure.StatusOpen, HandoffPointIDs: []string{}}
	if !reflect.DeepEqual(c.State(), want) {
		t.Fatalf("state = %+v", c.State())
	}
}

func TestRequestMovesOpenToClearingAndSetsEveryField(t *testing.T) {
	c := closure.Open("AMR1", "HALL")
	local := time.FixedZone("BRT", -3*3600)
	at := t0.In(local)
	evs, err := c.Request("cl-1", "maintenance", "v1", []string{"PK1", "CLR1"}, at)
	if err != nil || evs != nil {
		t.Fatalf("request = %v %v", evs, err)
	}
	want := closure.State{FleetID: "AMR1", AreaID: "HALL", ClosureID: "cl-1", Status: closure.StatusClearing, Reason: "maintenance",
		MapVersion: "v1", HandoffPointIDs: []string{"CLR1", "PK1"}, RequestedAt: t0, ClearingSince: t0}
	if !reflect.DeepEqual(c.State(), want) || c.ClearingSince().Location() != time.UTC || c.RequestedAt().Location() != time.UTC {
		t.Fatalf("state = %+v", c.State())
	}
	if c.FleetID() != "AMR1" || c.AreaID() != "HALL" || c.ClosureID() != "cl-1" || c.Status() != closure.StatusClearing ||
		c.Reason() != "maintenance" || c.MapVersion() != "v1" || c.Stalled() {
		t.Fatalf("an accessor disagrees with the state: %+v", c.State())
	}
}

func TestRequestCopiesTheHandoffsAndTurnsNilIntoEmpty(t *testing.T) {
	in := []string{"B", "A"}
	c := closure.Open("AMR1", "HALL")
	_, _ = c.Request("cl-1", "x", "v1", in, t0)
	in[0] = "Z"
	if !reflect.DeepEqual(c.HandoffPointIDs(), []string{"A", "B"}) || !reflect.DeepEqual(in, []string{"Z", "A"}) {
		t.Fatalf("handoffs %v, caller's %v", c.HandoffPointIDs(), in)
	}
	n := closure.Open("AMR1", "HALL")
	_, _ = n.Request("cl-1", "x", "v1", nil, t0)
	if got := n.State().HandoffPointIDs; got == nil || len(got) != 0 {
		t.Fatalf("nil handoffs became %#v", got)
	}
}

func TestRequestRefusesWhatItCannotRecord(t *testing.T) {
	long := strings.Repeat("é", closure.MaxReasonLength+1)
	cases := []struct {
		name                string
		fleet, area         string
		id, reason, version string
		at                  time.Time
		wantInMessage       string
	}{
		{"fleet id", "", "HALL", "cl-1", "x", "v1", t0, "fleet id"},
		{"area id", "AMR1", "", "cl-1", "x", "v1", t0, "area id"},
		{"closure id", "AMR1", "HALL", "", "x", "v1", t0, "closure id"},
		{"reason", "AMR1", "HALL", "cl-1", "", "v1", t0, "reason is empty"},
		{"reason blank", "AMR1", "HALL", "cl-1", " \t ", "v1", t0, "reason is empty"},
		{"reason length", "AMR1", "HALL", "cl-1", long, "v1", t0, "longer than"},
		{"map version", "AMR1", "HALL", "cl-1", "x", "", t0, "map version"},
		{"time", "AMR1", "HALL", "cl-1", "x", "v1", time.Time{}, "time"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := closure.Open(tc.fleet, tc.area)
			evs, err := c.Request(tc.id, tc.reason, tc.version, nil, tc.at)
			if !errors.Is(err, closure.ErrInvalidClosure) || evs != nil || !strings.Contains(err.Error(), tc.wantInMessage) {
				t.Fatalf("request = %v %v", evs, err)
			}
			if c.Status() != closure.StatusOpen || c.ClosureID() != "" {
				t.Fatalf("a refused request changed the closure: %+v", c.State())
			}
		})
	}
}

func TestRequestAcceptsTheLongestReasonCountedInRunes(t *testing.T) {
	c := closure.Open("AMR1", "HALL")
	if _, err := c.Request("cl-1", strings.Repeat("é", closure.MaxReasonLength), "v1", nil, t0); err != nil {
		t.Fatalf("a reason of exactly %d runes (%d bytes) = %v", closure.MaxReasonLength, 2*closure.MaxReasonLength, err)
	}
}

func TestRequestWithTheCurrentClosureIdIsANoOp(t *testing.T) {
	for name, c := range map[string]*closure.AreaClosure{"clearing": clearing(t), "closed": closed(t)} {
		t.Run(name, func(t *testing.T) {
			before := c.State()
			evs, err := c.Request("cl-1", "another reason", "v2", []string{"X"}, t2)
			if err != nil || evs != nil {
				t.Fatalf("request = %v %v", evs, err)
			}
			if !reflect.DeepEqual(c.State(), before) {
				t.Fatalf("a repeated request changed the closure: %+v", c.State())
			}
		})
	}
}

func TestRequestWithAnotherClosureIdIsRefusedWhileClosing(t *testing.T) {
	for name, c := range map[string]*closure.AreaClosure{"clearing": clearing(t), "closed": closed(t)} {
		t.Run(name, func(t *testing.T) {
			before := c.State()
			evs, err := c.Request("cl-2", "x", "v1", nil, t2)
			if !errors.Is(err, closure.ErrAlreadyClosing) || evs != nil {
				t.Fatalf("request = %v %v", evs, err)
			}
			if !reflect.DeepEqual(c.State(), before) {
				t.Fatalf("a refused request changed the closure: %+v", c.State())
			}
		})
	}
}

func TestRequestValidatesBeforeItLooksAtTheStatus(t *testing.T) {
	c := clearing(t)
	if _, err := c.Request("cl-1", "", "v1", nil, t2); !errors.Is(err, closure.ErrInvalidClosure) {
		t.Fatalf("an invalid repeat = %v", err)
	}
}

func TestRequestRefusesAStatusItDoesNotKnow(t *testing.T) {
	c := closure.Rehydrate(closure.State{FleetID: "AMR1", AreaID: "HALL", Status: "BOGUS"})
	if _, err := c.Request("cl-1", "x", "v1", nil, t0); !errors.Is(err, closure.ErrInvalidClosure) || !strings.Contains(err.Error(), "BOGUS") {
		t.Fatalf("request on an unknown status = %v", err)
	}
}

func TestClearedClosesAClearingAreaAndRaisesTheFact(t *testing.T) {
	c := clearing(t)
	at := t1.In(time.FixedZone("BRT", -3*3600))
	evs, err := c.Cleared(at)
	if err != nil {
		t.Fatal(err)
	}
	want := closure.TrafficAreaClosed{FleetID: "AMR1", AreaID: "HALL", ClosureID: "cl-1", MapVersion: "v1",
		HandoffPointIDs: []string{"CLR1", "PK1"}, ClosedAt: t1}
	if len(evs) != 1 || !reflect.DeepEqual(evs[0], want) {
		t.Fatalf("events = %#v", evs)
	}
	if evs[0].(closure.TrafficAreaClosed).ClosedAt.Location() != time.UTC {
		t.Fatal("ClosedAt is not UTC")
	}
	if c.Status() != closure.StatusClosed || !c.ClearedAt().Equal(t1) || c.ClearedAt().Location() != time.UTC {
		t.Fatalf("state = %+v", c.State())
	}
}

func TestClearedRefusesEveryStatusButClearing(t *testing.T) {
	for name, c := range map[string]*closure.AreaClosure{"open": closure.Open("AMR1", "HALL"), "closed": closed(t)} {
		t.Run(name, func(t *testing.T) {
			before := c.State()
			evs, err := c.Cleared(t2)
			if !errors.Is(err, closure.ErrInvalidClosure) || evs != nil || !reflect.DeepEqual(c.State(), before) {
				t.Fatalf("cleared = %v %v, state %+v", evs, err, c.State())
			}
		})
	}
}

func TestRevertReturnsAClosedAreaToClearingNamingTheRobots(t *testing.T) {
	c := clearing(t)
	if evs, _ := c.Stall(t1, []robot.ID{r("R1")}); len(evs) != 1 {
		t.Fatal("setup: the clearing area did not stall")
	}
	_, _ = c.Cleared(t1)
	if c.Stalled() || c.StalledAt().IsZero() {
		t.Fatalf("setup: closing keeps the time of the stall and clears the flag, state %+v", c.State())
	}
	at := t2.In(time.FixedZone("BRT", -3*3600))
	evs, err := c.Revert(at, []robot.ID{r("R2"), r("R1")})
	if err != nil {
		t.Fatal(err)
	}
	want := closure.TrafficAreaClosureReverted{FleetID: "AMR1", AreaID: "HALL", ClosureID: "cl-1", MapVersion: "v1",
		HandoffPointIDs: []string{"CLR1", "PK1"}, RobotsInside: []robot.ID{r("R1"), r("R2")}, RevertedAt: t2}
	if len(evs) != 1 || !reflect.DeepEqual(evs[0], want) {
		t.Fatalf("events = %#v", evs)
	}
	if evs[0].(closure.TrafficAreaClosureReverted).RevertedAt.Location() != time.UTC {
		t.Fatal("RevertedAt is not UTC")
	}
	if c.Status() != closure.StatusClearing || c.Stalled() || !c.StalledAt().IsZero() {
		t.Fatalf("a reverted closure is a fresh clearing period: %+v", c.State())
	}
	if !c.ClearedAt().Equal(t1) {
		t.Fatalf("ClearedAt is the last time the area was cleared, got %v", c.ClearedAt())
	}
}

func TestRevertRefusesEveryStatusButClosed(t *testing.T) {
	for name, c := range map[string]*closure.AreaClosure{"open": closure.Open("AMR1", "HALL"), "clearing": clearing(t)} {
		t.Run(name, func(t *testing.T) {
			before := c.State()
			evs, err := c.Revert(t2, []robot.ID{r("R1")})
			if !errors.Is(err, closure.ErrInvalidClosure) || evs != nil || !reflect.DeepEqual(c.State(), before) {
				t.Fatalf("revert = %v %v, state %+v", evs, err, c.State())
			}
		})
	}
}

func TestReopenOpensAClearingOrClosedAreaAndKeepsTheClosure(t *testing.T) {
	for name, mk := range map[string]func(*testing.T) *closure.AreaClosure{"clearing": clearing, "closed": closed} {
		t.Run(name, func(t *testing.T) {
			c := mk(t)
			before := c.State()
			at := t2.In(time.FixedZone("BRT", -3*3600))
			evs, err := c.Reopen(at)
			if err != nil {
				t.Fatal(err)
			}
			want := closure.TrafficAreaReopened{FleetID: "AMR1", AreaID: "HALL", ClosureID: "cl-1", MapVersion: "v1",
				HandoffPointIDs: []string{"CLR1", "PK1"}, ReopenedAt: t2}
			if len(evs) != 1 || !reflect.DeepEqual(evs[0], want) {
				t.Fatalf("events = %#v", evs)
			}
			if evs[0].(closure.TrafficAreaReopened).ReopenedAt.Location() != time.UTC {
				t.Fatal("ReopenedAt is not UTC")
			}
			after := c.State()
			if after.Status != closure.StatusOpen || !after.ReopenedAt.Equal(t2) || after.ReopenedAt.Location() != time.UTC {
				t.Fatalf("state = %+v", after)
			}
			after.Status, after.ReopenedAt = before.Status, before.ReopenedAt
			if !reflect.DeepEqual(after, before) {
				t.Fatalf("a reopening changed more than the status and its time: %+v vs %+v", after, before)
			}
		})
	}
}

func TestReopenOnAnOpenAreaIsANoOp(t *testing.T) {
	c := closure.Open("AMR1", "HALL")
	evs, err := c.Reopen(t2)
	if err != nil || evs != nil || !c.ReopenedAt().IsZero() {
		t.Fatalf("reopen = %v %v, state %+v", evs, err, c.State())
	}
	again := closed(t)
	_, _ = again.Reopen(t1)
	_, _ = again.Reopen(t2)
	if !again.ReopenedAt().Equal(t1) {
		t.Fatalf("a second reopening moved ReopenedAt to %v", again.ReopenedAt())
	}
}

func TestReopenRefusesAStatusItDoesNotKnow(t *testing.T) {
	c := closure.Rehydrate(closure.State{FleetID: "AMR1", AreaID: "HALL", Status: "BOGUS"})
	if evs, err := c.Reopen(t0); !errors.Is(err, closure.ErrInvalidClosure) || evs != nil {
		t.Fatalf("reopen on an unknown status = %v %v", evs, err)
	}
}

func TestStallRaisesOncePerClearingPeriod(t *testing.T) {
	c := clearing(t)
	at := t1.In(time.FixedZone("BRT", -3*3600))
	evs, err := c.Stall(at, []robot.ID{r("R2"), r("R1")})
	if err != nil {
		t.Fatal(err)
	}
	want := closure.TrafficAreaClearanceStalled{FleetID: "AMR1", AreaID: "HALL", ClosureID: "cl-1", MapVersion: "v1",
		HandoffPointIDs: []string{"CLR1", "PK1"}, RobotsInside: []robot.ID{r("R1"), r("R2")}, StalledAt: t1}
	if len(evs) != 1 || !reflect.DeepEqual(evs[0], want) {
		t.Fatalf("events = %#v", evs)
	}
	if evs[0].(closure.TrafficAreaClearanceStalled).StalledAt.Location() != time.UTC || c.StalledAt().Location() != time.UTC {
		t.Fatal("StalledAt is not UTC")
	}
	if !c.Stalled() || !c.StalledAt().Equal(t1) || c.Status() != closure.StatusClearing {
		t.Fatalf("state = %+v", c.State())
	}
	evs, err = c.Stall(t2, []robot.ID{r("R1")})
	if err != nil || evs != nil || !c.StalledAt().Equal(t1) {
		t.Fatalf("a second stall = %v %v, stalled at %v", evs, err, c.StalledAt())
	}
}

func TestStallIsANoOpOutsideClearing(t *testing.T) {
	for name, c := range map[string]*closure.AreaClosure{"open": closure.Open("AMR1", "HALL"), "closed": closed(t)} {
		t.Run(name, func(t *testing.T) {
			before := c.State()
			evs, err := c.Stall(t2, []robot.ID{r("R1")})
			if err != nil || evs != nil || !reflect.DeepEqual(c.State(), before) {
				t.Fatalf("stall = %v %v, state %+v", evs, err, c.State())
			}
		})
	}
}

func TestARevertedClosureCanStallAgain(t *testing.T) {
	c := clearing(t)
	_, _ = c.Stall(t1, []robot.ID{r("R1")})
	_, _ = c.Cleared(t1)
	_, _ = c.Revert(t2, []robot.ID{r("R1")})
	evs, _ := c.Stall(t2.Add(time.Minute), []robot.ID{r("R1")})
	if len(evs) != 1 {
		t.Fatalf("a new clearing period did not stall again: %v", evs)
	}
}

func TestRequestAfterAReopeningStartsAFreshClearing(t *testing.T) {
	c := clearing(t)
	_, _ = c.Stall(t1, []robot.ID{r("R1")})
	_, _ = c.Cleared(t1)
	_, _ = c.Reopen(t2)
	t3 := t2.Add(time.Hour)
	evs, err := c.Request("cl-2", "second", "v2", []string{"Z", "Y"}, t3)
	if err != nil || evs != nil {
		t.Fatalf("request = %v %v", evs, err)
	}
	want := closure.State{FleetID: "AMR1", AreaID: "HALL", ClosureID: "cl-2", Status: closure.StatusClearing, Reason: "second",
		MapVersion: "v2", HandoffPointIDs: []string{"Y", "Z"}, RequestedAt: t3, ClearingSince: t3}
	if !reflect.DeepEqual(c.State(), want) {
		t.Fatalf("state = %+v", c.State())
	}
}

func TestEventsRobotsInsideAreNeverNilAndSortedByKey(t *testing.T) {
	c := clearing(t)
	_, _ = c.Cleared(t1)
	evs, _ := c.Revert(t2, nil)
	if got := evs[0].(closure.TrafficAreaClosureReverted).RobotsInside; got == nil || len(got) != 0 {
		t.Fatalf("revert with no robots = %#v", got)
	}
	d := clearing(t)
	evs, _ = d.Stall(t1, nil)
	if got := evs[0].(closure.TrafficAreaClearanceStalled).RobotsInside; got == nil || len(got) != 0 {
		t.Fatalf("stall with no robots = %#v", got)
	}
	in := []robot.ID{{Manufacturer: "B", SerialNumber: "1"}, {Manufacturer: "A", SerialNumber: "2"}, {Manufacturer: "A", SerialNumber: "1"}}
	e := clearing(t)
	evs, _ = e.Stall(t1, in)
	want := []robot.ID{{Manufacturer: "A", SerialNumber: "1"}, {Manufacturer: "A", SerialNumber: "2"}, {Manufacturer: "B", SerialNumber: "1"}}
	if !reflect.DeepEqual(evs[0].(closure.TrafficAreaClearanceStalled).RobotsInside, want) {
		t.Fatalf("robots = %v", evs[0])
	}
	if in[0].Manufacturer != "B" {
		t.Fatal("the caller's slice was sorted in place")
	}
}

func TestEventsDoNotShareTheHandoffsWithTheAggregate(t *testing.T) {
	c := clearing(t)
	evs, _ := c.Stall(t1, nil)
	evs[0].(closure.TrafficAreaClearanceStalled).HandoffPointIDs[0] = "Z"
	if !reflect.DeepEqual(c.HandoffPointIDs(), []string{"CLR1", "PK1"}) {
		t.Fatalf("an event aliases the aggregate: %v", c.HandoffPointIDs())
	}
	cl, _ := c.Cleared(t2)
	cl[0].(closure.TrafficAreaClosed).HandoffPointIDs[0] = "Z"
	re, _ := c.Reopen(t2)
	re[0].(closure.TrafficAreaReopened).HandoffPointIDs[0] = "Z"
	c2 := closed(t)
	rv, _ := c2.Revert(t2, nil)
	rv[0].(closure.TrafficAreaClosureReverted).HandoffPointIDs[0] = "Z"
	if !reflect.DeepEqual(c.HandoffPointIDs(), []string{"CLR1", "PK1"}) || !reflect.DeepEqual(c2.HandoffPointIDs(), []string{"CLR1", "PK1"}) {
		t.Fatal("an event aliases the aggregate")
	}
}

func TestStateIsADeepCopyAndRehydrateCopiesToo(t *testing.T) {
	c := clearing(t)
	s := c.State()
	s.HandoffPointIDs[0] = "Z"
	s.Reason = "changed"
	if !reflect.DeepEqual(c.HandoffPointIDs(), []string{"CLR1", "PK1"}) || c.Reason() != "maintenance" {
		t.Fatalf("State() shares memory with the aggregate: %+v", c.State())
	}
	c.HandoffPointIDs()[0] = "Z"
	if c.State().HandoffPointIDs[0] != "CLR1" {
		t.Fatal("HandoffPointIDs() shares memory with the aggregate")
	}
	in := closure.State{FleetID: "AMR1", AreaID: "HALL", Status: closure.StatusClearing, HandoffPointIDs: []string{"A"}}
	back := closure.Rehydrate(in)
	in.HandoffPointIDs[0] = "Z"
	if back.HandoffPointIDs()[0] != "A" {
		t.Fatal("Rehydrate keeps the caller's slice")
	}
	if got := closure.Rehydrate(closure.State{}).State().HandoffPointIDs; got == nil {
		t.Fatal("Rehydrate turns an absent list into nil")
	}
}

func TestRehydrateRoundTripsAndStoresUTC(t *testing.T) {
	local := time.FixedZone("BRT", -3*3600)
	s := closure.State{FleetID: "AMR1", AreaID: "HALL", ClosureID: "cl-1", Status: closure.StatusClosed, Reason: "x", MapVersion: "v1",
		HandoffPointIDs: []string{"A"}, RequestedAt: t0.In(local), ClearedAt: t1.In(local), ReopenedAt: t2.In(local), StalledAt: t2.In(local), ClearingSince: t1.In(local), Stalled: true}
	c := closure.Rehydrate(s)
	got := c.State()
	for name, ts := range map[string]time.Time{"requested": got.RequestedAt, "cleared": got.ClearedAt, "reopened": got.ReopenedAt, "stalled": got.StalledAt, "clearing since": got.ClearingSince} {
		if ts.Location() != time.UTC {
			t.Errorf("%s time not UTC: %v", name, ts.Location())
		}
	}
	s.RequestedAt, s.ClearedAt, s.ReopenedAt, s.StalledAt, s.ClearingSince = t0, t1, t2, t2, t1
	if !reflect.DeepEqual(got, s) {
		t.Fatalf("state = %+v, want %+v", got, s)
	}
	if !c.RequestedAt().Equal(t0) || !c.ClearedAt().Equal(t1) || !c.ReopenedAt().Equal(t2) || !c.StalledAt().Equal(t2) || !c.ClearingSince().Equal(t1) || !c.Stalled() {
		t.Fatal("an accessor disagrees with the state")
	}
}

func TestClearingSinceIsTheRequestAndThenTheLastRevert(t *testing.T) {
	c := clearing(t)
	if !c.ClearingSince().Equal(t0) {
		t.Fatalf("after a request ClearingSince = %v, want %v", c.ClearingSince(), t0)
	}
	_, _ = c.Stall(t1, []robot.ID{r("R1")})
	if !c.ClearingSince().Equal(t0) {
		t.Fatalf("a stall moved ClearingSince to %v", c.ClearingSince())
	}
	_, _ = c.Cleared(t1)
	if !c.ClearingSince().Equal(t0) {
		t.Fatalf("closing moved ClearingSince to %v", c.ClearingSince())
	}
	local := time.FixedZone("BRT", -3*3600)
	if _, err := c.Revert(t2.In(local), []robot.ID{r("R1")}); err != nil {
		t.Fatal(err)
	}
	if !c.ClearingSince().Equal(t2) || c.ClearingSince().Location() != time.UTC || !c.RequestedAt().Equal(t0) {
		t.Fatalf("a revert starts a new clearing period: since %v, requested %v", c.ClearingSince(), c.RequestedAt())
	}
	t3 := t2.Add(time.Minute)
	_, _ = c.Cleared(t3)
	if !c.ClearingSince().Equal(t2) {
		t.Fatalf("closing again moved ClearingSince to %v", c.ClearingSince())
	}
	_, _ = c.Reopen(t3.Add(time.Minute))
	if !c.ClearingSince().Equal(t2) {
		t.Fatalf("a reopening moved ClearingSince to %v: it stays as history", c.ClearingSince())
	}
	t4 := t3.Add(time.Hour)
	if _, err := c.Request("cl-2", "again", "v1", nil, t4); err != nil || !c.ClearingSince().Equal(t4) {
		t.Fatalf("a new request: since %v err %v", c.ClearingSince(), err)
	}
}

func TestARefusedRevertDoesNotMoveClearingSince(t *testing.T) {
	c := clearing(t)
	if _, err := c.Revert(t2, nil); err == nil || !c.ClearingSince().Equal(t0) {
		t.Fatalf("a revert on a CLEARING area: %v since %v", err, c.ClearingSince())
	}
}

// A delayed repeat of an old request must never close a reopened area again.
func TestRequestWithTheIdOfAReopenedClosureIsRefused(t *testing.T) {
	c := clearing(t)
	_, _ = c.Reopen(t1)
	before := c.State()
	evs, err := c.Request("cl-1", "maintenance", "v1", []string{"CLR1"}, t2)
	if !errors.Is(err, closure.ErrInvalidClosure) || evs != nil || !strings.Contains(err.Error(), "used and reopened") {
		t.Fatalf("request = %v %v", evs, err)
	}
	if !reflect.DeepEqual(c.State(), before) {
		t.Fatalf("a refused request changed the closure: %+v", c.State())
	}
	if _, err := c.Request("cl-2", "maintenance", "v1", nil, t2); err != nil || c.Status() != closure.StatusClearing {
		t.Fatalf("another id on the reopened area: %v, status %s", err, c.Status())
	}
}

// The refusal belongs to an OPEN area only: a closing area answers its own no-op even when the row carries a
// reopening time.
func TestTheReopenedIdRefusalDoesNotApplyToAClosingArea(t *testing.T) {
	for _, st := range []closure.Status{closure.StatusClearing, closure.StatusClosed} {
		c := closure.Rehydrate(closure.State{FleetID: "AMR1", AreaID: "HALL", ClosureID: "cl-1", Status: st, Reason: "x",
			MapVersion: "v1", RequestedAt: t0, ReopenedAt: t1})
		if evs, err := c.Request("cl-1", "x", "v1", nil, t2); err != nil || evs != nil {
			t.Fatalf("%s: request = %v %v", st, evs, err)
		}
	}
}

// An OPEN area that was never reopened with the same id (no closure yet, or a row without a reopening) takes it.
func TestRequestAcceptsTheSameIdOnAnOpenAreaThatWasNeverReopened(t *testing.T) {
	c := closure.Rehydrate(closure.State{FleetID: "AMR1", AreaID: "HALL", ClosureID: "cl-1", Status: closure.StatusOpen})
	if _, err := c.Request("cl-1", "x", "v1", nil, t2); err != nil || c.Status() != closure.StatusClearing {
		t.Fatalf("request = %v, status %s", err, c.Status())
	}
}
