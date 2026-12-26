package mcp

import (
	"context"
	"errors"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// tracerName is the instrumentation scope of the tool spans ("mcp.tool <name>").
const tracerName = "github.com/IQVO/amr-fleet-control/internal/adapters/inbound/mcp"

// toolNames bounds the span names: a client-chosen name outside it is "unknown".
var toolNames = []string{"get_fleet", "list_open_legs", "get_leg", "get_robot", "get_area_closure", "list_area_closures"}

// traceToolCalls runs every tools/call in one span, the calls the SDK refuses
// before a handler (unknown tool, invalid arguments) included. A failure records
// a slug only, never the detail, which can echo the model's input.
func traceToolCalls(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method != "tools/call" {
			return next(ctx, method, req)
		}
		name := "unknown"
		if p, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok && slices.Contains(toolNames, p.Name) {
			name = p.Name
		}
		ctx, span := otel.Tracer(tracerName).Start(ctx, "mcp.tool "+name, trace.WithAttributes(
			attribute.String("gen_ai.operation.name", "execute_tool"), attribute.String("gen_ai.tool.name", name)))
		defer span.End()
		res, err := next(ctx, method, req)
		if slug := failureSlug(res, err); slug != "" {
			span.RecordError(errors.New(slug))
			span.SetStatus(codes.Error, slug)
		}
		return res, err
	}
}

// failureSlug is "" for a successful call.
func failureSlug(res mcp.Result, err error) string {
	if err != nil {
		return "invalid-request"
	}
	r, ok := res.(*mcp.CallToolResult)
	if !ok || r == nil || !r.IsError {
		return ""
	}
	var te toolErr
	if errors.As(r.GetError(), &te) {
		return te.slug
	}
	return "invalid-request"
}
