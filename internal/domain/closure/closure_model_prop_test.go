package closure_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// mcZone is a non-UTC zone: the aggregate stores every time in UTC, the model converts on its own.
var mcZone = time.FixedZone("-03", -3*60*60)

// mcRobots are the robots a revert or a stall may name (unsorted on purpose).
var mcRobots = []robot.ID{{Manufacturer: "EMU", SerialNumber: "R2"}, {Manufacturer: "AAA", SerialNumber: "R9"},
	{Manufacturer: "EMU", SerialNumber: "R1"}, {Manufacturer: "EMU", SerialNumber: "R10"}}

// mcModel is the closure as a plain record: the status enum and the times, kept by the model's own rules
// (ADR 0008), never read back from the aggregate.
type mcModel struct {
	fleetID, areaID, closureID string
	status                     closure.Status
	reason, mapVersion         string
	handoffs                   []string
	requestedAt, clearedAt     time.Time
	reopenedAt, stalledAt      time.Time
	clearingSince              time.Time
	stalled                    bool
}

func (m mcModel) state() closure.State {
	return closure.State{FleetID: m.fleetID, AreaID: m.areaID, ClosureID: m.closureID, Status: m.status, Reason: m.reason,
		MapVersion: m.mapVersion, HandoffPointIDs: slices.Clone(m.handoffs), RequestedAt: m.requestedAt, ClearedAt: m.clearedAt,
		ReopenedAt: m.reopenedAt, StalledAt: m.stalledAt, ClearingSince: m.clearingSince, Stalled: m.stalled}
}

// mcHarness drives one AreaClosure and its model.
type mcHarness struct {
	c     *closure.AreaClosure
	m     mcModel
	clock time.Time
	// reverted labels a CLEARING period that a revert started (coverage only).
	reverted bool
}

func newMCHarness(t *rapid.T) *mcHarness {
	fleet := rapid.SampledFrom([]string{"AMR1", "AMR1", "AMR1", "AMR1", "AMR1", "AMR1", "AMR1", ""}).Draw(t, "fleet")
	area := rapid.SampledFrom([]string{"HALL", "HALL", "HALL", "HALL", "HALL", "HALL", "HALL", ""}).Draw(t, "area")
	return &mcHarness{c: closure.Open(fleet, area), clock: time.Date(2026, 12, 5, 5, 0, 0, 0, mcZone),
		m: mcModel{fleetID: fleet, areaID: area, status: closure.StatusOpen, handoffs: []string{}}}
}

// at draws the command time: the clock moves on by 0-2 minutes (equal times included), or the zero time.
func (h *mcHarness) at(t *rapid.T) time.Time {
	if rapid.IntRange(0, 9).Draw(t, "zeroTime") == 0 {
		return time.Time{}
	}
	h.clock = h.clock.Add(time.Duration(rapid.IntRange(0, 2).Draw(t, "advance")) * time.Minute)
	return h.clock
}

func (h *mcHarness) inside(t *rapid.T) ([]robot.ID, []robot.ID) {
	in := rapid.SliceOfN(rapid.SampledFrom(mcRobots), 0, 3).Draw(t, "inside")
	want := make([]robot.ID, len(in))
	copy(want, in)
	slices.SortFunc(want, func(a, b robot.ID) int {
		return strings.Compare(a.Manufacturer+"/"+a.SerialNumber, b.Manufacturer+"/"+b.SerialNumber)
	})
	return in, want
}

// expect checks one answer: the documented error, or none and exactly the predicted events. A refused or
// no-op command leaves the aggregate as it was, which the next check compares with the unchanged model.
func mcExpect(t *rapid.T, name string, evs []any, err, wantErr error, wantEvs []any) {
	switch {
	case wantErr != nil && !errors.Is(err, wantErr):
		t.Fatalf("%s = %v, want %v", name, err, wantErr)
	case wantErr != nil && len(evs) != 0:
		t.Fatalf("%s was refused but raised %v", name, evs)
	case wantErr == nil && err != nil:
		t.Fatalf("%s = %v, the model accepts it", name, err)
	case wantErr == nil && !reflect.DeepEqual(evs, wantEvs):
		t.Fatalf("%s raised %#v, want %#v", name, evs, wantEvs)
	}
	if wantErr != nil && errors.Is(wantErr, closure.ErrInvalidClosure) && errors.Is(err, closure.ErrAlreadyClosing) {
		t.Fatalf("%s answered ErrAlreadyClosing for an invalid request", name)
	}
	// The events are values: changing them must not reach the aggregate (the next check sees it).
	for _, e := range evs {
		mcScribble(e)
	}
}

func mcScribble(e any) {
	switch ev := e.(type) {
	case closure.TrafficAreaClosed:
		mcScribbleStrings(ev.HandoffPointIDs)
	case closure.TrafficAreaClosureReverted:
		mcScribbleStrings(ev.HandoffPointIDs)
	case closure.TrafficAreaReopened:
		mcScribbleStrings(ev.HandoffPointIDs)
	case closure.TrafficAreaClearanceStalled:
		mcScribbleStrings(ev.HandoffPointIDs)
	}
}

func mcScribbleStrings(s []string) {
	for i := range s {
		s[i] = "scribbled"
	}
}

// predictRequest is ADR 0008's answer to a request: the validation first, then the status rules.
// applied reports whether the closure changes.
func (h *mcHarness) predictRequest(id, reason, mapVersion string, at time.Time) (applied bool, err error) {
	switch {
	case h.m.fleetID == "", h.m.areaID == "", id == "", strings.TrimSpace(reason) == "",
		utf8.RuneCountInString(reason) > closure.MaxReasonLength, mapVersion == "", at.IsZero():
		return false, closure.ErrInvalidClosure
	case h.m.status != closure.StatusOpen && id == h.m.closureID:
		return false, nil
	case h.m.status != closure.StatusOpen:
		return false, closure.ErrAlreadyClosing
	case id == h.m.closureID && !h.m.reopenedAt.IsZero():
		return false, closure.ErrInvalidClosure
	}
	return true, nil
}

func (h *mcHarness) request(t *rapid.T) {
	id := rapid.SampledFrom([]string{"cl-1", "cl-1", "cl-2", "cl-3", ""}).Draw(t, "closureID")
	reason := rapid.SampledFrom([]string{"maintenance", "maintenance", "maintenance", "spill", "", " \t\n",
		strings.Repeat("é", closure.MaxReasonLength), strings.Repeat("é", closure.MaxReasonLength+1)}).Draw(t, "reason")
	mapVersion := rapid.SampledFrom([]string{"v1", "v1", "v1", "v2", ""}).Draw(t, "mapVersion")
	handoffs := rapid.SliceOfN(rapid.SampledFrom([]string{"PK2", "CLR1", "PK1", "PK1"}), -1, 4).Draw(t, "handoffs")
	at := h.at(t)
	hp := slices.Clone(handoffs) // the model's copy, sorted, never nil
	if hp == nil {
		hp = []string{}
	}
	slices.Sort(hp)
	applied, wantErr := h.predictRequest(id, reason, mapVersion, at)
	evs, err := h.c.Request(id, reason, mapVersion, handoffs, at)
	mcExpect(t, "Request", evs, err, wantErr, nil)
	mcScribbleStrings(handoffs) // the aggregate keeps its own copy
	if !applied {
		return
	}
	h.m = mcModel{fleetID: h.m.fleetID, areaID: h.m.areaID, closureID: id, status: closure.StatusClearing, reason: reason,
		mapVersion: mapVersion, handoffs: hp, requestedAt: at.UTC(), clearingSince: at.UTC()}
	h.reverted = false
}

func (h *mcHarness) cleared(t *rapid.T) {
	at := h.at(t)
	var wantErr error
	if h.m.status != closure.StatusClearing || at.IsZero() {
		wantErr = closure.ErrInvalidClosure
	}
	var want []any
	if wantErr == nil {
		want = []any{closure.TrafficAreaClosed{FleetID: h.m.fleetID, AreaID: h.m.areaID, ClosureID: h.m.closureID,
			MapVersion: h.m.mapVersion, HandoffPointIDs: slices.Clone(h.m.handoffs), ClosedAt: at.UTC()}}
	}
	evs, err := h.c.Cleared(at)
	mcExpect(t, "Cleared", evs, err, wantErr, want)
	if wantErr == nil {
		h.m.status, h.m.clearedAt, h.m.stalled = closure.StatusClosed, at.UTC(), false
	}
}

func (h *mcHarness) revert(t *rapid.T) {
	in, sorted := h.inside(t)
	at := h.at(t)
	var wantErr error
	if h.m.status != closure.StatusClosed || at.IsZero() {
		wantErr = closure.ErrInvalidClosure
	}
	var want []any
	if wantErr == nil {
		want = []any{closure.TrafficAreaClosureReverted{FleetID: h.m.fleetID, AreaID: h.m.areaID, ClosureID: h.m.closureID,
			MapVersion: h.m.mapVersion, HandoffPointIDs: slices.Clone(h.m.handoffs), RobotsInside: sorted, RevertedAt: at.UTC()}}
	}
	evs, err := h.c.Revert(at, in)
	mcExpect(t, "Revert", evs, err, wantErr, want)
	if wantErr == nil {
		h.m.status, h.m.stalled, h.m.stalledAt, h.m.clearingSince = closure.StatusClearing, false, time.Time{}, at.UTC()
		h.reverted = true
	}
}

func (h *mcHarness) reopen(t *rapid.T) {
	at := h.at(t)
	var wantErr error
	var want []any
	switch {
	case h.m.status == closure.StatusOpen: // a no-op, whatever the time
	case at.IsZero():
		wantErr = closure.ErrInvalidClosure
	default:
		want = []any{closure.TrafficAreaReopened{FleetID: h.m.fleetID, AreaID: h.m.areaID, ClosureID: h.m.closureID,
			MapVersion: h.m.mapVersion, HandoffPointIDs: slices.Clone(h.m.handoffs), ReopenedAt: at.UTC()}}
	}
	evs, err := h.c.Reopen(at)
	mcExpect(t, "Reopen", evs, err, wantErr, want)
	if want != nil {
		h.m.status, h.m.reopenedAt, h.m.stalled = closure.StatusOpen, at.UTC(), false
	}
}

func (h *mcHarness) stall(t *rapid.T) {
	in, sorted := h.inside(t)
	at := h.at(t)
	var wantErr error
	var want []any
	switch {
	case h.m.status != closure.StatusClearing || h.m.stalled: // a no-op the tick may call every second
	case at.IsZero():
		wantErr = closure.ErrInvalidClosure
	default:
		want = []any{closure.TrafficAreaClearanceStalled{FleetID: h.m.fleetID, AreaID: h.m.areaID, ClosureID: h.m.closureID,
			MapVersion: h.m.mapVersion, HandoffPointIDs: slices.Clone(h.m.handoffs), RobotsInside: sorted, StalledAt: at.UTC()}}
	}
	evs, err := h.c.Stall(at, in)
	mcExpect(t, "Stall", evs, err, wantErr, want)
	if want != nil {
		h.m.stalled, h.m.stalledAt = true, at.UTC()
	}
}

// check is the invariant: the aggregate is the model, its getters agree with its state, a rehydrated copy
// is the same closure, a stalled closure is CLEARING, and the handoffs a caller gets are a copy.
func (h *mcHarness) check(t *rapid.T) {
	s := h.c.State()
	if want := h.m.state(); !reflect.DeepEqual(s, want) {
		t.Fatalf("closure %+v, model %+v", s, want)
	}
	got := closure.State{FleetID: h.c.FleetID(), AreaID: h.c.AreaID(), ClosureID: h.c.ClosureID(), Status: h.c.Status(),
		Reason: h.c.Reason(), MapVersion: h.c.MapVersion(), HandoffPointIDs: h.c.HandoffPointIDs(), RequestedAt: h.c.RequestedAt(),
		ClearedAt: h.c.ClearedAt(), ReopenedAt: h.c.ReopenedAt(), StalledAt: h.c.StalledAt(), ClearingSince: h.c.ClearingSince(),
		Stalled: h.c.Stalled()}
	if !reflect.DeepEqual(got, s) {
		t.Fatalf("getters %+v disagree with State %+v", got, s)
	}
	if back := closure.Rehydrate(s).State(); !reflect.DeepEqual(back, s) {
		t.Fatalf("Rehydrate(State()) = %+v, want %+v", back, s)
	}
	if s.Stalled && s.Status != closure.StatusClearing {
		t.Fatalf("a %s closure is stalled", s.Status)
	}
	mcScribbleStrings(h.c.HandoffPointIDs())
	s.HandoffPointIDs = append(s.HandoffPointIDs, "scribbled")
	if !slices.Equal(h.c.HandoffPointIDs(), h.m.handoffs) {
		t.Fatalf("a caller's copy of the handoffs changed the aggregate: %v", h.c.HandoffPointIDs())
	}
}

func (h *mcHarness) labels() []string {
	switch {
	case h.m.stalled:
		return []string{"CLEARING", "STALLED"}
	case h.m.status == closure.StatusOpen && !h.m.reopenedAt.IsZero():
		return []string{"REOPENED"}
	case h.m.status == closure.StatusClearing && h.reverted:
		return []string{"CLEARING", "REVERTED"}
	}
	return []string{string(h.m.status)}
}

func runClosureModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(rt *rapid.T) {
		h := newMCHarness(rt)
		cov.repeat(rt, map[string]func(*rapid.T){
			"request": h.request, "cleared": h.cleared, "revert": h.revert, "reopen": h.reopen, "stall": h.stall,
		}, h.check, h.labels)
	})
}

// TestAreaClosureModelProp: random Request / Cleared / Revert / Reopen / Stall commands, with invalid
// arguments, zero times and every status, keep the AreaClosure equal to an independent record model
// (ADR 0008): OPEN -> CLEARING -> CLOSED -> CLEARING (revert) and back to OPEN by reopening; a refused
// command names its documented error and changes nothing; every fact carries exactly the model's fields.
func TestAreaClosureModelProp(t *testing.T) { runClosureModel(t, nil) }

// TestAreaClosureModelPropCoverage: the generators reach every status, a stall and a revert, and run every
// command, at rapid's default 100 checks (gremlins runs it at that count too).
func TestAreaClosureModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runClosureModel(t, cov)
	cov.require(t, "CLEARING", "CLOSED", "STALLED", "REVERTED", "REOPENED")
}
