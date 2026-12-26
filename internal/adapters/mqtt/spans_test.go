package mqtt

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/IQVO/amr-fleet-control/internal/application/vda"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

func recordSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	sr := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr)))
	t.Cleanup(func() { otel.SetTracerProvider(tracenoop.NewTracerProvider()) })
	return sr
}

func TestARejectedRobotMessageFailsItsSpanWithoutQuotingThePayload(t *testing.T) {
	sr := recordSpans(t)
	var logs bytes.Buffer
	l := newFleetLink(nil, slog.New(slog.NewJSONHandler(&logs, nil)))
	for _, payload := range []string{
		`{"timestamp":"secret","version":"3.0.0","manufacturer":"EMU","serialNumber":"R1"}`,
		`{"version":"secret","manufacturer":"EMU","serialNumber":"R1"}`,
		`{"headerId":"secret"}`,
		`{"headerId":98765e999}`,
	} {
		l.dispatch(context.Background(), "vda5050/v3/EMU/R1/state", []byte(payload))
	}
	spans := sr.Ended()
	if len(spans) != 4 {
		t.Fatalf("spans = %d, want 4", len(spans))
	}
	for _, s := range spans {
		if s.SpanKind() != trace.SpanKindConsumer || s.Name() != "process vda5050/v3/+/+/state" || s.Status().Code != codes.Error {
			t.Errorf("span = %s %v %+v", s.Name(), s.SpanKind(), s.Status())
		}
		if d := s.Status().Description; strings.Contains(d, "secret") || strings.Contains(d, "98765") {
			t.Errorf("span quotes the payload: %s", d)
		}
	}
	if strings.Contains(logs.String(), "secret") || strings.Contains(logs.String(), "98765") {
		t.Errorf("logs quote the payload: %s", logs.String())
	}
}

func TestACommandPublishIsAChildOfTheUnitThatAskedForIt(t *testing.T) {
	sr := recordSpans(t)
	l := newFleetLink(nil, slog.New(slog.DiscardHandler))
	l.pub = func(string, []byte) error { return context.DeadlineExceeded }
	ctx, parent := otel.Tracer("test").Start(context.Background(), "unit")
	if err := l.SendOrder(ctx, vda.Order{Robot: robot.ID{Manufacturer: "EMU", SerialNumber: "R1"}}); err != nil {
		t.Fatal(err)
	}
	parent.End()
	l.send(context.Background(), <-l.out)
	spans := sr.Ended()
	if len(spans) != 2 || spans[1].SpanKind() != trace.SpanKindProducer ||
		spans[1].Parent().SpanID() != parent.SpanContext().SpanID() || spans[1].Status().Code != codes.Error {
		t.Fatalf("spans = %v", spans)
	}
}
