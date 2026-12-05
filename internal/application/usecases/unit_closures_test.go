package usecases

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/adapters/outbound/memory"
	"github.com/IQVO/amr-fleet-control/internal/application/ports"
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
)

// The unit of work loads the area closures of a map that has areas and saves the ones a command touched, in
// its own transaction, before the outbox append.

// countingClosures counts the calls that reach the closures port.
type countingClosures struct {
	ports.Closures
	lists int
	saved []closure.State
}

func (c *countingClosures) List(ctx context.Context, fleetID string) ([]closure.State, error) {
	c.lists++
	return c.Closures.List(ctx, fleetID)
}

func (c *countingClosures) Save(ctx context.Context, s closure.State) error {
	c.saved = append(c.saved, s)
	return c.Closures.Save(ctx, s)
}

// failingSink fails every append, to end a unit of work after its closures were flushed.
type failingSink struct{ err error }

func (f failingSink) Append(context.Context, ...any) error { return f.err }

type closureH struct {
	svc      *Service
	closures *countingClosures
	events   *memory.Events
	store    *memory.Store
}

func newClosureH(t *testing.T, spec fleetmap.Spec, sink func(*memory.Events) ports.EventSink) *closureH {
	t.Helper()
	m, err := fleetmap.New(spec)
	if err != nil {
		t.Fatal(err)
	}
	st := memory.NewStore()
	h := &closureH{store: st, events: memory.NewEvents(st), closures: &countingClosures{Closures: memory.NewClosures(st)}}
	var out ports.EventSink = h.events
	if sink != nil {
		out = sink(h.events)
	}
	h.svc, err = NewService(m, DefaultConfig(), Deps{UoW: memory.NewUnitOfWork(st), Fleets: memory.NewFleets(st), Robots: memory.NewRobots(st),
		Missions: memory.NewMissions(st), Closures: h.closures, Sink: out, Downlink: memory.NewDownlink(), Clock: memory.NewClock(utT0),
		IDs: memory.NewIDs("u"), Metrics: memory.NewMetrics(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *closureH) seed(t *testing.T, states ...closure.State) {
	t.Helper()
	for _, s := range states {
		if err := h.closures.Closures.Save(utCtx, s); err != nil {
			t.Fatal(err)
		}
	}
	h.closures.saved = nil
}

func clearingHall() closure.State {
	return closure.State{FleetID: "AMR1", AreaID: "HALL", ClosureID: "cl-1", Status: closure.StatusClearing, Reason: "maintenance",
		MapVersion: "v1", HandoffPointIDs: []string{"S1"}, RequestedAt: utT0}
}

func TestTheUnitLoadsTheClosureRowsOfAMapWithAreas(t *testing.T) {
	h := newClosureH(t, hallSpec(), nil)
	gone := closure.State{FleetID: "AMR1", AreaID: "GONE", ClosureID: "cl-9", Status: closure.StatusClosed, Reason: "old", MapVersion: "v0",
		HandoffPointIDs: []string{}, RequestedAt: utT0}
	h.seed(t, clearingHall(), gone)
	err := h.svc.inFleet(utCtx, func(u *unit) error {
		if len(u.closures) != 2 || u.closures["HALL"] == nil || u.closures["GONE"] == nil {
			t.Fatalf("closures = %v", u.closures)
		}
		if got := u.closures["HALL"].State(); !reflect.DeepEqual(got, clearingHall()) {
			t.Fatalf("HALL = %+v", got)
		}
		if u.closures["GONE"].Status() != closure.StatusClosed {
			t.Fatal("a row whose area is not in this map version must be kept as loaded")
		}
		return nil
	})
	if err != nil || h.closures.lists != 1 {
		t.Fatalf("err %v, lists %d", err, h.closures.lists)
	}
	if len(h.closures.saved) != 0 {
		t.Fatalf("a unit that touched nothing saved %+v", h.closures.saved)
	}
}

func TestTheUnitSavesATouchedClosureAndOnlyThat(t *testing.T) {
	h := newClosureH(t, hallSpec(), nil)
	other := clearingHall()
	other.AreaID, other.ClosureID = "OTHER", "cl-2"
	h.seed(t, clearingHall(), other)
	err := h.svc.inFleet(utCtx, func(u *unit) error {
		c := u.closures["HALL"]
		evs, err := c.Cleared(utT0)
		if err != nil {
			return err
		}
		u.raise(evs...)
		u.touchC(c)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := h.closures.Closures.List(utCtx, "AMR1")
	if len(rows) != 2 || rows[0].AreaID != "HALL" || rows[0].Status != closure.StatusClosed || rows[1].Status != closure.StatusClearing {
		t.Fatalf("rows = %+v", rows)
	}
	if len(h.closures.saved) != 1 || h.closures.saved[0].AreaID != "HALL" {
		t.Fatalf("saved = %+v, want only HALL", h.closures.saved)
	}
	if got := h.events.All(); len(got) != 2 {
		t.Fatalf("events = %+v, want the closed fact and the capacity change of the same unit", got)
	}
}

func TestTheUnitSavesTheClosuresInTheTransactionOfTheOutboxAppend(t *testing.T) {
	boom := errors.New("outbox down")
	h := newClosureH(t, hallSpec(), func(*memory.Events) ports.EventSink { return failingSink{err: boom} })
	h.seed(t, clearingHall())
	err := h.svc.inFleet(utCtx, func(u *unit) error {
		c := u.closures["HALL"]
		evs, _ := c.Cleared(utT0)
		u.raise(evs...)
		u.touchC(c)
		return nil
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if len(h.closures.saved) != 1 {
		t.Fatalf("the closure was not saved before the outbox append: %+v", h.closures.saved)
	}
	rows, _ := h.closures.Closures.List(utCtx, "AMR1")
	if len(rows) != 1 || rows[0].Status != closure.StatusClearing {
		t.Fatalf("a rolled-back unit left %+v", rows)
	}
}

func TestAnErroringCommandSavesNoClosure(t *testing.T) {
	h := newClosureH(t, hallSpec(), nil)
	h.seed(t, clearingHall())
	boom := errors.New("refused")
	err := h.svc.inFleet(utCtx, func(u *unit) error {
		c := u.closures["HALL"]
		_, _ = c.Reopen(utT0)
		u.touchC(c)
		return boom
	})
	if !errors.Is(err, boom) || len(h.closures.saved) != 0 {
		t.Fatalf("err %v, saved %+v", err, h.closures.saved)
	}
}

func TestAMapWithoutAreasNeverAsksForClosures(t *testing.T) {
	h := newClosureH(t, hallSpecWithoutAreas(), nil)
	err := h.svc.inFleet(utCtx, func(u *unit) error {
		if u.closures == nil || len(u.closures) != 0 {
			t.Fatalf("closures = %#v, want an empty map", u.closures)
		}
		return nil
	})
	if err != nil || h.closures.lists != 0 || len(h.closures.saved) != 0 {
		t.Fatalf("err %v, lists %d, saved %d", err, h.closures.lists, len(h.closures.saved))
	}
}

func TestNewServiceNamesAMissingClosuresDependency(t *testing.T) {
	m, err := fleetmap.New(hallSpec())
	if err != nil {
		t.Fatal(err)
	}
	st := memory.NewStore()
	_, err = NewService(m, DefaultConfig(), Deps{UoW: memory.NewUnitOfWork(st), Fleets: memory.NewFleets(st), Robots: memory.NewRobots(st),
		Missions: memory.NewMissions(st), Sink: memory.NewEvents(st), Downlink: memory.NewDownlink(), Clock: memory.NewClock(utT0),
		IDs: memory.NewIDs("u"), Metrics: memory.NewMetrics(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if !errors.Is(err, ErrInvalidConfig) || err == nil || !strings.Contains(err.Error(), "Closures") {
		t.Fatalf("err = %v", err)
	}
}
