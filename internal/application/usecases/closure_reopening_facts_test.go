package usecases

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
)

// reopeningTrigger is how system/interactions.overlay.yaml names the reopening of a closure.
const reopeningTrigger = "api rest reopenAreaClosure system"

// factsOf are the short type names of the events appended after the first n, sorted and without repeats.
func (h *zoneH) factsSince(n int) []string {
	h.t.Helper()
	var out []string
	for _, e := range h.events.All()[n:] {
		name := typeName(e)
		out = append(out, name[strings.LastIndex(name, ".")+1:])
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// A reopening that frees a queued leg for a free robot raises the reopened fact, the assignment, the robot's new
// state and the capacity change: every one comes from the unit the reopening shares with the scheduler.
func TestAReopeningThatAssignsALegRaisesTheFactsOfTheSchedule(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.leg("C1", "OUT", "H2")
	h.leg("C2", "H1A", "OUT")
	h.mustRequest("A1", "cl-1")
	h.online("R2", "P3", 90)
	n := len(h.events.All())
	if _, err := h.svc.ReopenClosure(utCtx, "AMR1", "cl-1"); err != nil {
		t.Fatal(err)
	}
	if got, want := h.factsSince(n), []string{"FleetCapacityChanged", "LegAssigned", "RobotStateChanged", "TrafficAreaReopened"}; !slices.Equal(got, want) {
		t.Fatalf("facts of the reopening = %v, want %v", got, want)
	}
}

// A wait-for cycle nobody reported yet is found by the schedule the reopening runs: the deadlock fact is one more
// that a reopening can raise.
func TestAReopeningReportsAWaitCycleNobodyReportedYet(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.online("R2", "P2", 90)
	h.mustRequest("A1", "cl-1")
	rec, _, err := h.fleets.Get(utCtx, "AMR1")
	if err != nil {
		t.Fatal(err)
	}
	rec.Reservations.Waits = map[string]fleetmap.Wait{
		ur1: {Node: "P2", Blocker: ur2, Since: utT0},
		ur2: {Node: "P1", Blocker: ur1, Since: utT0}}
	if err := h.fleets.Save(utCtx, "AMR1", rec); err != nil {
		t.Fatal(err)
	}
	n := len(h.events.All())
	if _, err := h.svc.ReopenClosure(utCtx, "AMR1", "cl-1"); err != nil {
		t.Fatal(err)
	}
	if got := h.factsSince(n); !slices.Contains(got, "DeadlockDetected") || !slices.Contains(got, "TrafficAreaReopened") {
		t.Fatalf("facts of the reopening = %v, want DeadlockDetected and TrafficAreaReopened", got)
	}
}

// The overlay says what the tests above show: every fact a reopening can raise has the reopening among the triggers
// of both its rows, and no other row has it.
func TestTheOverlayNamesTheReopeningOnExactlyTheFactsItCanRaise(t *testing.T) {
	raised := []string{"DeadlockDetected", "FleetCapacityChanged", "LegAssigned", "RobotStateChanged", "TrafficAreaReopened"}
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "system", "interactions.overlay.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Interactions []struct {
			ID        string `yaml:"id"`
			Operation struct {
				Event struct{ Channel, Type string } `yaml:"event"`
			} `yaml:"operation"`
			Business struct {
				Triggers []struct{ Kind, Via, Ref, Actor string } `yaml:"triggers"`
			} `yaml:"business"`
		} `yaml:"interactions"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	rows := map[string]int{}
	for _, in := range doc.Interactions {
		name := in.Operation.Event.Type[strings.LastIndex(in.Operation.Event.Type, ".")+1:]
		has := false
		for _, tr := range in.Business.Triggers {
			if strings.Join([]string{tr.Kind, tr.Via, tr.Ref, tr.Actor}, " ") == reopeningTrigger {
				has = true
			}
		}
		if has != slices.Contains(raised, name) {
			t.Errorf("%s (%s): reopening trigger = %v, the reopening raises %v", in.ID, name, has, raised)
		}
		rows[name]++
	}
	for _, name := range raised {
		if rows[name] != 2 {
			t.Errorf("%s has %d overlay rows, want one per channel", name, rows[name])
		}
	}
}
