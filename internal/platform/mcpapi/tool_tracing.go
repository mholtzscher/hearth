package mcpapi

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// tracerName is the instrumentation scope for MCP tool spans.
const tracerName = "github.com/mholtzscher/hearth/internal/platform/mcpapi"

// startToolSpan starts the span covering one tool call, named by the MCP
// semantic convention, such as "tools/call list_entities". It serves both the
// external /mcp endpoint, where it sits under the HTTP span, and the household
// agent's bridge, where it sits under agent.tool. Tool names are fixed
// registration literals, so they are safe span data; arguments are never
// recorded.
//
//nolint:spancheck // The caller ends the returned span.
func startToolSpan(ctx context.Context, name string) (context.Context, trace.Span) {
	return otel.Tracer(tracerName).Start(ctx, "tools/call "+name, trace.WithAttributes(
		attribute.String("mcp.method.name", "tools/call"),
		attribute.String("gen_ai.tool.name", name),
	))
}

// endToolSpan records the call outcome and ends the span. A modeled failure,
// such as an unknown ID, records its stable failure code without failing the
// span; hidden internal and unexpected failures mark it failed. Messages and
// causes are never recorded.
func endToolSpan(span trace.Span, err error) {
	defer span.End()
	if err == nil {
		span.SetAttributes(attribute.String("outcome", "succeeded"))
		return
	}
	span.SetAttributes(attribute.String("outcome", "failed"))
	modeled, isModeled := errors.AsType[*ToolError](err)
	switch {
	case isModeled && modeled.Code != CodeInternalError:
		span.SetAttributes(attribute.String("failure_code", modeled.Code))
	case isModeled:
		span.SetAttributes(attribute.String("failure_code", CodeInternalError))
		span.SetStatus(codes.Error, CodeInternalError)
	default:
		if _, isProtocol := errors.AsType[*jsonrpc.Error](err); isProtocol {
			span.SetStatus(codes.Error, "protocol_error")
			return
		}
		span.SetStatus(codes.Error, "unexpected_error")
	}
}
