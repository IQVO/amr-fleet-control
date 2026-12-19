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

// mmModel is a mission as a plain record, kept by the lifecycle and the order bookkeeping rules
// (responsibilities 3 and 6, decisions D16/D17), never read back from the aggregate.
type mmModel struct {
	id, mapVersion                         string
	kind                                   mission.Kind
	status                                 mission.Status
	spec                                   mission.LegSpec
	robot                                  robot.ID
	route                                  []mission.Step
	baseEnd, reached, orderStart           int
	updateID                               uint32
	sent                                   bool
	resends                                int
	seenUpdate                             int64
	sentAt                                 time.Time
	reason                                 mission.Reason
	robotError                             string
	seq                                    int64
	acceptedAt, assignedAt, pickedUp, ends time.Time
}

func (m mmModel) state() mission.State {
	return mission.State{ID: m.id, Kind: m.kind, Status: m.status, MapVersion: m.mapVersion, ContainerID: m.spec.ContainerID,
		From: m.spec.From, To: m.spec.To, PickupNode: m.spec.PickupNode, DropNode: m.spec.DropNode, Reference: m.spec.Reference,
		Robot: m.robot, Route: slices.Clone(m.route), BaseEnd: m.baseEnd, Reached: m.reached, OrderStart: m.orderStart,
		UpdateID: m.updateID, Sent: m.sent, Resends: m.resends, SeenUpdate: m.seenUpdate, SentAt: m.sentAt, Reason: m.reason,
		RobotError: m.robotError, Seq: m.seq, AcceptedAt: m.acceptedAt, AssignedAt: m.assignedAt, PickedUpAt: m.pickedUp, EndedAt: m.ends}
}

func (m mmModel) holdsRobot() bool {
	return m.status == mission.Assigned || m.status == mission.PickedUp || m.status == mission.CancelRequested
}

func (m mmModel) open() bool { return m.status == mission.Queued || m.holdsRobot() }

// movable: a re-route or an extension may change the order (CANCEL_REQUESTED may not, Task 5 review).
func (m mmModel) movable() bool { return m.status == mission.Assigned || m.status == mission.PickedUp }

// mmChargeRoute drives P1 to the charger CH1 and charges there; mmParkRoute drives P1 to the parking P2.
func mmChargeRoute() []mission.Step {
	return []mission.Step{{Node: "P1"}, {Node: "A", Edge: "P1-A"}, {Node: "B", Edge: "A-B"}, {Node: "C", Edge: "B-C"},
		{Node: "D", Edge: "C-D"}, {Node: "CH1", Edge: "CH1-D", Action: mission.ActionCharge}}
}

func mmParkRoute() []mission.Step {
	return []mission.Step{{Node: "P1"}, {Node: "A", Edge: "P1-A"}, {Node: "B", Edge: "A-B"}, {Node: "P2", Edge: "P2-B"}}
}

// mmHarness drives one mission (a leg, or a CHARGE / PARK run) and its model.
type mmHarness struct {
	m         *mission.Mission
	mod       mmModel
	clock     time.Time
	wasPicked bool // coverage label: the leg was picked up before it ended
}

func newMMHarness(t *testing.T, rt *rapid.T) *mmHarness {
	kind := rapid.SampledFrom([]mission.Kind{mission.Leg, mission.Leg, mission.Charge, mission.Park}).Draw(rt, "kind")
	h := &mmHarness{clock: t0}
	if kind == mission.Leg {
		h.m = mustLeg(t)
		sp := legSpec()
		h.mod = mmModel{id: sp.ID, mapVersion: sp.MapVersion, kind: kind, status: mission.Queued, spec: sp, seenUpdate: -1, acceptedAt: sp.At}
		return h
	}
	route := mmParkRoute()
	if kind == mission.Charge {
		route = mmChargeRoute()
	}
	baseEnd := rapid.IntRange(0, len(route)-1).Draw(rt, "baseEnd")
	m, err := mission.NewInternal(kind, "run-1", "v1", r1, route, baseEnd, t0)
	if err != nil {
		rt.Fatalf("NewInternal(%s) = %v", kind, err)
	}
	h.m = m
	h.mod = mmModel{id: "run-1", mapVersion: "v1", kind: kind, status: mission.Assigned, robot: r1, route: route, baseEnd: baseEnd,
		seenUpdate: -1, acceptedAt: t0, assignedAt: t0}
	return h
}

func (h *mmHarness) at() time.Time {
	h.clock = h.clock.Add(time.Second)
	return h.clock
}

// mmExpect checks one answer: the documented error, or none and exactly the predicted events. A refused
// command leaves the mission as it was, which the next check compares with the unchanged model.
func mmExpect(t *rapid.T, name string, evs []any, err, wantErr error, wantEvs []any) {
	switch {
	case wantErr != nil && !errors.Is(err, wantErr):
		t.Fatalf("%s = %v, want %v", name, err, wantErr)
	case wantErr != nil && evs != nil:
		t.Fatalf("%s was refused but raised %v", name, evs)
	case wantErr == nil && err != nil:
		t.Fatalf("%s = %v, the model accepts it", name, err)
	case wantErr == nil && !reflect.DeepEqual(evs, wantEvs):
		t.Fatalf("%s raised %#v, want %#v", name, evs, wantEvs)
	}
}

// mmVariant names a route Assign is given: only "good" carries the leg.
func mmVariant(kind string) []mission.Step {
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
	case "charge":
		r[7].Action = mission.ActionCharge
	case "short":
		r = r[:1]
	}
	return r
}

func (h *mmHarness) assign(t *rapid.T) {
	kind := rapid.SampledFrom([]string{"good", "good", "good", "noPick", "dropFirst", "dupNode", "wrongPickNode", "charge", "short"}).Draw(t, "route")
	baseEnd := rapid.IntRange(-1, 8).Draw(t, "baseEnd")
	who := rapid.SampledFrom([]robot.ID{r1, r1, r1, {}}).Draw(t, "robot")
	h.assignWith(t, kind, baseEnd, who)
}

func (h *mmHarness) assignWith(t *rapid.T, kind string, baseEnd int, who robot.ID) {
	route, at := mmVariant(kind), h.at()
	var wantErr error
	switch {
	case h.mod.kind != mission.Leg || h.mod.status != mission.Queued:
		wantErr = mission.ErrInvalidTransition
	case who.IsZero() || kind != "good" || baseEnd < 0 || baseEnd >= len(route):
		wantErr = mission.ErrInvalidMission
	}
	var want []any
	if wantErr == nil {
		sp := h.mod.spec
		want = []any{mission.LegAssigned{LegID: sp.ID, ContainerID: sp.ContainerID, From: sp.From, To: sp.To, Reference: sp.Reference,
			Robot: who, MapVersion: sp.MapVersion, At: at}}
	}
	evs, err := h.m.Assign(who, route, baseEnd, at)
	mmExpect(t, "Assign", evs, err, wantErr, want)
	for i := range route { // the mission keeps its own copy of the route
		route[i].Node = "scribbled"
	}
	if wantErr == nil {
		h.mod.robot, h.mod.status, h.mod.assignedAt = who, mission.Assigned, at
		h.mod.route, h.mod.baseEnd, h.mod.reached, h.mod.orderStart, h.mod.updateID, h.mod.sent = mmVariant(kind), baseEnd, 0, 0, 0, false
	}
}

// release starts a new order message: one more orderUpdateId, not yet sent, no resend counted.
func (h *mmHarness) release(orderStart int) {
	h.mod.orderStart = orderStart
	h.mod.updateID++
	h.mod.sent, h.mod.resends = false, 0
}

func (h *mmHarness) extend(t *rapid.T) {
	end := rapid.IntRange(-1, max(len(h.mod.route), 1)).Draw(t, "newEnd")
	var wantErr error
	switch {
	case !h.mod.movable():
		wantErr = mission.ErrInvalidTransition
	case end <= h.mod.baseEnd || end >= len(h.mod.route):
		wantErr = mission.ErrInvalidMission
	}
	err := h.m.Extend(end)
	mmExpect(t, "Extend", nil, err, wantErr, nil)
	if wantErr == nil {
		h.release(h.mod.baseEnd)
		h.mod.baseEnd = end
	}
}

// mmTail builds the re-route a variant names from the model's route.
func mmTail(kind string, route []mission.Step, baseEnd int) []mission.Step {
	if len(route) == 0 { // a queued leg has no route yet: any tail must be refused as a wrong transition
		route, baseEnd = legRoute()[:1], 0
	}
	tail := slices.Clone(route[baseEnd:])
	tail[0].Edge = ""
	switch kind {
	case "detour":
		via := "X1" // a detour out to a side node and back, never through the node it starts from
		if tail[0].Node == via {
			via = "X2"
		}
		det := []mission.Step{tail[0], {Node: via, Edge: "d1"}, {Node: tail[0].Node, Edge: "d2"}}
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

// rerouteWant is the model's answer to a re-route variant; rest is the number of route steps from the
// base end on (the tail the variant starts from).
func (h *mmHarness) rerouteWant(kind string, rest int) error {
	if !h.mod.movable() {
		return mission.ErrInvalidTransition
	}
	switch kind {
	case "empty", "wrongStart", "edgeOnFirst":
		return mission.ErrInvalidMission
	case "secondPick":
		if rest > 1 { // the first tail step is the base end, which keeps its own action
			return mission.ErrInvalidMission
		}
	case "detour":
		if h.mod.kind == mission.Charge && rest == 1 { // a charge run must end on the charger, charging
			return mission.ErrInvalidMission
		}
	}
	return nil
}

func (h *mmHarness) reroute(t *rapid.T) {
	kind := rapid.SampledFrom([]string{"same", "detour", "detour", "empty", "wrongStart", "edgeOnFirst", "secondPick"}).Draw(t, "tail")
	tail := mmTail(kind, h.mod.route, h.mod.baseEnd)
	wantErr := h.rerouteWant(kind, len(h.mod.route)-h.mod.baseEnd)
	err := h.m.Reroute(tail)
	mmExpect(t, "Reroute", nil, err, wantErr, nil)
	if wantErr == nil {
		b := h.mod.baseEnd
		h.mod.route = slices.Concat(h.mod.route[:b+1], tail[1:]) // the released base never changes
		h.release(b)
	}
}

func (h *mmHarness) progress(t *rapid.T) {
	idx := rapid.IntRange(-1, max(h.mod.baseEnd, 0)+1).Draw(t, "index") // around the released base, where the rules bite
	var wantErr error
	switch {
	case !h.mod.holdsRobot():
		wantErr = mission.ErrInvalidTransition
	case idx < 0 || idx > h.mod.baseEnd:
		wantErr = mission.ErrInvalidMission
	}
	err := h.m.Progress(idx)
	mmExpect(t, "Progress", nil, err, wantErr, nil)
	if wantErr == nil {
		h.mod.reached = max(h.mod.reached, idx)
	}
}

func (h *mmHarness) pickUp(t *rapid.T) {
	at := h.at()
	robotAt := at.Add(time.Hour)
	var wantErr error
	var want []any
	if h.mod.kind != mission.Leg || h.mod.status != mission.Assigned {
		wantErr = mission.ErrInvalidTransition
	} else {
		sp := h.mod.spec
		want = []any{mission.ContainerPickedUp{LegID: sp.ID, ContainerID: sp.ContainerID, From: sp.From, Reference: sp.Reference,
			Robot: h.mod.robot, At: at, RobotTime: robotAt}}
	}
	evs, err := h.m.PickUp(at, robotAt)
	mmExpect(t, "PickUp", evs, err, wantErr, want)
	if wantErr == nil {
		h.mod.status, h.mod.pickedUp, h.wasPicked = mission.PickedUp, at, true
	}
}

func (h *mmHarness) complete(t *rapid.T) {
	at := h.at()
	robotAt := at.Add(time.Hour)
	var wantErr error
	var want []any
	switch {
	case h.mod.kind == mission.Leg && h.mod.status == mission.PickedUp:
		sp := h.mod.spec
		want = []any{mission.LegCompleted{LegID: sp.ID, ContainerID: sp.ContainerID, To: sp.To, Reference: sp.Reference,
			Robot: h.mod.robot, At: at, RobotTime: robotAt}}
	case h.mod.kind != mission.Leg && h.mod.status == mission.Assigned: // an internal run ends silently
	default:
		wantErr = mission.ErrInvalidTransition
	}
	evs, err := h.m.Complete(at, robotAt)
	mmExpect(t, "Complete", evs, err, wantErr, want)
	if wantErr == nil {
		h.mod.status, h.mod.ends = mission.Done, at
	}
}

// legFailed is the model's LegFailed for the leg's current fields.
func (h *mmHarness) legFailed(onRobot bool, at time.Time) mission.LegFailed {
	sp := h.mod.spec
	return mission.LegFailed{LegID: sp.ID, ContainerID: sp.ContainerID, From: sp.From, To: sp.To, Reference: sp.Reference,
		Robot: h.mod.robot, Reason: h.mod.reason, RobotError: h.mod.robotError, ContainerOnRobot: onRobot, At: at}
}

func (h *mmHarness) fail(t *rapid.T) {
	reason := rapid.SampledFrom([]mission.Reason{mission.ReasonRobotBlocked, mission.ReasonRobotFault, mission.ReasonRobotOffline,
		mission.ReasonOrderRejected, mission.ReasonPickFailed, mission.ReasonDropFailed, mission.ReasonMapVersionRetired,
		mission.ReasonCancelled, "", "WHY"}).Draw(t, "reason")
	robotErr := rapid.SampledFrom([]string{"", "E-17"}).Draw(t, "robotError")
	at, onRobot := h.at(), h.mod.status == mission.PickedUp
	var wantErr error
	switch {
	case !h.mod.open():
		wantErr = mission.ErrLegEnded
	case reason == mission.ReasonCancelled || reason == "" || reason == "WHY":
		wantErr = mission.ErrInvalidMission
	}
	if wantErr == nil {
		h.mod.reason, h.mod.robotError = reason, robotErr
	}
	var want []any
	if wantErr == nil && h.mod.kind == mission.Leg {
		want = []any{h.legFailed(onRobot, at)}
	}
	evs, err := h.m.Fail(reason, robotErr, at)
	mmExpect(t, "Fail", evs, err, wantErr, want)
	if wantErr == nil {
		h.mod.status, h.mod.ends = mission.Failed, at
	}
}

func (h *mmHarness) requestCancel(t *rapid.T) {
	at, was := h.at(), h.mod.status
	var wantErr error
	var want []any
	wantDone := false
	switch {
	case h.mod.kind != mission.Leg:
		wantErr = mission.ErrInvalidTransition
	case was == mission.PickedUp:
		wantErr = mission.ErrNotCancellable
	case was == mission.Done || was == mission.Failed || was == mission.Cancelled:
		wantErr = mission.ErrLegEnded
	case was == mission.Queued:
		h.mod.reason = mission.ReasonCancelled
		want, wantDone = []any{h.legFailed(false, at)}, true
	}
	done, evs, err := h.m.RequestCancel(at)
	mmExpect(t, "RequestCancel", evs, err, wantErr, want)
	if done != wantDone {
		t.Fatalf("RequestCancel on a %s %s mission: done %v, want %v", was, h.mod.kind, done, wantDone)
	}
	switch {
	case wantErr != nil:
	case was == mission.Queued:
		h.mod.status, h.mod.ends = mission.Cancelled, at
	case was == mission.Assigned: // from here SentAt and Resends count the cancelOrder messages
		h.mod.status, h.mod.sentAt, h.mod.resends = mission.CancelRequested, at, 0
	}
}

func (h *mmHarness) confirmCancel(t *rapid.T) {
	on, at := rapid.Bool().Draw(t, "onRobot"), h.at()
	var wantErr error
	var want []any
	if h.mod.status != mission.CancelRequested {
		wantErr = mission.ErrInvalidTransition
	} else {
		h.mod.reason = mission.ReasonCancelled
		want = []any{h.legFailed(on, at)}
	}
	evs, err := h.m.ConfirmCancel(on, at)
	mmExpect(t, "ConfirmCancel", evs, err, wantErr, want)
	if wantErr == nil {
		h.mod.status, h.mod.ends = mission.Cancelled, at
	}
}

// markSent, resent, seen and assignSeq are bookkeeping with no guard: they never refuse.
func (h *mmHarness) markSent(t *rapid.T) {
	at := h.at()
	h.m.MarkSent(at)
	h.mod.sent, h.mod.sentAt = true, at
}

func (h *mmHarness) resent(t *rapid.T) {
	at := h.at()
	h.m.Resent(at)
	h.mod.resends++
	h.mod.sentAt = at
}

func (h *mmHarness) seen(t *rapid.T) {
	id := uint32(rapid.IntRange(0, 6).Draw(t, "updateID"))
	h.m.Seen(id)
	h.mod.seenUpdate = max(h.mod.seenUpdate, int64(id))
}

func (h *mmHarness) assignSeq(t *rapid.T) {
	seq := rapid.Int64Range(0, 1<<40).Draw(t, "seq")
	h.m.AssignSeq(seq)
	h.mod.seq = seq
}

// mmTargets: the steps past the base end that carry an action, and the last step of the route.
func (m mmModel) targets() []mission.Step {
	var out []mission.Step
	for i := m.baseEnd + 1; i < len(m.route); i++ {
		if m.route[i].Action != "" || i == len(m.route)-1 {
			out = append(out, m.route[i])
		}
	}
	return out
}

// mmView is what the getters answer.
type mmView struct {
	Open, Active, Unacknowledged, External bool
	Targets                                []mission.Step
	PickAction, CancelAction               string
}

// check is the invariant: the mission is the model, the getters agree, a rehydrated copy is the same
// mission, the route keeps carrying the mission's actions, and an ended mission holds no robot.
func (h *mmHarness) check(t *rapid.T) {
	s := h.m.State()
	if want := h.mod.state(); !reflect.DeepEqual(s, want) {
		t.Fatalf("mission %+v\nmodel   %+v", s, want)
	}
	got := mmView{Open: h.m.Open(), Active: h.m.Active(), Unacknowledged: h.m.Unacknowledged(), External: h.m.External(),
		Targets: h.m.Targets(), PickAction: h.m.ActionID(mission.ActionPick), CancelAction: h.m.CancelActionID()}
	want := mmView{Open: h.mod.open(), Active: h.mod.holdsRobot(), External: h.mod.kind == mission.Leg, Targets: h.mod.targets(),
		Unacknowledged: h.mod.holdsRobot() && h.mod.sent && h.mod.seenUpdate < int64(h.mod.updateID),
		PickAction:     h.mod.id + "-pick", CancelAction: h.mod.id + "-cancel"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("getters %+v, model %+v", got, want)
	}
	if back := mission.Rehydrate(s).State(); !reflect.DeepEqual(back, s) {
		t.Fatalf("State does not round-trip through Rehydrate: %+v", s)
	}
	if r := h.m.Route(); len(r) > 0 {
		r[0].Node = "scribbled" // a caller's copy never reaches the mission (the next check compares)
	}
	if len(s.Route) > 0 {
		mmCheckRoute(t, s)
	}
}

// mmCheckRoute: the released base is inside the route, the robot reached nothing beyond it, the steps
// chain, and the route still carries the mission's actions on the nodes it names.
func mmCheckRoute(t *rapid.T, s mission.State) {
	if s.BaseEnd < 0 || s.BaseEnd >= len(s.Route) || s.Reached < 0 || s.Reached > s.BaseEnd || s.OrderStart > s.BaseEnd {
		t.Fatalf("base %d reached %d orderStart %d of %d steps", s.BaseEnd, s.Reached, s.OrderStart, len(s.Route))
	}
	if !mmCarries(s, mmActions(t, s.Route)) {
		t.Fatalf("the %s route does not carry its actions: %+v", s.Kind, s.Route)
	}
}

// mmCarries: a leg picks on its pickup node before it drops on its drop node and never charges; a charge
// run charges on its last step only; a park run carries no action.
func mmCarries(s mission.State, at map[string]int) bool {
	pick, drop, charge := at[mission.ActionPick], at[mission.ActionDrop], at[mission.ActionCharge]
	switch s.Kind {
	case mission.Leg:
		return pick > 0 && drop > pick && s.Route[pick-1].Node == s.PickupNode && s.Route[drop-1].Node == s.DropNode && charge == 0
	case mission.Charge:
		return charge == len(s.Route) && pick == 0 && drop == 0
	default:
		return len(at) == 0
	}
}

// mmActions checks the steps chain and returns the 1-based step of each action (absent: not in the map).
func mmActions(t *rapid.T, route []mission.Step) map[string]int {
	at := map[string]int{}
	for i, st := range route {
		if st.Node == "" || (i == 0) != (st.Edge == "") || (i > 0 && st.Node == route[i-1].Node) {
			t.Fatalf("step %d does not chain: %+v", i, route)
		}
		if st.Action != "" {
			at[st.Action] = i + 1
		}
	}
	return at
}

func (h *mmHarness) labels() []string {
	out := []string{string(h.mod.status)}
	if h.mod.kind != mission.Leg {
		out = append(out, string(h.mod.kind)+"_"+string(h.mod.status))
	}
	if h.mod.updateID > 0 {
		out = append(out, "REORDERED")
	}
	if h.mod.status == mission.Failed && h.wasPicked {
		out = append(out, "FAILED_ON_ROBOT")
	}
	return out
}

// advance runs the real next happy-path command of the current status (same postconditions as the
// command itself), so the deep statuses are reached at rapid's default 100 checks.
func (h *mmHarness) advance(t *rapid.T) {
	switch {
	case h.mod.status == mission.Queued:
		h.assignWith(t, "good", rapid.IntRange(0, 7).Draw(t, "goodBaseEnd"), r1)
	case h.mod.status == mission.Assigned && h.mod.kind == mission.Leg:
		if rapid.IntRange(0, 2).Draw(t, "cancelInstead") == 0 {
			h.requestCancel(t)
		} else {
			h.pickUp(t)
		}
	case h.mod.status == mission.CancelRequested:
		h.confirmCancel(t)
	case h.mod.status == mission.PickedUp || h.mod.status == mission.Assigned:
		if rapid.Bool().Draw(t, "failInstead") {
			h.fail(t)
		} else {
			h.complete(t)
		}
	default:
		h.seen(t)
	}
}

// runMissionModel is an explicit 5-80 step loop over a weighted menu instead of t.Repeat: with a uniform
// pick over 14 commands, a terminal command usually ends a leg before it is picked up (PBT.md).
func runMissionModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(rt *rapid.T) {
		h := newMMHarness(t, rt)
		actions := map[string]func(*rapid.T){
			"assign": h.assign, "extend": h.extend, "reroute": h.reroute, "progress": h.progress, "pickUp": h.pickUp,
			"complete": h.complete, "fail": h.fail, "requestCancel": h.requestCancel, "confirmCancel": h.confirmCancel,
			"markSent": h.markSent, "resent": h.resent, "seen": h.seen, "assignSeq": h.assignSeq, "advance": h.advance,
		}
		menu := []string{"advance", "advance", "advance", "assign", "extend", "extend", "reroute", "reroute", "progress", "progress",
			"markSent", "markSent", "resent", "seen", "seen", "assignSeq", "pickUp", "complete", "fail", "requestCancel", "confirmCancel"}
		for name := range actions {
			cov.declare(name)
		}
		h.check(rt)
		for range rapid.IntRange(5, 80).Draw(rt, "steps") {
			name := rapid.SampledFrom(menu).Draw(rt, "command")
			actions[name](rt)
			cov.ran(name)
			h.check(rt)
			cov.reached(h.labels)
		}
	})
}

// TestMissionModelProp: random commands, with valid and invalid arguments, against a freshly accepted leg
// or an internal CHARGE / PARK run follow the documented lifecycle (QUEUED -> ASSIGNED -> PICKED_UP -> DONE,
// FAILED, or CANCELLED via CANCEL_REQUESTED; an internal run is ASSIGNED until DONE or FAILED and raises no
// event); a refused command names its documented error and changes nothing; every event carries exactly
// the model's fields; the order bookkeeping (released base, orderUpdateId, sends, the highest seen update)
// follows the model's own counters.
func TestMissionModelProp(t *testing.T) { runMissionModel(t, nil) }

// TestMissionModelPropCoverage: every command runs, and every status of a leg and of an internal run is
// reached, at rapid's default 100 checks.
func TestMissionModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runMissionModel(t, cov)
	cov.require(t, "ASSIGNED", "PICKED_UP", "CANCEL_REQUESTED", "DONE", "FAILED", "CANCELLED", "REORDERED", "FAILED_ON_ROBOT",
		"CHARGE_DONE", "CHARGE_FAILED", "PARK_DONE", "PARK_FAILED")
}
