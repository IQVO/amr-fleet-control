package mission_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/IQVO/amr-fleet-control/internal/domain/mission"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// pbtLegHarness fires random commands, with valid and invalid arguments, at a leg and checks every
// answer against an independent status model: a refused command changes nothing and names its cause,
// a successful one moves the model, the events match the command, the update id only grows, a
// rehydrated copy is the same mission, and an ended leg never moves again.
type pbtLegHarness struct {
	m      *mission.Mission
	status mission.Status // the model
	clock  time.Time
	last   mission.State // the state before the command in flight
	routed bool          // Assign succeeded once: the leg has a route
}

func (h *pbtLegHarness) at() time.Time {
	h.clock = h.clock.Add(time.Second)
	return h.clock
}

func (h *pbtLegHarness) holdsRobot() bool {
	return h.status == mission.Assigned || h.status == mission.PickedUp || h.status == mission.CancelRequested
}

func (h *pbtLegHarness) open() bool { return h.status == mission.Queued || h.holdsRobot() }

// run executes one command: wantErr nil means the model says it succeeds. A refusal must wrap wantErr
// and leave the state untouched; a success must not fail. It returns whether the command was applied.
func (h *pbtLegHarness) run(t *rapid.T, name string, wantErr error, cmd func() error) bool {
	h.last = h.m.State()
	err := cmd()
	if wantErr == nil {
		if err != nil {
			t.Fatalf("%s on a %s leg failed: %v", name, h.status, err)
		}
		return true
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("%s on a %s leg = %v, want %v", name, h.status, err, wantErr)
	}
	if after := h.m.State(); !reflect.DeepEqual(h.last, after) {
		t.Fatalf("%s was refused (%v) but changed the leg: %+v -> %+v", name, err, h.last, after)
	}
	return false
}

// events asserts the command raised exactly the wanted event types, in order.
func pbtEvents(t *rapid.T, name string, got []any, want ...any) {
	if len(got) != len(want) {
		t.Fatalf("%s raised %d events %v, want %d", name, len(got), got, len(want))
	}
	for i := range want {
		if reflect.TypeOf(got[i]) != reflect.TypeOf(want[i]) {
			t.Fatalf("%s raised %T, want %T", name, got[i], want[i])
		}
	}
}

func pbtRouteVariant(kind string) []mission.Step {
	r := legRoute()
	switch kind {
	case "noPick":
		r[4].Action = ""
	case "dropFirst":
		r[4].Action, r[7].Action = mission.ActionDrop, mission.ActionPick
	case "dupNode":
		r[5].Node = r[4].Node
	case "wrongPickNode":
		r[4].Node = "ZZ"
	case "short":
		r = r[:1]
	}
	return r
}

func (h *pbtLegHarness) assign(t *rapid.T) {
	kind := rapid.SampledFrom([]string{"good", "good", "noPick", "dropFirst", "dupNode", "wrongPickNode", "short"}).Draw(t, "route")
	baseEnd := rapid.IntRange(-1, 9).Draw(t, "baseEnd")
	who := rapid.SampledFrom([]robot.ID{r1, {}}).Draw(t, "robot")
	route, at := pbtRouteVariant(kind), h.at()
	var want error
	switch {
	case h.status != mission.Queued:
		want = mission.ErrInvalidTransition
	case who.IsZero() || kind != "good" || baseEnd < 0 || baseEnd >= len(route):
		want = mission.ErrInvalidMission
	}
	var ev []any
	if h.run(t, "Assign", want, func() (err error) { ev, err = h.m.Assign(who, route, baseEnd, at); return err }) {
		pbtEvents(t, "Assign", ev, mission.LegAssigned{})
		h.status, h.routed = mission.Assigned, true
		if s := h.m.State(); s.Robot != who || s.BaseEnd != baseEnd || s.Reached != 0 || s.UpdateID != 0 || !s.AssignedAt.Equal(at) {
			t.Fatalf("Assign left %+v", s)
		}
	}
}

func (h *pbtLegHarness) extend(t *rapid.T) {
	s := h.m.State()
	end := rapid.IntRange(-1, max(len(s.Route), 1)).Draw(t, "newEnd")
	var want error
	switch {
	case h.status != mission.Assigned && h.status != mission.PickedUp:
		want = mission.ErrInvalidTransition
	case end <= s.BaseEnd || end >= len(s.Route):
		want = mission.ErrInvalidMission
	}
	if h.run(t, "Extend", want, func() error { return h.m.Extend(end) }) {
		if a := h.m.State(); a.OrderStart != s.BaseEnd || a.BaseEnd != end || a.UpdateID != s.UpdateID+1 || a.Sent || a.Resends != 0 {
			t.Fatalf("Extend %d -> %d left %+v", s.BaseEnd, end, a)
		}
	}
}

// pbtTail builds the re-route a variant names from the current route.
func pbtTail(kind string, route []mission.Step, baseEnd int) []mission.Step {
	tail := append([]mission.Step(nil), route[baseEnd:]...)
	tail[0].Edge = ""
	switch kind {
	case "detour":
		det := []mission.Step{tail[0], {Node: "X1", Edge: "d1"}, {Node: tail[0].Node, Edge: "d2"}}
		return append(det, tail[1:]...)
	case "empty":
		return nil
	case "wrongStart":
		tail[0].Node = "ZZ"
	case "edgeOnFirst":
		tail[0].Edge = "e"
	case "secondPick":
		tail[len(tail)-1].Action = mission.ActionPick
	}
	return tail
}

// rerouteWant is the model's answer to a re-route of the named variant with a tail of tailLen steps.
func (h *pbtLegHarness) rerouteWant(kind string, tailLen int) error {
	if h.status != mission.Assigned && h.status != mission.PickedUp {
		return mission.ErrInvalidTransition
	}
	switch kind {
	case "empty", "wrongStart", "edgeOnFirst":
		return mission.ErrInvalidMission
	case "secondPick":
		if tailLen > 1 { // the first tail step is the base end, which keeps its own action
			return mission.ErrInvalidMission
		}
	}
	return nil
}

func (h *pbtLegHarness) reroute(t *rapid.T) {
	kind := rapid.SampledFrom([]string{"same", "detour", "empty", "wrongStart", "edgeOnFirst", "secondPick"}).Draw(t, "tail")
	s := h.m.State()
	route := s.Route
	if len(route) == 0 { // a queued leg has no route yet: any tail must be refused as a wrong transition
		route = legRoute()[:1]
	}
	tail := pbtTail(kind, route, s.BaseEnd)
	want := h.rerouteWant(kind, len(tail))
	if h.run(t, "Reroute", want, func() error { return h.m.Reroute(tail) }) {
		a := h.m.State()
		if !slices.Equal(a.Route[:s.BaseEnd+1], s.Route[:s.BaseEnd+1]) || a.BaseEnd != s.BaseEnd || a.OrderStart != s.BaseEnd ||
			a.UpdateID != s.UpdateID+1 || a.Sent || a.Resends != 0 {
			t.Fatalf("Reroute %s changed the released base or the bookkeeping: %+v -> %+v", kind, s, a)
		}
	}
}

func (h *pbtLegHarness) progress(t *rapid.T) {
	s := h.m.State()
	idx := rapid.IntRange(-1, max(s.BaseEnd, 0)+1).Draw(t, "index") // around the released base, where the rules bite
	var want error
	switch {
	case !h.holdsRobot():
		want = mission.ErrInvalidTransition
	case idx < 0 || idx > s.BaseEnd:
		want = mission.ErrInvalidMission
	}
	if h.run(t, "Progress", want, func() error { return h.m.Progress(idx) }) {
		if a := h.m.State(); a.Reached != max(s.Reached, idx) {
			t.Fatalf("Progress(%d): reached %d -> %d", idx, s.Reached, a.Reached)
		}
	}
}

func (h *pbtLegHarness) pickUp(t *rapid.T) {
	at := h.at()
	var want error
	if h.status != mission.Assigned {
		want = mission.ErrInvalidTransition
	}
	var ev []any
	if h.run(t, "PickUp", want, func() (err error) { ev, err = h.m.PickUp(at, at); return err }) {
		pbtEvents(t, "PickUp", ev, mission.ContainerPickedUp{})
		h.status = mission.PickedUp
		if !h.m.PickedUpAt().Equal(at) {
			t.Fatal("PickedUpAt is not the pick-up time")
		}
	}
}

func (h *pbtLegHarness) complete(t *rapid.T) {
	at := h.at()
	var want error
	if h.status != mission.PickedUp {
		want = mission.ErrInvalidTransition
	}
	var ev []any
	if h.run(t, "Complete", want, func() (err error) { ev, err = h.m.Complete(at, at); return err }) {
		pbtEvents(t, "Complete", ev, mission.LegCompleted{})
		h.status = mission.Done
		h.checkEnded(t, at, "")
	}
}

func (h *pbtLegHarness) fail(t *rapid.T) {
	reason := rapid.SampledFrom([]mission.Reason{mission.ReasonRobotBlocked, mission.ReasonRobotFault, mission.ReasonRobotOffline,
		mission.ReasonOrderRejected, mission.ReasonPickFailed, mission.ReasonDropFailed, mission.ReasonMapVersionRetired,
		mission.ReasonCancelled, "", "WHY"}).Draw(t, "reason")
	at, onRobot := h.at(), h.status == mission.PickedUp
	var want error
	switch {
	case !h.open():
		want = mission.ErrLegEnded
	case reason == mission.ReasonCancelled || reason == "" || reason == "WHY":
		want = mission.ErrInvalidMission
	}
	var ev []any
	if h.run(t, "Fail", want, func() (err error) { ev, err = h.m.Fail(reason, "err", at); return err }) {
		pbtEvents(t, "Fail", ev, mission.LegFailed{})
		if f := ev[0].(mission.LegFailed); f.Reason != reason || f.ContainerOnRobot != onRobot || f.RobotError != "err" {
			t.Fatalf("Fail raised %+v for reason %s, onRobot %v", f, reason, onRobot)
		}
		h.status = mission.Failed
		h.checkEnded(t, at, reason)
	}
}

func (h *pbtLegHarness) requestCancel(t *rapid.T) {
	at, was := h.at(), h.status
	var want error
	switch was {
	case mission.PickedUp:
		want = mission.ErrNotCancellable
	case mission.Done, mission.Failed, mission.Cancelled:
		want = mission.ErrLegEnded
	}
	var done bool
	var ev []any
	if !h.run(t, "RequestCancel", want, func() (err error) { done, ev, err = h.m.RequestCancel(at); return err }) {
		return
	}
	switch was {
	case mission.Queued:
		pbtEvents(t, "RequestCancel", ev, mission.LegFailed{})
		if !done {
			t.Fatal("cancelling a queued leg did not end it")
		}
		h.status = mission.Cancelled
		h.checkEnded(t, at, mission.ReasonCancelled)
	case mission.Assigned:
		pbtEvents(t, "RequestCancel", ev)
		h.status = mission.CancelRequested
		if done || h.m.Resends() != 0 || !h.m.SentAt().Equal(at) {
			t.Fatalf("cancel of an assigned leg: done %v resends %d sentAt %v", done, h.m.Resends(), h.m.SentAt())
		}
	default: // a repeated request is a no-op
		pbtEvents(t, "RequestCancel", ev)
		if done {
			t.Fatal("a repeated cancel request ended the leg")
		}
	}
}

func (h *pbtLegHarness) confirmCancel(t *rapid.T) {
	on, at := rapid.Bool().Draw(t, "onRobot"), h.at()
	var want error
	if h.status != mission.CancelRequested {
		want = mission.ErrInvalidTransition
	}
	var ev []any
	if h.run(t, "ConfirmCancel", want, func() (err error) { ev, err = h.m.ConfirmCancel(on, at); return err }) {
		pbtEvents(t, "ConfirmCancel", ev, mission.LegFailed{})
		if f := ev[0].(mission.LegFailed); f.Reason != mission.ReasonCancelled || f.ContainerOnRobot != on {
			t.Fatalf("ConfirmCancel raised %+v", f)
		}
		h.status = mission.Cancelled
		h.checkEnded(t, at, mission.ReasonCancelled)
	}
}

// checkEnded: an outcome stamps the end time and the reason; an ended leg holds no robot.
func (h *pbtLegHarness) checkEnded(t *rapid.T, at time.Time, reason mission.Reason) {
	if h.m.Open() || h.m.Active() || !h.m.EndedAt().Equal(at) || h.m.Reason() != reason {
		t.Fatalf("ended leg: open %v active %v endedAt %v reason %q", h.m.Open(), h.m.Active(), h.m.EndedAt(), h.m.Reason())
	}
}

// markSent, resent and seen are bookkeeping with no guard: they must never refuse and must keep the
// acknowledgement arithmetic (Unacknowledged = sent and not yet seen) right.
func (h *pbtLegHarness) markSent(t *rapid.T) { h.m.MarkSent(h.at()) }

func (h *pbtLegHarness) resent(t *rapid.T) {
	before := h.m.Resends()
	h.m.Resent(h.at())
	if h.m.Resends() != before+1 {
		t.Fatalf("Resent: %d -> %d", before, h.m.Resends())
	}
}

func (h *pbtLegHarness) seen(t *rapid.T) {
	id := uint32(rapid.IntRange(0, 6).Draw(t, "updateID"))
	before := h.m.State().SeenUpdate
	h.m.Seen(id)
	if got := h.m.State().SeenUpdate; got != max(before, int64(id)) {
		t.Fatalf("Seen(%d): %d -> %d", id, before, got)
	}
}

// check holds after every command.
func (h *pbtLegHarness) check(t *rapid.T) {
	s := h.m.State()
	if s.Status != h.status || h.m.Open() != h.open() || h.m.Active() != h.holdsRobot() {
		t.Fatalf("status %s open %v active %v, model %s", s.Status, h.m.Open(), h.m.Active(), h.status)
	}
	if want := h.holdsRobot() && s.Sent && s.SeenUpdate < int64(s.UpdateID); h.m.Unacknowledged() != want {
		t.Fatalf("Unacknowledged = %v, want %v (%+v)", h.m.Unacknowledged(), want, s)
	}
	if !reflect.DeepEqual(mission.Rehydrate(s).State(), s) {
		t.Fatalf("State does not round-trip through Rehydrate: %+v", s)
	}
	if (len(s.Route) > 0) != h.routed {
		t.Fatalf("route %v, but assigned = %v", s.Route, h.routed)
	}
	if h.routed {
		h.checkRoute(t, s)
	}
}

// checkRoute: the released base is inside the route, the robot reached nothing beyond it, the steps
// chain, and the leg's pick comes before its drop on the nodes the leg names.
func (h *pbtLegHarness) checkRoute(t *rapid.T, s mission.State) {
	if s.BaseEnd < 0 || s.BaseEnd >= len(s.Route) || s.Reached < 0 || s.Reached > s.BaseEnd || s.OrderStart > s.BaseEnd {
		t.Fatalf("base %d reached %d orderStart %d of %d steps", s.BaseEnd, s.Reached, s.OrderStart, len(s.Route))
	}
	pick, drop := pbtActions(t, s.Route)
	if pick < 0 || drop <= pick || s.Route[pick].Node != s.PickupNode || s.Route[drop].Node != s.DropNode {
		t.Fatalf("route does not carry the leg: pick %d drop %d of %+v", pick, drop, s.Route)
	}
}

// pbtActions checks the steps chain and returns the indexes of the pick and the drop (-1 when absent).
func pbtActions(t *rapid.T, route []mission.Step) (pick, drop int) {
	pick, drop = -1, -1
	for i, st := range route {
		if st.Node == "" || (i == 0) != (st.Edge == "") || (i > 0 && st.Node == route[i-1].Node) {
			t.Fatalf("step %d does not chain: %+v", i, route)
		}
		switch st.Action {
		case mission.ActionPick:
			pick = i
		case mission.ActionDrop:
			drop = i
		}
	}
	return pick, drop
}

// TestLegLifecycleMatchesTheModelProp: random commands against a freshly accepted leg follow the
// documented lifecycle (QUEUED -> ASSIGNED -> PICKED_UP -> DONE, FAILED or CANCELLED via
// CANCEL_REQUESTED), refuse everything else without side effect, and keep the order bookkeeping sound.
func TestLegLifecycleMatchesTheModelProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		h := &pbtLegHarness{m: mustLeg(t), status: mission.Queued, clock: t0}
		rt.Repeat(map[string]func(*rapid.T){
			"assign": h.assign, "extend": h.extend, "reroute": h.reroute, "progress": h.progress, "pickUp": h.pickUp,
			"complete": h.complete, "fail": h.fail, "requestCancel": h.requestCancel, "confirmCancel": h.confirmCancel,
			"markSent": h.markSent, "resent": h.resent, "seen": h.seen, "": h.check,
		})
	})
}
