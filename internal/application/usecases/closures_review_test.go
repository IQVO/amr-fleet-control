package usecases

import (
	"strings"
	"testing"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// The insiders of the SECOND area (a robot standing in A2 holding nothing) are admitted at the start of a unit.
func TestTheInsiderOfTheSecondAreaIsAdmittedFromTheRowsAtUnitStart(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.online("R4", "A2p", 10)
	h.forget("EMU/R4")
	h.seed(zoneRow("A2", "cl-2", closure.StatusClearing))
	h.inUnit(func(u *unit) error {
		if b, refused := u.fm.Refused("EMU/R4", "node", "A2b"); refused {
			t.Errorf("the insider of A2 is refused by %q", b)
		}
		if _, refused := u.fm.Refused("EMU/R1", "node", "A2b"); !refused {
			t.Error("the outsider is admitted to A2")
		}
		return nil
	})
}

// A row of an unknown area that sorts BEFORE the real ones must not stop the clearance step.
func TestARowOfAnUnknownAreaAheadOfARealOneDoesNotStopTheTick(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.seed(zoneRow("A0", "cl-0", closure.StatusClearing), zoneRow("A1", "cl-1", closure.StatusClearing))
	h.later(time.Second)
	h.tick()
	if got := h.row("A1").Status; got != closure.StatusClosed {
		t.Fatalf("A1 = %s, want CLOSED: the unknown area A0 stopped the step", got)
	}
}

// An error of the aggregate fails the unit (a zero clock is the one way to reach it).
func TestAnAggregateErrorFailsTheTickAndTheReopening(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing))
	h.clock.Set(time.Time{})
	if err := h.svc.Tick(utCtx); err == nil {
		t.Error("a tick whose Cleared fails answered nil")
	}
	if _, err := h.svc.ReopenClosure(utCtx, "AMR1", "cl-1"); err == nil {
		t.Error("a reopening whose Reopen fails answered nil")
	}
}

// A robot charging at a charger of a closing area is not moved mid-charge; once the charge ends it is sent out.
func TestARobotChargingInAClosingAreaIsEvacuatedOnlyAfterItsChargeEnds(t *testing.T) {
	h := newZoneH(t, nil)
	h.online("R1", "P1", 90)
	h.online("R9", "A1ch", 90)
	h.send(h.state("R9", func(r *robot.Report) { r.Charging, r.Battery = true, 50 }))
	n0 := len(h.orders("R9"))
	h.seed(zoneRow("A1", "cl-1", closure.StatusClearing))
	h.later(time.Second)
	h.tick()
	if got := len(h.orders("R9")); got != n0 {
		t.Fatalf("a charging robot got %d new orders while its area was closing", got-n0)
	}
	h.send(h.state("R9", func(r *robot.Report) { r.Battery = 85 }))
	h.later(time.Second)
	h.tick()
	h.send(h.state("R9", func(r *robot.Report) { r.Charging = false }))
	h.later(time.Second)
	h.tick()
	if end := h.endOf("R9"); end == "" || end == "A1ch" || strings.HasPrefix(end, "A1") {
		t.Fatalf("R9 after its charge was sent to %q, want a parking outside A1", end)
	}
}
