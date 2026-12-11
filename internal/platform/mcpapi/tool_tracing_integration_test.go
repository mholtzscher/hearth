//go:build integration

package mcpapi_test

import (
	"context"
	"errors"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

// This test protects MCP trace readability: each tool call gets a span named
// after its tool with its outcome, a modeled failure records its stable code
// without failing the span, an unexpected failure fails it, and neither the
// arguments nor the error text are recorded.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestToolCallsRecordNamedSpans(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	server := mcpapi.New(mcpapi.Config{Name: "hearth", Version: "1.0.0", Logger: discardLogger()})
	results := map[string]error{
		"greet_ok":         nil,
		"greet_missing":    &mcpapi.ToolError{Code: "entity_not_found", Message: "entity not found"},
		"greet_unexpected": errors.New("SQLite unavailable: " + sensitiveSentinel),
	}
	for name, result := range results {
		mcpapi.Register(server, mcpapi.Tool[greetInput, greetOutput]{
			Name: name, Description: "Greet one person",
			Handler: func(context.Context, greetInput) (greetOutput, error) {
				return greetOutput{Greeting: "hello"}, result
			},
		})
	}
	session := connectSession(t, server.HTTPHandler())
	for name := range results {
		if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{
			Name: name, Arguments: map[string]any{"name": sensitiveSentinel},
		}); err != nil {
			t.Fatalf("call %s: %v", name, err)
		}
	}

	want := map[string]struct {
		failureCode string
		status      codes.Code
	}{
		"tools/call greet_ok":         {status: codes.Unset},
		"tools/call greet_missing":    {failureCode: "entity_not_found", status: codes.Unset},
		"tools/call greet_unexpected": {failureCode: "unexpected_error", status: codes.Error},
	}
	seen := 0
	for _, span := range recorder.Ended() {
		expected, ok := want[span.Name()]
		if !ok {
			continue
		}
		seen++
		assertToolSpanShape(t, span, expected.failureCode, expected.status)
	}
	if seen != len(want) {
		t.Fatalf("saw %d tool spans, want %d", seen, len(want))
	}
}

// This test protects the household agent's traces: its bridge reaches the
// catalog over an in-memory transport with no headers, so a tool call must
// continue the trace carried in _meta and appear under the caller's span.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestInMemoryToolCallContinuesCallerTraceFromMeta(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	server := mcpapi.New(mcpapi.Config{Name: "hearth", Version: "1.0.0", Logger: discardLogger()})
	mcpapi.Register(server, mcpapi.Tool[greetInput, greetOutput]{
		Name: "greet", Description: "Greet one person",
		Handler: func(context.Context, greetInput) (greetOutput, error) {
			return greetOutput{Greeting: "hello"}, nil
		},
	})
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Raw().Connect(t.Context(), serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "bridge"}, nil)
	session, err := client.Connect(t.Context(), clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	ctx, caller := provider.Tracer("test").Start(t.Context(), "caller")
	if _, err = session.CallTool(ctx, &mcp.CallToolParams{
		Meta: mcpapi.InjectTraceMeta(ctx, nil), Name: "greet", Arguments: map[string]any{"name": "world"},
	}); err != nil {
		t.Fatal(err)
	}
	caller.End()
	for _, span := range recorder.Ended() {
		if span.Name() != "tools/call greet" {
			continue
		}
		if span.Parent().SpanID() != caller.SpanContext().SpanID() {
			t.Fatalf("tools/call greet parent = %s, want the caller span %s",
				span.Parent().SpanID(), caller.SpanContext().SpanID())
		}
		return
	}
	t.Fatal("no tools/call greet span was recorded")
}

func assertToolSpanShape(
	t *testing.T,
	span sdktrace.ReadOnlySpan,
	failureCode string,
	status codes.Code,
) {
	t.Helper()
	attrs := map[string]string{}
	for _, attr := range span.Attributes() {
		attrs[string(attr.Key)] = attr.Value.String()
		if attr.Value.String() == sensitiveSentinel || span.Status().Description == sensitiveSentinel {
			t.Fatalf("span %q recorded request or error text", span.Name())
		}
	}
	if attrs["error.type"] != failureCode || span.Status().Code != status {
		t.Fatalf("span %q attrs = %v status = %v, want error.type %q status %v",
			span.Name(), attrs, span.Status().Code, failureCode, status)
	}
	if attrs["mcp.method.name"] != "tools/call" || attrs["gen_ai.tool.name"] == "" {
		t.Fatalf("span %q attrs = %v, want MCP method and tool name", span.Name(), attrs)
	}
	if _, present := attrs["hearth.outcome"]; present {
		t.Fatalf("span %q retains hearth.outcome", span.Name())
	}
}
