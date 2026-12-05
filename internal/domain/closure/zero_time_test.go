package closure_test

import (
	"errors"
	"testing"
	"time"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// A command that would change the closure needs the time it happened; a zero time would be stored as no time.
func TestACommandThatChangesTheClosureRefusesAZeroTime(t *testing.T) {
	closed := func(t *testing.T) *closure.AreaClosure {
		c := clearing(t)
		if _, err := c.Cleared(t1); err != nil {
			t.Fatal(err)
		}
		return c
	}
	cases := map[string]struct {
		build func(*testing.T) *closure.AreaClosure
		do    func(*closure.AreaClosure) ([]any, error)
	}{
		"cleared": {clearing, func(c *closure.AreaClosure) ([]any, error) { return c.Cleared(time.Time{}) }},
		"revert":  {closed, func(c *closure.AreaClosure) ([]any, error) { return c.Revert(time.Time{}, nil) }},
		"reopen":  {clearing, func(c *closure.AreaClosure) ([]any, error) { return c.Reopen(time.Time{}) }},
		"stall":   {clearing, func(c *closure.AreaClosure) ([]any, error) { return c.Stall(time.Time{}, nil) }},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := tc.build(t)
			before := c.State()
			evs, err := tc.do(c)
			if !errors.Is(err, closure.ErrInvalidClosure) || evs != nil {
				t.Fatalf("got %v, %v", evs, err)
			}
			if got := c.State(); got.Status != before.Status || got.Stalled != before.Stalled || !got.StalledAt.Equal(before.StalledAt) ||
				!got.ClearedAt.Equal(before.ClearedAt) || !got.ReopenedAt.Equal(before.ReopenedAt) {
				t.Fatalf("a refused command changed the closure: %+v -> %+v", before, got)
			}
		})
	}
}

// The no-op paths answer before the time is looked at: the tick may call them every second.
func TestTheNoOpPathsDoNotLookAtTheTime(t *testing.T) {
	open := closure.Open("AMR1", "HALL")
	if evs, err := open.Reopen(time.Time{}); evs != nil || err != nil {
		t.Fatalf("reopen of an open area = %v, %v", evs, err)
	}
	if evs, err := open.Stall(time.Time{}, nil); evs != nil || err != nil {
		t.Fatalf("stall outside clearing = %v, %v", evs, err)
	}
	c := clearing(t)
	if _, err := c.Stall(t1, []robot.ID{r("R1")}); err != nil {
		t.Fatal(err)
	}
	if evs, err := c.Stall(time.Time{}, nil); evs != nil || err != nil {
		t.Fatalf("a second stall = %v, %v", evs, err)
	}
}

// The stalled flag holds only while the area is CLEARING, as the stored row says; the time of the stall is kept.
func TestTheStalledFlagEndsWhenTheAreaClosesOrReopens(t *testing.T) {
	for name, end := range map[string]func(*closure.AreaClosure) error{
		"cleared": func(c *closure.AreaClosure) error { _, err := c.Cleared(t2); return err },
		"reopen":  func(c *closure.AreaClosure) error { _, err := c.Reopen(t2); return err },
	} {
		t.Run(name, func(t *testing.T) {
			c := clearing(t)
			if _, err := c.Stall(t1, []robot.ID{r("R1")}); err != nil {
				t.Fatal(err)
			}
			if err := end(c); err != nil {
				t.Fatal(err)
			}
			if c.Stalled() || !c.StalledAt().Equal(t1) {
				t.Fatalf("stalled %v at %v, want false and the time kept", c.Stalled(), c.StalledAt())
			}
			if got := closure.Rehydrate(c.State()).State(); got.Stalled != c.Stalled() {
				t.Fatalf("the state before the save (%v) differs from the state after the load", c.Stalled())
			}
		})
	}
}
