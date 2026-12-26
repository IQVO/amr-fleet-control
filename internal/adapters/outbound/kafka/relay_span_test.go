package kafka_test

import (
	"context"
	"errors"
	"testing"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/IQVO/amr-fleet-control/internal/adapters/outbound/kafka"
	"github.com/IQVO/amr-fleet-control/internal/application/outbox"
)

type failingWriter struct{}

func (failingWriter) WriteMessages(context.Context, ...kafkago.Message) error {
	return errors.New("broker down")
}

func TestEveryPublishedMessageHasOneProducerSpan(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(tracenoop.NewTracerProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
	})
	const parent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	w := &fakeWriter{}
	err := kafka.NewRelaySinkWithWriter(w).Send(context.Background(),
		outbox.Message{Topic: "t", Headers: []outbox.Header{{Key: "traceparent", Value: parent}}},
		outbox.Message{Topic: "t"})
	if err != nil {
		t.Fatal(err)
	}
	spans := sr.Ended()
	if len(spans) != 2 || spans[0].SpanKind() != trace.SpanKindProducer ||
		spans[0].Parent().SpanID().String() != "00f067aa0ba902b7" {
		t.Fatalf("spans = %v", spans)
	}
	want := "00-4bf92f3577b34da6a3ce929d0e0e4736-" + spans[0].SpanContext().SpanID().String() + "-01"
	if got := string(w.got[0].Headers[0].Value); got != want {
		t.Errorf("traceparent = %s, want %s", got, want)
	}
	if len(w.got[1].Headers) != 0 {
		t.Errorf("an untraced row gained headers: %v", w.got[1].Headers)
	}

	err = kafka.NewRelaySinkWithWriter(failingWriter{}).Send(context.Background(), outbox.Message{Topic: "t"})
	var traced interface{ SpanContext() trace.SpanContext }
	failed := sr.Ended()[2]
	if !errors.As(err, &traced) || traced.SpanContext().SpanID() != failed.SpanContext().SpanID() ||
		failed.Status().Code != codes.Error {
		t.Fatalf("err = %v, span status = %v", err, failed.Status())
	}
}
