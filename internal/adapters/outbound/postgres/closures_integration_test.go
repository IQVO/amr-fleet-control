//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/adapters/outbound/postgres"
	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/testing/pgtest"
)

func closureRow(fleet, area, id string, status closure.Status) closure.State {
	return closure.State{FleetID: fleet, AreaID: area, ClosureID: id, Status: status, Reason: "maintenance", MapVersion: "v1",
		HandoffPointIDs: []string{"CLR1", "PK1"}, RequestedAt: t0, ClearingSince: t0}
}

func TestClosuresSaveInsertsThenUpdatesTheSameRowAndRoundTripsEveryField(t *testing.T) {
	ctx := context.Background()
	repo := postgres.NewClosures(pgtest.Pool(t))
	if got, err := repo.List(ctx, "AMR1"); err != nil || len(got) != 0 {
		t.Fatalf("no rows yet: %v %v", got, err)
	}
	s := closureRow("AMR1", "HALL", "cl-1", closure.StatusClearing)
	if err := repo.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	got, err := repo.List(ctx, "AMR1")
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], s) {
		t.Fatalf("after insert = %+v %v, want %+v (nullable times come back as zero values)", got, err, s)
	}
	s.Status, s.ClearedAt, s.StalledAt, s.Stalled = closure.StatusClosed, t0.Add(time.Minute), t0.Add(30*time.Second), true
	if err := repo.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	got, _ = repo.List(ctx, "AMR1")
	s.Stalled = false // a CLOSED closure is not stalled: the flag holds only while CLEARING
	if len(got) != 1 || !reflect.DeepEqual(got[0], s) {
		t.Fatalf("after update = %+v, want one row %+v", got, s)
	}
	s.Status, s.ReopenedAt = closure.StatusClearing, t0.Add(2*time.Minute)
	s.ClosureID, s.Reason, s.MapVersion, s.HandoffPointIDs = "cl-2", "again", "v2", []string{}
	s.ClearingSince = t0.Add(3 * time.Minute)
	s.Stalled = true
	if err := repo.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	got, _ = repo.List(ctx, "AMR1")
	if len(got) != 1 || !reflect.DeepEqual(got[0], s) {
		t.Fatalf("after a second update = %+v, want %+v", got, s)
	}
}

func TestClosuresTimesAreStoredAndReadInUTC(t *testing.T) {
	ctx := context.Background()
	repo := postgres.NewClosures(pgtest.Pool(t))
	s := closureRow("AMR1", "HALL", "cl-1", closure.StatusClosed)
	s.RequestedAt, s.ClearedAt = t0.In(time.FixedZone("BRT", -3*3600)), t0.Add(time.Minute).In(time.FixedZone("BRT", -3*3600))
	if err := repo.Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	got, _ := repo.List(ctx, "AMR1")
	if !got[0].RequestedAt.Equal(t0) || got[0].RequestedAt.Location() != time.UTC || got[0].ClearedAt.Location() != time.UTC {
		t.Fatalf("times = %+v", got[0])
	}
}

func TestClosuresListOrdersByAreaIDAndFleetsAreIndependent(t *testing.T) {
	ctx := context.Background()
	repo := postgres.NewClosures(pgtest.Pool(t))
	for _, s := range []closure.State{closureRow("AMR1", "B", "cl-b", closure.StatusClosed), closureRow("AMR1", "A", "cl-a", closure.StatusClearing),
		closureRow("AMR2", "A", "cl-z", closure.StatusClearing)} {
		if err := repo.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := repo.List(ctx, "AMR1")
	if len(got) != 2 || got[0].AreaID != "A" || got[1].AreaID != "B" || got[0].ClosureID != "cl-a" {
		t.Fatalf("AMR1 = %+v", got)
	}
	other := closureRow("AMR2", "A", "cl-z", closure.StatusClosed)
	_ = repo.Save(ctx, other)
	if again, _ := repo.List(ctx, "AMR1"); !reflect.DeepEqual(again, got) {
		t.Fatalf("saving AMR2 changed AMR1: %+v", again)
	}
	if rows, _ := repo.List(ctx, "AMR2"); len(rows) != 1 || rows[0].Status != closure.StatusClosed {
		t.Fatalf("AMR2 = %+v", rows)
	}
}

func TestClosuresAnAbsentHandoffListIsStoredAsEmpty(t *testing.T) {
	ctx := context.Background()
	repo := postgres.NewClosures(pgtest.Pool(t))
	if err := repo.Save(ctx, closure.State{FleetID: "AMR1", AreaID: "A", Status: closure.StatusOpen}); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.List(ctx, "AMR1"); len(got) != 1 || got[0].HandoffPointIDs == nil || len(got[0].HandoffPointIDs) != 0 {
		t.Fatalf("rows = %+v", got)
	}
}

func TestClosuresTheDatabaseRefusesAnUnknownStatus(t *testing.T) {
	err := postgres.NewClosures(pgtest.Pool(t)).Save(context.Background(), closureRow("AMR1", "A", "cl-1", "BOGUS"))
	if err == nil {
		t.Fatal("a closure with an unknown status was stored")
	}
	var pgErr interface{ SQLState() string }
	if !errors.As(err, &pgErr) || pgErr.SQLState() != "23514" {
		t.Fatalf("err = %v, want SQLSTATE 23514 (check_violation)", err)
	}
}

func TestClosuresOnTheReadOnlyPoolListButCannotSave(t *testing.T) {
	ctx := context.Background()
	rw, ro := readOnlyPools(t)
	s := closureRow("AMR1", "A", "cl-1", closure.StatusClearing)
	if err := postgres.NewClosures(rw).Save(ctx, s); err != nil {
		t.Fatal(err)
	}
	got, err := postgres.NewClosures(ro).List(ctx, "AMR1")
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], s) {
		t.Fatalf("list through the read-only pool = %+v %v", got, err)
	}
	assertReadOnlyRefusal(t, "Closures.Save", postgres.NewClosures(ro).Save(ctx, closureRow("AMR1", "B", "cl-2", closure.StatusClearing)))
	assertReadOnlyRefusal(t, "Closures.Save of an existing row", postgres.NewClosures(ro).Save(ctx, closureRow("AMR1", "A", "cl-9", closure.StatusClosed)))
	if after, _ := postgres.NewClosures(rw).List(ctx, "AMR1"); len(after) != 1 || after[0].ClosureID != "cl-1" {
		t.Fatalf("a refused save changed the table: %+v", after)
	}
}

func TestClosuresSaveJoinsTheUnitOfWorkAndRollsBackWithIt(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Pool(t)
	repo, uow := postgres.NewClosures(pool), postgres.NewUnitOfWork(pool)
	boom := errors.New("boom")
	err := uow.Do(ctx, func(ctx context.Context) error {
		if err := repo.Save(ctx, closureRow("AMR1", "A", "cl-1", closure.StatusClearing)); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if got, _ := repo.List(ctx, "AMR1"); len(got) != 0 {
		t.Fatalf("a rolled-back save survived: %+v", got)
	}
}

// A closure id names one area of one fleet: the table refuses the same id on another area, and a fleet's ids are its own.
func TestClosuresTheDatabaseRefusesAClosureIdOfAnotherArea(t *testing.T) {
	ctx := context.Background()
	repo := postgres.NewClosures(pgtest.Pool(t))
	if err := repo.Save(ctx, closureRow("AMR1", "HALL", "cl-1", closure.StatusClearing)); err != nil {
		t.Fatal(err)
	}
	err := repo.Save(ctx, closureRow("AMR1", "BAY", "cl-1", closure.StatusClearing))
	var pgErr interface{ SQLState() string }
	if !errors.As(err, &pgErr) || pgErr.SQLState() != "23505" {
		t.Fatalf("the same closure id on another area = %v, want SQLSTATE 23505 (unique_violation)", err)
	}
	if err := repo.Save(ctx, closureRow("AMR2", "HALL", "cl-1", closure.StatusClearing)); err != nil {
		t.Fatalf("the same closure id on another fleet = %v", err)
	}
	if err := repo.Save(ctx, closureRow("AMR1", "HALL", "cl-1", closure.StatusClosed)); err != nil {
		t.Fatalf("saving an area's own closure again = %v", err)
	}
}

func TestTheClosureReaderListsLikeClosuresAndItsTypeHasNoSave(t *testing.T) {
	ctx := context.Background()
	rw, ro := readOnlyPools(t)
	writer := postgres.NewClosures(rw)
	for _, s := range []closure.State{closureRow("AMR1", "B", "cl-b", closure.StatusClosed), closureRow("AMR1", "A", "cl-a", closure.StatusClearing),
		closureRow("AMR2", "A", "cl-z", closure.StatusClearing)} {
		if err := writer.Save(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	reader := postgres.NewClosureReader(ro)
	got, err := reader.List(ctx, "AMR1")
	want, _ := writer.List(ctx, "AMR1")
	if err != nil || len(got) != 2 || !reflect.DeepEqual(got, want) || got[0].AreaID != "A" || got[1].AreaID != "B" {
		t.Fatalf("reader list = %+v %v, want %+v", got, err, want)
	}
	if none, err := reader.List(ctx, "AMR3"); err != nil || len(none) != 0 {
		t.Fatalf("a fleet without rows = %+v %v", none, err)
	}
	typ := reflect.TypeOf(reader)
	if typ.NumMethod() != 1 || typ.Method(0).Name != "List" {
		t.Fatalf("the reader's method set has %d methods, want List only", typ.NumMethod())
	}
}
