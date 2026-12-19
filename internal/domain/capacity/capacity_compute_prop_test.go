package capacity_test

import (
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/IQVO/amr-fleet-control/internal/domain/capacity"
	"github.com/IQVO/amr-fleet-control/internal/domain/mission"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

const cpLow = 20.0

// cpRobot draws a robot in any PackML state: never seen, online idle / on a mission / charging / held,
// stale, or off the map.
func cpRobot(rt *rapid.T, i int) *robot.Robot {
	r, err := robot.New(robot.ID{Manufacturer: "EMU", SerialNumber: string(rune('A' + i))}, t0)
	if err != nil {
		rt.Fatal(err)
	}
	if !rapid.Bool().Draw(rt, "reported") {
		return r
	}
	rep := robot.Report{At: t0, Battery: rapid.SampledFrom([]float64{0, cpLow - 0.01, cpLow, 90}).Draw(rt, "battery"),
		Charging: rapid.Bool().Draw(rt, "charging")}
	if rapid.IntRange(0, 3).Draw(rt, "faulty") == 0 {
		rep.Errors = []robot.Error{{Type: robot.ErrTypeBlocked, Level: rapid.SampledFrom([]string{robot.LevelWarning, robot.LevelCritical}).Draw(rt, "level")}}
	}
	r.ApplyReport(rep, rapid.SampledFrom([]string{"P1", "P1", ""}).Draw(rt, "node"), t0)
	if rapid.IntRange(0, 3).Draw(rt, "busy") == 0 {
		if _, err := r.Assign("m-"+string(rune('A'+i)), t0); err != nil {
			rt.Fatal(err)
		}
	}
	switch rapid.IntRange(0, 5).Draw(rt, "link") {
	case 0:
		r.MarkStale(t0)
	case 1:
		r.ApplyConnection(robot.ConnectionBroken, t0, t0)
	}
	return r
}

// cpMission draws a leg in any status, or an internal run (never capacity).
func cpMission(rt *rapid.T, i int) *mission.Mission {
	route := []mission.Step{{Node: "P1"}, {Node: "ST1", Edge: "e1", Action: mission.ActionPick}, {Node: "ST2", Edge: "e2", Action: mission.ActionDrop}}
	who := robot.ID{Manufacturer: "EMU", SerialNumber: "R1"}
	if rapid.IntRange(0, 4).Draw(rt, "internal") == 0 {
		m, err := mission.NewInternal(mission.Park, "run", "v1", who, []mission.Step{{Node: "P1"}, {Node: "P2", Edge: "e"}}, 0, t0)
		if err != nil {
			rt.Fatal(err)
		}
		return m
	}
	m, err := mission.NewLeg(mission.LegSpec{ID: "leg-" + string(rune('a'+i)), MapVersion: "v1", ContainerID: "C", From: "ST1", To: "ST2",
		PickupNode: "ST1", DropNode: "ST2", At: t0})
	if err != nil {
		rt.Fatal(err)
	}
	steps := rapid.IntRange(0, 4).Draw(rt, "progress")
	if steps >= 1 {
		_, _ = m.Assign(who, route, 0, t0)
	}
	if steps >= 2 {
		_, _ = m.PickUp(t0, t0)
	}
	if steps >= 3 {
		_, _ = m.Complete(t0, t0)
	}
	if rapid.IntRange(0, 3).Draw(rt, "cancel") == 0 {
		_, _, _ = m.RequestCancel(t0)
	}
	return m
}

func cpDraw(rt *rapid.T) (robots []*robot.Robot, missions []*mission.Mission, legs int) {
	for i := range rapid.IntRange(0, 6).Draw(rt, "robots") {
		robots = append(robots, cpRobot(rt, i))
	}
	for i := range rapid.IntRange(0, 6).Draw(rt, "missions") {
		m := cpMission(rt, i)
		missions = append(missions, m)
		legs += b2i(m.External())
	}
	return robots, missions, legs
}

// cpOwnCounts counts each robot and leg where its own getters put it.
func cpOwnCounts(robots []*robot.Robot, missions []*mission.Mission) capacity.Snapshot {
	want := capacity.Snapshot{RobotsTotal: len(robots)}
	for _, r := range robots {
		want.RobotsOnline += b2i(r.Online())
		want.RobotsAvailable += b2i(r.Assignable(cpLow))
		want.RobotsCharging += b2i(r.State() == robot.Suspended)
		want.RobotsHeld += b2i(r.State() == robot.Held)
	}
	for _, m := range missions {
		want.LegsQueued += b2i(m.External() && m.Status() == mission.Queued)
		want.LegsActive += b2i(m.External() && m.Active())
	}
	return want
}

func cpAdd(a, b capacity.Snapshot) [7]int {
	x, y := pbtCounts(a), pbtCounts(b)
	for i := range x {
		x[i] += y[i]
	}
	return x
}

// TestComputeCountsAreAdditiveAndBoundedProp: Compute is a count. Over any robots and missions the totals
// are bounded (available <= online <= total, charging + held <= online, queued + active <= legs), each
// robot and leg counts where its own getters put it, splitting the lists adds up (Compute(a++b) =
// Compute(a) + Compute(b)), the order of the lists does not matter, internal runs are never capacity, and
// the snapshot carries the time it was computed at.
func TestComputeCountsAreAdditiveAndBoundedProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		robots, missions, legs := cpDraw(rt)
		at := t0.Add(time.Duration(rapid.IntRange(0, 60).Draw(rt, "at")) * time.Second)
		s := capacity.Compute(robots, cpLow, missions, at)
		if s.RobotsTotal != len(robots) || s.RobotsAvailable > s.RobotsOnline || s.RobotsOnline > s.RobotsTotal ||
			s.RobotsCharging+s.RobotsHeld > s.RobotsOnline || s.LegsQueued+s.LegsActive > legs || !s.At.Equal(at) {
			rt.Fatalf("snapshot %+v of %d robots and %d legs at %v", s, len(robots), legs, at)
		}
		want := cpOwnCounts(robots, missions)
		if pbtCounts(s) != pbtCounts(want) {
			rt.Fatalf("Compute = %v, the robots' and legs' own answers count %v", pbtCounts(s), pbtCounts(want))
		}
		cut := rapid.IntRange(0, len(robots)).Draw(rt, "robotCut")
		mcut := rapid.IntRange(0, len(missions)).Draw(rt, "missionCut")
		a := capacity.Compute(robots[:cut], cpLow, missions[:mcut], at)
		b := capacity.Compute(robots[cut:], cpLow, missions[mcut:], at)
		if cpAdd(a, b) != pbtCounts(s) {
			rt.Fatalf("the halves add up to %v, the whole is %v", cpAdd(a, b), pbtCounts(s))
		}
		perm := capacity.Compute(rapid.Permutation(robots).Draw(rt, "robotOrder"), cpLow, rapid.Permutation(missions).Draw(rt, "missionOrder"), at)
		if pbtCounts(perm) != pbtCounts(s) {
			rt.Fatalf("the order of the lists changed the counts: %v vs %v", pbtCounts(perm), pbtCounts(s))
		}
	})
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
