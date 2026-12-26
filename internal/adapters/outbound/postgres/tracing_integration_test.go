//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/IQVO/amr-fleet-control/internal/adapters/outbound/postgres"
	"github.com/IQVO/amr-fleet-control/internal/testing/pgtest"
)

func TestNewPoolTracesQueriesWithoutQuotingValues(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr)))
	t.Cleanup(func() { otel.SetTracerProvider(tracenoop.NewTracerProvider()) })
	ctx := context.Background()
	pool, err := postgres.NewPool(ctx, pgtest.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx, parent := otel.Tracer("test").Start(ctx, "parent")
	var n int
	err = pool.QueryRow(ctx, "SELECT CAST($1::text AS int)", "secret-value").Scan(&n)
	parent.End()
	if err == nil || !strings.Contains(err.Error(), "secret-value") {
		t.Fatalf("err = %v, want the driver error the caller still sees", err)
	}
	failed := false
	for _, s := range sr.Ended() {
		if s.InstrumentationScope().Name != "github.com/exaring/otelpgx" {
			continue
		}
		failed = failed || s.Status().Code == codes.Error
		if dump := fmt.Sprint(s.Status().Description, s.Attributes(), s.Events()); strings.Contains(dump, "secret-value") {
			t.Errorf("span %q quotes the value: %s", s.Name(), dump)
		}
	}
	if !failed {
		t.Fatal("no span records the query error")
	}
}
