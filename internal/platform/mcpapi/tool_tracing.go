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
// agent's in-memory bridge, where it is the only span for a bridged call. Tool
// names are fixed registration literals, so they are safe span data; arguments
// are never recorded.
//
//nolint:spancheck // The caller ends the returned span.
func startToolSpan(ctx context.Context, name string) (context.Context, trace.Span) {
	return otel.Tracer(tracerName).Start(ctx, "tools/call "+name, trace.WithAttributes(
		attribute.String("mcp.method.name", "tools/call"),
		attribute.String("gen_ai.tool.name", name),
	))
}

// endToolSpan records the MCP boundary's own error code and ends the span. A
// modeled failure, such as an unknown ID, sets its stable ToolError.Code
// without failing the span: the domain recorded the outcome. A protocol error,
// a hidden internal failure, or an unexpected failure that escaped modeling
// marks the span failed. Messages and causes are never recorded.
func endToolSpan(span trace.Span, err error) {
	defer span.End()
	if err == nil {
		return
	}
	code := "unexpected_error"
	fault := true
	if modeled, isModeled := errors.AsType[*ToolError](err); isModeled {
		code = modeled.Code
		// internal_error masks an unexpected server failure; other modeled
		// codes are domain rejections the caller can act on.
		fault = code == CodeInternalError
	} else if _, isProtocol := errors.AsType[*jsonrpc.Error](err); isProtocol {
		code = "protocol_error"
	}
	span.SetAttributes(attribute.String("error.type", code))
	if fault {
		span.SetStatus(codes.Error, code)
	}
}
