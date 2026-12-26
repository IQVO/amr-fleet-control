package mqtt

import (
	"context"
	"errors"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/IQVO/amr-fleet-control/internal/adapters/vda5050"
	"github.com/IQVO/amr-fleet-control/internal/application/errdesc"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// VDA 5050 carries no W3C trace context, so a robot message starts its own trace
// and a command's publish span stays on this side of the broker (ADR 0010).
const tracerName = "github.com/IQVO/amr-fleet-control/internal/adapters/mqtt"

// startSpan starts "<operation> <topic template>"; name is one of the fixed
// VDA 5050 topic names, never a value read off the broker.
func startSpan(ctx context.Context, operation, name string, kind trace.SpanKind, id robot.ID) (context.Context, trace.Span) {
	destination := vda5050.Topic("+", "+", name)
	return otel.Tracer(tracerName).Start(ctx, operation+" "+destination, trace.WithSpanKind(kind), trace.WithAttributes(
		attribute.String("messaging.system", "mqtt"),
		attribute.String("messaging.destination.name", destination),
		attribute.String("messaging.operation.type", operation),
		attribute.String("amr.robot", lineBreaks.Replace(id.Key()))))
}

// lineBreaks keeps a broker-supplied identifier on one line.
var lineBreaks = strings.NewReplacer("\r", "", "\n", "")

// consumed reports whether the link applies messages of this topic name.
func consumed(name string) bool {
	return name == "state" || name == "connection" || name == "factsheet"
}

// describe is err for a log line or a span, without any payload value.
func describe(err error) string {
	if errors.Is(err, vda5050.ErrInvalidMessage) {
		var invalid interface{ Unwrap() []error }
		if errors.As(err, &invalid) {
			return vda5050.ErrInvalidMessage.Error() + ": " + errdesc.Describe(invalid.Unwrap()[1])
		}
	}
	return errdesc.Describe(err)
}

// fail marks span failed with err's value-free description.
func fail(span trace.Span, err error) {
	reason := describe(err)
	span.RecordError(errors.New(reason))
	span.SetStatus(codes.Error, reason)
}
