package capacity_test

import (
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/IQVO/amr-fleet-control/internal/domain/capacity"
)

func pbtSnapshot() *rapid.Generator[capacity.Snapshot] {
	n := rapid.IntRange(0, 2)
	return rapid.Custom(func(t *rapid.T) capacity.Snapshot {
		return capacity.Snapshot{RobotsTotal: n.Draw(t, "total"), RobotsOnline: n.Draw(t, "online"), RobotsAvailable: n.Draw(t, "available"),
			RobotsCharging: n.Draw(t, "charging"), RobotsHeld: n.Draw(t, "held"), LegsQueued: n.Draw(t, "queued"), LegsActive: n.Draw(t, "active"),
			At: t0.Add(time.Duration(rapid.IntRange(0, 5).Draw(t, "at")) * time.Minute)}
	})
}

// pbtCounts is the snapshot without its time: what "a count differs" means.
func pbtCounts(s capacity.Snapshot) [7]int {
	return [7]int{s.RobotsTotal, s.RobotsOnline, s.RobotsAvailable, s.RobotsCharging, s.RobotsHeld, s.LegsQueued, s.LegsActive}
}

// TestNextPublishesExactlyOnChangeProp: the first snapshot is always published; a later one is published
// iff a count differs (the time alone never publishes), and a published event carries the new snapshot.
func TestNextPublishesExactlyOnChangeProp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		prev, next := pbtSnapshot().Draw(rt, "prev"), pbtSnapshot().Draw(rt, "next")
		if rapid.Bool().Draw(rt, "sameCounts") { // equal counts are rare by chance: force them, with another time
			next = prev
			next.At = pbtSnapshot().Draw(rt, "other").At
		}
		if ev, ok := capacity.Next(prev, false, next); !ok || ev.Snapshot != next {
			rt.Fatalf("the first snapshot must be published as is: %v %v", ev, ok)
		}
		same := pbtCounts(prev) == pbtCounts(next)
		ev, ok := capacity.Next(prev, true, next)
		if ok == same {
			rt.Fatalf("published=%v although SameCounts=%v (%+v -> %+v)", ok, same, prev, next)
		}
		if ok && ev.Snapshot != next {
			rt.Fatalf("event carries %+v, want %+v", ev.Snapshot, next)
		}
		if prev.SameCounts(next) != same || next.SameCounts(prev) != same {
			rt.Fatalf("SameCounts = %v/%v, counts equal = %v", prev.SameCounts(next), next.SameCounts(prev), same)
		}
		if _, again := capacity.Next(next, true, next); again {
			rt.Fatal("an unchanged snapshot was published again")
		}
	})
}
