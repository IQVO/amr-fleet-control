package postgres

import (
	"reflect"
	"strings"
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

// The type assertion above refuses only the FULL ports.Fleets (Lock AND Save): a type that grew Save
// alone, or Lock alone, is not ports.Fleets and passes it. So the method set itself is pinned here, on
// the pointer type: Get has a pointer receiver, and so would any Lock or Save that grew on it.
func TestReservationsExposesGetAndNothingElse(t *testing.T) {
	tp := reflect.TypeOf((*Reservations)(nil))
	var got []string
	for i := 0; i < tp.NumMethod(); i++ {
		got = append(got, tp.Method(i).Name)
	}
	if strings.Join(got, ",") != "Get" {
		t.Fatalf("*postgres.Reservations has methods %v, want exactly [Get]: the agent roots get no Lock and no Save", got)
	}
}
