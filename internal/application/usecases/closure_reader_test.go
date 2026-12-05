package usecases_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/application/ports"
	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
)

// listOnly is a closure reader that cannot save: all a reader binary holds.
type listOnly struct {
	rows  []closure.State
	calls int
}

func (l *listOnly) List(context.Context, string) ([]closure.State, error) {
	l.calls++
	return l.rows, nil
}

var _ ports.ClosureReader = (*listOnly)(nil)

func TestAReaderBuiltOnAListOnlyDoubleAnswersEveryRead(t *testing.T) {
	h := newHarness(t, floor(t), nil)
	h.online("R1", "P1", 90)
	v := h.leg("C1", "ST1", "ASRS1-IN1")
	ro, err := usecases.NewReader(h.m, usecases.DefaultConfig(), h.robots, h.missions, h.fleets, &listOnly{}, h.clock)
	if err != nil {
		t.Fatal(err)
	}
	if f, err := ro.Fleet(ctx, "AMR1"); err != nil || len(f.Robots) != 1 {
		t.Fatalf("Fleet = %+v %v", f, err)
	}
	if r, err := ro.Robot(ctx, "AMR1", rid("R1")); err != nil || r.ID != rid("R1") {
		t.Fatalf("Robot = %+v %v", r, err)
	}
	if l, err := ro.Leg(ctx, "AMR1", v.LegID); err != nil || l.LegID != v.LegID {
		t.Fatalf("Leg = %+v %v", l, err)
	}
	if ls, err := ro.OpenLegs(ctx, "AMR1"); err != nil || len(ls) != 1 {
		t.Fatalf("OpenLegs = %+v %v", ls, err)
	}
}

func TestTheClosureReaderMethodSetOfThePortHasNoSave(t *testing.T) {
	if _, ok := reflect.TypeOf((*ports.ClosureReader)(nil)).Elem().MethodByName("Save"); ok {
		t.Fatal("ports.ClosureReader must not have Save")
	}
	if _, ok := reflect.TypeOf((*ports.Closures)(nil)).Elem().MethodByName("Save"); !ok {
		t.Fatal("ports.Closures keeps Save")
	}
}

// A reader given by the caller is the one the reads use: NewService fills it only when none is named.
func TestAClosureReaderGivenToTheServiceIsTheOneTheFleetReadUses(t *testing.T) {
	reader := &listOnly{}
	h := newHarnessWith(t, dockFloor(t), nil, func(d *usecases.Deps) { d.ClosureReader = reader })
	if _, err := h.svc.Fleet(ctx, "AMR1"); err != nil {
		t.Fatal(err)
	}
	if reader.calls != 1 {
		t.Fatalf("the given reader was listed %d times, want 1", reader.calls)
	}
}
