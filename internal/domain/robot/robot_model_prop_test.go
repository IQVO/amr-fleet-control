package robot_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// The fleet policies the observe action asks the robot about (usecases.DefaultConfig values).
const (
	mrLow     = 20.0
	mrResume  = 80.0
	mrOverdue = 30 * time.Second
)

var mrID = robot.ID{Manufacturer: "EMU", SerialNumber: "R1"}

// mrModel is the robot as fleet control should see it (decision D12, responsibilities 1 and 4): plain
// fields and the PackML table, never read back from the aggregate.
type mrModel struct {
	conn                     robot.Connection
	stale, hasReport         bool
	report                   robot.Report
	node, missionID          string
	factsheet                robot.Factsheet
	hasFactsheet             bool
	state                    robot.State
	lastSeen                 time.Time
	heldSince, offlineSince  time.Time
	awaiting                 string
	awaitingSince            time.Time
	stopChargeSent           bool
	stopChargeSentAt         time.Time
	reachedOnline, wasCharge bool // coverage labels only
}

// packML is the state table of decision D12, in its documented order.
func (m mrModel) packML() robot.State {
	if m.conn != robot.ConnectionOnline || m.stale || !m.hasReport {
		return robot.Stopped
	}
	for _, e := range m.report.Errors {
		if e.Level == robot.LevelCritical || e.Level == robot.LevelFatal {
			return robot.Held
		}
	}
	if m.report.Charging {
		return robot.Suspended
	}
	if m.missionID != "" {
		return robot.Execute
	}
	return robot.Idle
}

func (m mrModel) errorTypes() []string {
	out := []string{}
	for _, e := range m.report.Errors {
		if !slices.Contains(out, e.Type) {
			out = append(out, e.Type)
		}
	}
	return out
}

// mrHarness drives one Robot and its model.
type mrHarness struct {
	r     *robot.Robot
	m     mrModel
	clock time.Time
}

func newMRHarness(t *rapid.T) *mrHarness {
	at := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	r, err := robot.New(mrID, at)
	if err != nil {
		t.Fatal(err)
	}
	return &mrHarness{r: r, clock: at, m: mrModel{conn: robot.ConnectionOffline, state: robot.Stopped, lastSeen: at, offlineSince: at}}
}

func (h *mrHarness) tick() time.Time {
	h.clock = h.clock.Add(time.Second)
	return h.clock
}

// settle is the model's answer after a command that may move the state: the new state, the kept or
// restarted HELD / STOPPED times, and one RobotStateChanged exactly when the state or the connection moved.
func (h *mrHarness) settle(prevState robot.State, prevConn robot.Connection, at, robotAt time.Time) []any {
	next := h.m.packML()
	h.m.heldSince = mrSince(next == robot.Held, prevState == robot.Held, h.m.heldSince, at)
	h.m.offlineSince = mrSince(next == robot.Stopped, prevState == robot.Stopped, h.m.offlineSince, at)
	h.m.state = next
	if next == robot.Execute || next == robot.Idle {
		h.m.reachedOnline = true
	}
	if next == prevState && h.m.conn == prevConn {
		return nil
	}
	return []any{robot.RobotStateChanged{Robot: mrID, State: next, Previous: prevState, Connection: h.m.conn,
		Battery: h.m.report.Battery, Charging: h.m.report.Charging, ErrorTypes: h.m.errorTypes(), At: at, RobotTime: robotAt}}
}

// mrSince: the time a HELD or STOPPED period began; it survives a command that stays in the period.
func mrSince(now, before bool, kept, at time.Time) time.Time {
	if !now {
		return time.Time{}
	}
	if before && !kept.IsZero() {
		return kept
	}
	return at
}

func mrEvents(t *rapid.T, name string, got, want []any) {
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s raised %#v, want %#v", name, got, want)
	}
}

func (h *mrHarness) applyConnection(t *rapid.T) {
	c := rapid.SampledFrom([]robot.Connection{robot.ConnectionOnline, robot.ConnectionOnline, robot.ConnectionOffline, robot.ConnectionBroken}).Draw(t, "connection")
	at, robotAt := h.tick(), h.clock.Add(time.Hour)
	ps, pc := h.m.state, h.m.conn
	got := h.r.ApplyConnection(c, at, robotAt)
	h.m.conn = c
	if c == robot.ConnectionOnline {
		h.m.stale, h.m.lastSeen = false, at
	}
	mrEvents(t, "ApplyConnection", got, h.settle(ps, pc, at, robotAt))
}

func mrDrawActions(t *rapid.T, name string) []robot.ActionState {
	return rapid.SliceOfN(rapid.Custom(func(t *rapid.T) robot.ActionState {
		return robot.ActionState{ID: rapid.SampledFrom([]string{"a1", "a2", "x"}).Draw(t, "id"), Type: "cancelOrder",
			Status: rapid.SampledFrom([]string{robot.ActionWaiting, robot.ActionRunning, robot.ActionFinished, robot.ActionFailed}).Draw(t, "status")}
	}), 0, 3).Draw(t, name)
}

func mrDrawReport(t *rapid.T, at time.Time) robot.Report {
	errs := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) robot.Error {
		return robot.Error{Type: rapid.SampledFrom([]string{robot.ErrTypeBlocked, robot.ErrTypeBatteryEmpty, robot.ErrTypeValidation}).Draw(t, "type"),
			Level: rapid.SampledFrom([]string{robot.LevelWarning, robot.LevelUrgent, robot.LevelCritical, robot.LevelFatal}).Draw(t, "level")}
	}), 0, 2).Draw(t, "errors")
	if rapid.Bool().Draw(t, "healthy") { // most reports carry no error, so IDLE and EXECUTE are reached
		errs = nil
	}
	battery := rapid.SampledFrom([]float64{0, mrLow - 0.01, mrLow, 50, mrResume - 0.01, mrResume, 100}).Draw(t, "battery")
	charging := rapid.IntRange(0, 3).Draw(t, "charging") == 0
	if rapid.IntRange(0, 2).Draw(t, "onCharger") == 0 { // a robot charged on its charger: the stopCharging rules bite
		errs, battery, charging = nil, rapid.SampledFrom([]float64{mrResume, 100}).Draw(t, "full"), true
	}
	return robot.Report{At: at, OrderID: "o1", Battery: battery, Charging: charging, LoadIDs: rapid.SliceOfN(rapid.SampledFrom([]string{"C1", "C2"}), 0, 1).Draw(t, "loads"),
		Errors: errs, Actions: mrDrawActions(t, "actions"), InstantActions: mrDrawActions(t, "instant")}
}

func mrCloneReport(r robot.Report) robot.Report {
	r.LoadIDs, r.Errors = slices.Clone(r.LoadIDs), slices.Clone(r.Errors)
	r.Actions, r.InstantActions = slices.Clone(r.Actions), slices.Clone(r.InstantActions)
	return r
}

// mrScribble overwrites every slice of a report: a robot that copied it does not notice.
func mrScribble(r robot.Report) {
	for i := range r.LoadIDs {
		r.LoadIDs[i] = "scribbled"
	}
	for i := range r.Errors {
		r.Errors[i] = robot.Error{Type: "scribbled", Level: robot.LevelFatal}
	}
	for i := range r.Actions {
		r.Actions[i].Status = "scribbled"
	}
	for i := range r.InstantActions {
		r.InstantActions[i].Status = "scribbled"
	}
}

// awaitedDone: the first node or instant action with the awaited id has FINISHED or FAILED.
func (h *mrHarness) awaitedDone(rep robot.Report) bool {
	for _, a := range slices.Concat(rep.Actions, rep.InstantActions) {
		if a.ID == h.m.awaiting {
			return a.Status == robot.ActionFinished || a.Status == robot.ActionFailed
		}
	}
	return false
}

func (h *mrHarness) applyReport(t *rapid.T) {
	at := h.tick()
	rep := mrDrawReport(t, at.Add(time.Hour))
	node := rapid.SampledFrom([]string{"N1", "N1", "N2", ""}).Draw(t, "node")
	ps, pc := h.m.state, h.m.conn
	kept := mrCloneReport(rep)
	got := h.r.ApplyReport(rep, node, at)
	mrScribble(rep)
	h.m.report, h.m.hasReport, h.m.node = kept, true, node
	h.m.conn, h.m.lastSeen, h.m.stale = robot.ConnectionOnline, at, false
	if !kept.Charging {
		h.m.stopChargeSent, h.m.stopChargeSentAt = false, time.Time{}
	} else {
		h.m.wasCharge = true
	}
	if h.m.awaiting != "" && h.awaitedDone(kept) {
		h.m.awaiting, h.m.awaitingSince = "", time.Time{}
	}
	mrEvents(t, "ApplyReport", got, h.settle(ps, pc, at, kept.At))
}

func (h *mrHarness) applyFactsheet(t *rapid.T) {
	f := robot.Factsheet{SeriesName: rapid.SampledFrom([]string{"EMU-1", ""}).Draw(t, "series"), MaxSpeed: 1.5, MaxLoadMass: 50}
	h.r.ApplyFactsheet(f)
	h.m.factsheet, h.m.hasFactsheet = f, true
}

func (h *mrHarness) markStale(t *rapid.T) {
	at := h.tick()
	ps, pc := h.m.state, h.m.conn
	got := h.r.MarkStale(at)
	if h.m.stale { // already stale: nothing moves
		mrEvents(t, "MarkStale", got, nil)
		return
	}
	h.m.stale = true
	mrEvents(t, "MarkStale", got, h.settle(ps, pc, at, time.Time{}))
}

func (h *mrHarness) assign(t *rapid.T) {
	id := rapid.SampledFrom([]string{"m1", "m1", "m2", ""}).Draw(t, "missionID")
	at := h.tick()
	var wantErr error
	switch {
	case id == "":
		wantErr = robot.ErrInvalidRobot
	case h.m.missionID != "":
		wantErr = robot.ErrBusy
	}
	ps, pc := h.m.state, h.m.conn
	got, err := h.r.Assign(id, at)
	if wantErr != nil {
		if !errors.Is(err, wantErr) || got != nil {
			t.Fatalf("Assign(%q) with %q = %v %v, want %v and no event", id, h.m.missionID, got, err, wantErr)
		}
		return
	}
	if err != nil {
		t.Fatalf("Assign(%q) = %v, the model accepts it", id, err)
	}
	h.m.missionID = id
	mrEvents(t, "Assign", got, h.settle(ps, pc, at, time.Time{}))
}

func (h *mrHarness) release(t *rapid.T) {
	id := rapid.SampledFrom([]string{"m1", "m2", ""}).Draw(t, "missionID")
	at := h.tick()
	ps, pc := h.m.state, h.m.conn
	got := h.r.Release(id, at)
	if id != h.m.missionID { // another mission: nothing moves
		mrEvents(t, "Release", got, nil)
		return
	}
	h.m.missionID = ""
	mrEvents(t, "Release", got, h.settle(ps, pc, at, time.Time{}))
}

func (h *mrHarness) awaitAction(t *rapid.T) {
	id := rapid.SampledFrom([]string{"a1", "a2", ""}).Draw(t, "actionID")
	at := h.tick()
	h.r.AwaitAction(id, at)
	h.m.awaiting, h.m.awaitingSince = id, at
	if id == "" {
		h.m.awaitingSince = time.Time{}
	}
}

// markStopChargeSent sends stopCharging at a time around the overdue boundary (or at no known time).
func (h *mrHarness) markStopChargeSent(t *rapid.T) {
	ago := rapid.SampledFrom([]time.Duration{0, mrOverdue - time.Nanosecond, mrOverdue, mrOverdue + time.Second, -1}).Draw(t, "ago")
	at := h.clock.Add(-ago)
	if ago < 0 {
		h.r.MarkStopChargeSent()
		at = time.Time{}
	} else {
		h.r.MarkStopChargeSentAt(at)
	}
	h.m.stopChargeSent, h.m.stopChargeSentAt = true, at
}

func (h *mrHarness) snapshot() robot.Snapshot {
	return robot.Snapshot{ID: mrID, Connection: h.m.conn, State: h.m.state, Report: h.m.report, HasReport: h.m.hasReport,
		Node: h.m.node, MissionID: h.m.missionID, Factsheet: h.m.factsheet, HasFactsheet: h.m.hasFactsheet, Stale: h.m.stale,
		LastSeen: h.m.lastSeen, HeldSince: h.m.heldSince, OfflineSince: h.m.offlineSince, AwaitingAction: h.m.awaiting,
		AwaitingSince: h.m.awaitingSince, StopChargeSent: h.m.stopChargeSent, StopChargeSentAt: h.m.stopChargeSentAt}
}

// mrNorm makes an empty slice and a nil one compare equal (a report's lists are optional).
func mrNorm(s robot.Snapshot) robot.Snapshot {
	r := &s.Report
	if len(r.LoadIDs) == 0 {
		r.LoadIDs = nil
	}
	if len(r.Errors) == 0 {
		r.Errors = nil
	}
	if len(r.Actions) == 0 {
		r.Actions = nil
	}
	if len(r.InstantActions) == 0 {
		r.InstantActions = nil
	}
	return s
}

// mrPredicates are the robot's answers to the fleet policies.
type mrPredicates struct{ Online, Assignable, NeedsCharge, Charged, Overdue bool }

func (h *mrHarness) predicates() mrPredicates {
	m := h.m
	idleOnMap := m.state == robot.Idle && m.awaiting == "" && m.node != ""
	charging := m.state == robot.Suspended && m.report.Charging && m.missionID == "" && m.report.Battery >= mrResume
	return mrPredicates{Online: m.conn == robot.ConnectionOnline && !m.stale && m.hasReport,
		Assignable: idleOnMap && m.report.Battery >= mrLow, NeedsCharge: idleOnMap && m.report.Battery < mrLow,
		Charged: charging && !m.stopChargeSent, Overdue: charging && m.stopChargeSent && h.clock.Sub(m.stopChargeSentAt) >= mrOverdue}
}

// check is the invariant and the observe action: the snapshot is the model's, every getter and policy
// answer agrees, a rehydrated robot is the same robot, the state is a PackML state, and the period times
// are set exactly while HELD / STOPPED.
func (h *mrHarness) check(t *rapid.T) {
	s := h.r.Snapshot()
	if got, want := mrNorm(s), mrNorm(h.snapshot()); !reflect.DeepEqual(got, want) {
		t.Fatalf("robot %+v\nmodel %+v", got, want)
	}
	if back := h.r.Snapshot(); !reflect.DeepEqual(robot.Rehydrate(s).Snapshot(), back) {
		t.Fatalf("Rehydrate(Snapshot()) is another robot: %+v", s)
	}
	r := h.r
	got := mrPredicates{Online: r.Online(), Assignable: r.Assignable(mrLow), NeedsCharge: r.NeedsCharge(mrLow), Charged: r.Charged(mrResume),
		Overdue: r.StopChargeOverdue(mrResume, h.clock, mrOverdue)}
	if want := h.predicates(); got != want {
		t.Fatalf("policies %+v, model %+v (%+v)", got, want, h.m)
	}
	view := robot.Snapshot{ID: r.ID(), State: r.State(), Connection: r.Connection(), Node: r.Node(), MissionID: r.MissionID(),
		AwaitingAction: r.AwaitingAction(), AwaitingSince: r.AwaitingSince(), HasFactsheet: r.HasFactsheet(), Factsheet: r.Factsheet(),
		LastSeen: r.LastSeen(), HeldSince: r.HeldSince(), OfflineSince: r.OfflineSince(), Report: r.Report()}
	want := robot.Snapshot{ID: mrID, State: h.m.state, Connection: h.m.conn, Node: h.m.node, MissionID: h.m.missionID,
		AwaitingAction: h.m.awaiting, AwaitingSince: h.m.awaitingSince, HasFactsheet: h.m.hasFactsheet, Factsheet: h.m.factsheet,
		LastSeen: h.m.lastSeen, HeldSince: h.m.heldSince, OfflineSince: h.m.offlineSince, Report: h.m.report}
	if !reflect.DeepEqual(mrNorm(view), mrNorm(want)) || r.Battery() != h.m.report.Battery || r.Charging() != h.m.report.Charging {
		t.Fatalf("getters %+v, model %+v", view, want)
	}
	if (s.HeldSince.IsZero()) == (s.State == robot.Held) || (s.OfflineSince.IsZero()) == (s.State == robot.Stopped) {
		t.Fatalf("state %s with held since %v and offline since %v", s.State, s.HeldSince, s.OfflineSince)
	}
	mrScribble(r.Report()) // a caller's copy never reaches the robot (the next check compares)
}

func (h *mrHarness) labels() []string {
	out := []string{string(h.m.state)}
	if h.m.state == robot.Stopped && h.m.reachedOnline {
		out = append(out, "STOPPED_AGAIN")
	}
	p := h.predicates()
	for name, on := range map[string]bool{"ASSIGNABLE": p.Assignable, "NEEDS_CHARGE": p.NeedsCharge, "CHARGED": p.Charged, "OVERDUE": p.Overdue} {
		if on {
			out = append(out, name)
		}
	}
	return out
}

func runRobotModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(rt *rapid.T) {
		h := newMRHarness(rt)
		cov.repeat(rt, map[string]func(*rapid.T){
			"applyConnection": h.applyConnection, "applyReport": h.applyReport, "applyFactsheet": h.applyFactsheet,
			"markStale": h.markStale, "assign": h.assign, "release": h.release, "awaitAction": h.awaitAction,
			"markStopChargeSent": h.markStopChargeSent,
		}, h.check, h.labels)
	})
}

// TestRobotModelProp: random connection, state, factsheet, stale, assign, release, await and stopCharging
// commands keep the Robot equal to an independent model of decision D12 (PackML derived from connection,
// freshness, blocking errors, charging and the mission); a busy robot or an empty mission id is refused with
// its documented error and no event; RobotStateChanged is raised exactly when the state or the connection
// moves, with the model's fields; the fleet policies (assignable, needs charge, charged, stopCharging
// overdue) answer like the model.
func TestRobotModelProp(t *testing.T) { runRobotModel(t, nil) }

// TestRobotModelPropCoverage: every command runs and every PackML state and policy answer is reached at
// rapid's default 100 checks.
func TestRobotModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runRobotModel(t, cov)
	cov.require(t, "IDLE", "EXECUTE", "SUSPENDED", "HELD", "STOPPED_AGAIN", "ASSIGNABLE", "NEEDS_CHARGE", "CHARGED", "OVERDUE")
}
