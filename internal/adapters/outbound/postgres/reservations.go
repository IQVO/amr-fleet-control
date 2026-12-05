package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/IQVO/amr-fleet-control/internal/application/fleetrow"
)

// Reservations is ports.Reservations and nothing else: the fleet row read without a lock, for the
// read-only agent surfaces (ADR 0006), whose fleet view lists the areas with the robots inside them
// (ADR 0007). It has no Lock and no Save; on a NewReadOnlyPool pool its statement runs in a
// BEGIN READ ONLY transaction (inTx -> begin -> txOptions).
type Reservations struct{ pool *pgxpool.Pool }

func NewReservations(pool *pgxpool.Pool) *Reservations { return &Reservations{pool: pool} }

// Get reads the fleet row; false = no row yet. The same SELECT as Fleets.Get, without the lock.
func (r *Reservations) Get(ctx context.Context, fleetID string) (fleetrow.Record, bool, error) {
	return readFleet(ctx, r.pool, fleetID, "")
}
