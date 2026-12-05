package usecases

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/application/ports"
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
)

type unitCtxKey struct{}

// faultyClosures fails on demand and remembers the context each call came with.
type faultyClosures struct {
	ports.Closures
	listErr, saveErr error
	listCtx, saveCtx []any
}

func (f *faultyClosures) List(ctx context.Context, fleetID string) ([]closure.State, error) {
	f.listCtx = append(f.listCtx, ctx.Value(unitCtxKey{}))
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.Closures.List(ctx, fleetID)
}

func (f *faultyClosures) Save(ctx context.Context, s closure.State) error {
	f.saveCtx = append(f.saveCtx, ctx.Value(unitCtxKey{}))
	if f.saveErr != nil {
		return f.saveErr
	}
	return f.Closures.Save(ctx, s)
}

func faulty(t *testing.T, h *closureH) *faultyClosures {
	t.Helper()
	f := &faultyClosures{Closures: h.closures.Closures}
	h.closures.Closures = f
	return f
}

func TestAClosureListFailureEndsTheUnit(t *testing.T) {
	h := newClosureH(t, hallSpec(), nil)
	boom := errors.New("closures down")
	faulty(t, h).listErr = boom
	ran := false
	err := h.svc.inFleet(utCtx, func(*unit) error { ran = true; return nil })
	if !errors.Is(err, boom) || ran {
		t.Fatalf("err = %v, command ran = %v: the unit must stop before the command", err, ran)
	}
}

func TestAClosureSaveFailureEndsTheUnitAndAppendsNothing(t *testing.T) {
	h := newClosureH(t, hallSpec(), nil)
	h.seed(t, clearingHall())
	boom := errors.New("closures down")
	faulty(t, h).saveErr = boom
	err := h.svc.inFleet(utCtx, func(u *unit) error {
		c := u.closures["HALL"]
		evs, _ := c.Cleared(utT0)
		u.raise(evs...)
		u.touchC(c)
		return nil
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the save failure", err)
	}
	if got := h.events.All(); len(got) != 0 {
		t.Fatalf("a unit whose closure was not saved appended %+v", got)
	}
}

// A command may change a closure without raising an event (the request of a closure publishes nothing).
func TestATouchedClosureIsSavedEvenWhenTheUnitRaisedNoEvent(t *testing.T) {
	h := newClosureH(t, hallSpec(), nil)
	h.seed(t, closure.State{FleetID: "AMR1", AreaID: "HALL", Status: closure.StatusOpen, HandoffPointIDs: []string{}})
	// The first unit of a fleet records its capacity, which is an event; the unit under test raises none.
	if err := h.svc.inFleet(utCtx, func(*unit) error { return nil }); err != nil {
		t.Fatal(err)
	}
	before := len(h.events.All())
	err := h.svc.inFleet(utCtx, func(u *unit) error {
		c := u.closures["HALL"]
		if _, err := c.Request("cl-1", "maintenance", "v1", nil, utT0); err != nil {
			return err
		}
		u.touchC(c)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := len(h.events.All()); got != before {
		t.Fatalf("the unit raised %d events, the test needs none", got-before)
	}
	rows, _ := h.closures.Closures.List(utCtx, "AMR1")
	if len(rows) != 1 || rows[0].Status != closure.StatusClearing || rows[0].ClosureID != "cl-1" {
		t.Fatalf("rows = %+v, want the requested closure saved", rows)
	}
}

func TestEveryTouchedClosureIsSavedInAreaOrder(t *testing.T) {
	h := newClosureH(t, hallSpec(), nil)
	other := clearingHall()
	other.AreaID, other.ClosureID = "OTHER", "cl-2"
	h.seed(t, clearingHall(), other)
	err := h.svc.inFleet(utCtx, func(u *unit) error {
		for _, id := range []string{"OTHER", "HALL"} { // touched in the opposite order
			c := u.closures[id]
			if _, err := c.Cleared(utT0); err != nil {
				return err
			}
			u.touchC(c)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, s := range h.closures.saved {
		order = append(order, s.AreaID)
	}
	if !reflect.DeepEqual(order, []string{"HALL", "OTHER"}) {
		t.Fatalf("saved in order %v, want HALL then OTHER", order)
	}
}

// The closures are read and written with the unit's own context: on Postgres that is the one holding the
// transaction.
func TestTheClosuresAreReadAndWrittenWithTheUnitsContext(t *testing.T) {
	h := newClosureH(t, hallSpec(), nil)
	h.seed(t, clearingHall())
	f := faulty(t, h)
	ctx := context.WithValue(utCtx, unitCtxKey{}, "the unit")
	err := h.svc.inFleet(ctx, func(u *unit) error {
		c := u.closures["HALL"]
		evs, _ := c.Cleared(utT0)
		u.raise(evs...)
		u.touchC(c)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.listCtx) != 1 || f.listCtx[0] != "the unit" || len(f.saveCtx) != 1 || f.saveCtx[0] != "the unit" {
		t.Fatalf("list contexts %v, save contexts %v, want the unit's", f.listCtx, f.saveCtx)
	}
}
