package postgres_test

// The read-only guarantee of the agent binaries' closure reader, checked without Docker, so `make check` fails
// when a write verb reaches the type or the port.

import (
	"reflect"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/adapters/outbound/postgres"
	"github.com/IQVO/amr-fleet-control/internal/application/ports"
)

func TestTheClosureReaderOfTheAgentBinariesHasListAndNothingElse(t *testing.T) {
	typ := reflect.TypeOf(postgres.NewClosureReader(nil))
	if typ.NumMethod() != 1 || typ.Method(0).Name != "List" {
		t.Errorf("postgres.ClosureReader has %d methods, want List only", typ.NumMethod())
	}
	port := reflect.TypeOf((*ports.ClosureReader)(nil)).Elem()
	if port.NumMethod() != 1 || port.Method(0).Name != "List" {
		t.Errorf("ports.ClosureReader has %d methods, want List only", port.NumMethod())
	}
}
