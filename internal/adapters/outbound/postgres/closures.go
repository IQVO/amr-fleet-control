package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/IQVO/amr-fleet-control/internal/domain/closure"
)

// Closures is ports.Closures: one area_closures row per fleet and area. On a NewReadOnlyPool pool List
// works and Save fails with SQLSTATE 25006 like every write of this adapter.
type Closures struct{ pool *pgxpool.Pool }

func NewClosures(pool *pgxpool.Pool) *Closures { return &Closures{pool: pool} }

// ClosureReader is ports.ClosureReader: List only, the same query as Closures.List. The agent binaries hold
// this type, which has no Save.
type ClosureReader struct{ pool *pgxpool.Pool }

func NewClosureReader(pool *pgxpool.Pool) *ClosureReader { return &ClosureReader{pool: pool} }

const selectClosures = `SELECT area_id, closure_id, status, reason, map_version, handoff_point_ids,
	requested_at, cleared_at, reopened_at, stalled_at, clearing_since
	FROM area_closures WHERE fleet_id = $1 ORDER BY area_id`

// List answers the fleet's rows ordered by area id. stalled is derived: stalled_at is set and the status is
// CLEARING.
func (r *Closures) List(ctx context.Context, fleetID string) ([]closure.State, error) {
	return listClosures(ctx, r.pool, fleetID)
}

// List answers the fleet's rows ordered by area id, as Closures.List does.
func (r *ClosureReader) List(ctx context.Context, fleetID string) ([]closure.State, error) {
	return listClosures(ctx, r.pool, fleetID)
}

func listClosures(ctx context.Context, pool *pgxpool.Pool, fleetID string) ([]closure.State, error) {
	var out []closure.State
	err := query(ctx, pool, selectClosures, func(rows pgx.Rows) error {
		s := closure.State{FleetID: fleetID}
		var status string
		var handoffs []byte
		var requested, cleared, reopened, stalled, since *time.Time
		if err := rows.Scan(&s.AreaID, &s.ClosureID, &status, &s.Reason, &s.MapVersion, &handoffs,
			&requested, &cleared, &reopened, &stalled, &since); err != nil {
			return err
		}
		if err := json.Unmarshal(handoffs, &s.HandoffPointIDs); err != nil {
			return err
		}
		s.Status = closure.Status(status)
		s.RequestedAt, s.ClearedAt, s.ReopenedAt, s.StalledAt = timeOf(requested), timeOf(cleared), timeOf(reopened), timeOf(stalled)
		s.ClearingSince = timeOf(since)
		s.Stalled = stalled != nil && s.Status == closure.StatusClearing
		out = append(out, s)
		return nil
	}, fleetID)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Save upserts the row of the state's area. A zero time is stored as NULL.
func (r *Closures) Save(ctx context.Context, s closure.State) error {
	handoffs, err := json.Marshal(nonNilStrings(s.HandoffPointIDs))
	if err != nil {
		return err
	}
	_, err = exec(ctx, r.pool, `INSERT INTO area_closures (fleet_id, area_id, closure_id, status, reason, map_version,
		handoff_point_ids, requested_at, cleared_at, reopened_at, stalled_at, clearing_since)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (fleet_id, area_id) DO UPDATE SET closure_id = $3, status = $4, reason = $5, map_version = $6,
		handoff_point_ids = $7, requested_at = $8, cleared_at = $9, reopened_at = $10, stalled_at = $11, clearing_since = $12, updated_at = now()`,
		s.FleetID, s.AreaID, s.ClosureID, string(s.Status), s.Reason, s.MapVersion, handoffs,
		nullTime(s.RequestedAt), nullTime(s.ClearedAt), nullTime(s.ReopenedAt), nullTime(s.StalledAt), nullTime(s.ClearingSince))
	return err
}

// nullTime is the column value of a time: NULL for the zero time, else UTC.
func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}

// timeOf is the time of a nullable column: the zero time for NULL, else UTC.
func timeOf(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.UTC()
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
