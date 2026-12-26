package kafka

import (
	"context"

	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "github.com/IQVO/amr-fleet-control/internal/adapters/outbound/kafka"

// headerCarrier adapts kafka headers to the W3C propagator.
type headerCarrier struct{ headers *[]kafkago.Header }

func (c headerCarrier) Get(key string) string {
	for _, h := range *c.headers {
		if h.Key == key {
			return string(h.Value)
		}
	}
	return ""
}

func (c headerCarrier) Set(key, value string) {
	for i, h := range *c.headers {
		if h.Key == key {
			(*c.headers)[i].Value = []byte(value)
			return
		}
	}
	*c.headers = append(*c.headers, kafkago.Header{Key: key, Value: []byte(value)})
}

func (c headerCarrier) Keys() []string {
	keys := make([]string, len(*c.headers))
	for i, h := range *c.headers {
		keys[i] = h.Key
	}
	return keys
}

// startPublish starts the producer span of msg, a child of the trace stored in
// its outbox headers. A message that carried a traceparent leaves with the
// producer span's; one without stays byte-identical.
func startPublish(ctx context.Context, msg *kafkago.Message) trace.Span {
	carrier := headerCarrier{&msg.Headers}
	traced := carrier.Get("traceparent") != ""
	ctx = otel.GetTextMapPropagator().Extract(ctx, carrier)
	ctx, span := otel.Tracer(tracerName).Start(ctx, "send "+msg.Topic,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(
			attribute.String("messaging.system", "kafka"),
			attribute.String("messaging.destination.name", msg.Topic),
			attribute.String("messaging.operation.type", "send"),
		))
	if traced {
		otel.GetTextMapPropagator().Inject(ctx, carrier)
	}
	return span
}

// endPublish ends spans, marking them failed with a fixed reason (the send
// error itself reaches the relay's log).
func endPublish(spans []trace.Span, err error) {
	for _, s := range spans {
		if err != nil {
			s.SetStatus(codes.Error, "kafka write failed")
		}
		s.End()
	}
}

// publishError carries the failed publish's span context to the relay's log line.
type publishError struct {
	error
	sc trace.SpanContext
}

func (e publishError) Unwrap() error                  { return e.error }
func (e publishError) SpanContext() trace.SpanContext { return e.sc }
