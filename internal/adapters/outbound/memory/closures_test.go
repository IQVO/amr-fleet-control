package memory_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/adapters/outbound/memory"
	"github.com/IQVO/amr-fleet-control/internal/application/ports"
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
)

var _ ports.Closures = (*memory.Closures)(nil)

func closureState(fleet, area, id string, status closure.Status) closure.State {
	return closure.State{FleetID: fleet, AreaID: area, ClosureID: id, Status: status, Reason: "maintenance", MapVersion: "v1",
		HandoffPointIDs: []string{"CLR1", "PK1"}, RequestedAt: t0}
}

func TestClosuresSaveInsertsAndSaveAgainUpdatesTheSameRow(t *testing.T) {
	ctx := context.Background()
	c := memory.NewClosures(memory.NewStore())
	if got, err := c.List(ctx, "AMR1"); err != nil || len(got) != 0 {
		t.Fatalf("an empty store lists %v %v", got, err)
	}
	s := closureState("AMR1", "HALL", "cl-1", closure.StatusClearing)
	if err := c.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	s.Status, s.ClearedAt = closure.StatusClosed, t0.Add(time.Minute)
	if err := c.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	got, _ := c.List(ctx, "AMR1")
	if len(got) != 1 || !reflect.DeepEqual(got[0], s) {
		t.Fatalf("list = %+v, want one row %+v", got, s)
	}
}

func TestClosuresListOrdersByAreaAndKeepsFleetsApart(t *testing.T) {
	ctx := context.Background()
	c := memory.NewClosures(memory.NewStore())
	for _, s := range []closure.State{closureState("AMR1", "B", "cl-b", closure.StatusClosed), closureState("AMR1", "A", "cl-a", closure.StatusClearing),
		closureState("AMR2", "A", "cl-z", closure.StatusClearing)} {
		if err := c.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := c.List(ctx, "AMR1")
	if len(got) != 2 || got[0].AreaID != "A" || got[1].AreaID != "B" || got[0].ClosureID != "cl-a" {
		t.Fatalf("AMR1 = %+v", got)
	}
	if other, _ := c.List(ctx, "AMR2"); len(other) != 1 || other[0].ClosureID != "cl-z" {
		t.Fatalf("AMR2 = %+v", other)
	}
}

func TestClosuresDeriveStalledAsThePostgresRowDoes(t *testing.T) {
	ctx := context.Background()
	c := memory.NewClosures(memory.NewStore())
	stalled := closureState("AMR1", "A", "cl-1", closure.StatusClearing)
	stalled.Stalled, stalled.StalledAt = true, t0.Add(time.Minute)
	reopened := stalled
	reopened.AreaID, reopened.Status = "B", closure.StatusOpen
	for _, s := range []closure.State{stalled, reopened} {
		if err := c.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := c.List(ctx, "AMR1")
	if !got[0].Stalled || got[1].Stalled || got[1].StalledAt.IsZero() {
		t.Fatalf("stalled = %v / %v (a reopened row keeps its stall time but is not stalled): %+v", got[0].Stalled, got[1].Stalled, got)
	}
}

func TestClosuresStoreACopy(t *testing.T) {
	ctx := context.Background()
	c := memory.NewClosures(memory.NewStore())
	s := closureState("AMR1", "A", "cl-1", closure.StatusClearing)
	_ = c.Save(ctx, s)
	s.HandoffPointIDs[0] = "Z"
	got, _ := c.List(ctx, "AMR1")
	got[0].HandoffPointIDs[1] = "Y"
	again, _ := c.List(ctx, "AMR1")
	if !reflect.DeepEqual(again[0].HandoffPointIDs, []string{"CLR1", "PK1"}) {
		t.Fatalf("the store shares a slice with its callers: %v", again[0].HandoffPointIDs)
	}
	empty := closure.State{FleetID: "AMR1", AreaID: "E", Status: closure.StatusOpen}
	_ = c.Save(ctx, empty)
	rows, _ := c.List(ctx, "AMR1")
	if rows[1].HandoffPointIDs == nil {
		t.Fatal("an absent handoff list comes back nil")
	}
}

func TestClosuresRollBackWithTheUnitOfWork(t *testing.T) {
	ctx := context.Background()
	s := memory.NewStore()
	c, uow := memory.NewClosures(s), memory.NewUnitOfWork(s)
	boom := errors.New("boom")
	err := uow.Do(ctx, func(ctx context.Context) error {
		_ = c.Save(ctx, closureState("AMR1", "A", "cl-1", closure.StatusClearing))
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if got, _ := c.List(ctx, "AMR1"); len(got) != 0 {
		t.Fatalf("a rolled-back save survived: %+v", got)
	}
	if err := uow.Do(ctx, func(ctx context.Context) error {
		return c.Save(ctx, closureState("AMR1", "A", "cl-1", closure.StatusClearing))
	}); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.List(ctx, "AMR1"); len(got) != 1 {
		t.Fatalf("a committed save is missing: %+v", got)
	}
}

// TIMESTAMPTZ keeps microseconds: the double cuts the times the same way, so a row reads back alike from both.
func TestClosuresSaveKeepsTimesToTheMicrosecond(t *testing.T) {
	ctx := context.Background()
	c := memory.NewClosures(memory.NewStore())
	at := time.Date(2026, 12, 5, 8, 0, 0, 123456789, time.UTC)
	s := closureState("AMR1", "HALL", "cl-1", closure.StatusClearing)
	s.RequestedAt, s.ClearedAt, s.ReopenedAt, s.StalledAt = at, at.Add(time.Second), at.Add(2*time.Second), at.Add(3*time.Second)
	s.ClearingSince = at.Add(4 * time.Second)
	if err := c.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	got, _ := c.List(ctx, "AMR1")
	want := []time.Time{at.Truncate(time.Microsecond), at.Add(time.Second).Truncate(time.Microsecond),
		at.Add(2 * time.Second).Truncate(time.Microsecond), at.Add(3 * time.Second).Truncate(time.Microsecond),
		at.Add(4 * time.Second).Truncate(time.Microsecond)}
	have := []time.Time{got[0].RequestedAt, got[0].ClearedAt, got[0].ReopenedAt, got[0].StalledAt, got[0].ClearingSince}
	for i := range want {
		if !have[i].Equal(want[i]) {
			t.Fatalf("time %d = %v, want %v", i, have[i], want[i])
		}
	}
}
