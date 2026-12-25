// Package postgres provides pgxpool-backed implementations of the outbound
// ports plus a golang-migrate runner over the SQL migrations EMBEDDED in the
// top-level migrations package, so the binary needs no migrations directory on
// disk.
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/IQVO/amr-fleet-control/internal/adapters/outbound/pgtrace"
)

// MaxConns is this adapter's per-process connection ceiling.
const MaxConns = 10

// StatementTimeout bounds how long a single query may hold a connection.
// Every query here is a single-row read/write or one list page.
const StatementTimeout = "5s"

// poolName is db.client.connection.pool.name; each process opens one pool.
const poolName = "amr-fleet-control"

// NewPool opens a connection pool against databaseURL with MaxConns and
// StatementTimeout applied to every connection.
//
// carry (Task 13 review, plan 04 fleet item): behind PgBouncer (pool_mode=transaction) this
// session SET is unreliable, so every transaction also sets its timeouts LOCAL (begin).
func NewPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, err
	}

	config.MaxConns = MaxConns
	config.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET statement_timeout = '"+StatementTimeout+"'")
		return err
	}

	// Every pool is traced and reports its statistics (ADR 0010); setup of the
	// telemetry providers comes first in every binary.
	return pgtrace.Instrument(ctx, config, poolName)
}
