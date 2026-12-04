package postgres

import (
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/application/ports"
)

// Reservations is the fleet row's read for the read-only agent surfaces: it is ports.Reservations and
// nothing else.
var _ ports.Reservations = (*Reservations)(nil)

// A reader (cmd/mcp, cmd/a2a) wired with postgres.NewReservations gets no Lock and no Save: the type
// must never grow into ports.Fleets.
func TestReservationsIsGetOnly(t *testing.T) {
	if _, ok := any((*Reservations)(nil)).(ports.Fleets); ok {
		t.Fatal("*postgres.Reservations must not be ports.Fleets: the agent roots get no Lock and no Save")
	}
}
