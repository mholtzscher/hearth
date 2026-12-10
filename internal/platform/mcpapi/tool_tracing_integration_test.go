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
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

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
		"tools/call greet_unexpected": {status: codes.Error},
	}
	seen := 0
	for _, span := range recorder.Ended() {
		expected, ok := want[span.Name()]
		if !ok {
			continue
		}
		seen++
		attrs := map[string]string{}
		for _, attr := range span.Attributes() {
			attrs[string(attr.Key)] = attr.Value.String()
			if attr.Value.String() == sensitiveSentinel || span.Status().Description == sensitiveSentinel {
				t.Fatalf("span %q recorded request or error text", span.Name())
			}
		}
		if attrs["failure_code"] != expected.failureCode || span.Status().Code != expected.status {
			t.Fatalf("span %q attrs = %v status = %v, want failure_code %q status %v",
				span.Name(), attrs, span.Status().Code, expected.failureCode, expected.status)
		}
		if attrs["mcp.method.name"] != "tools/call" || attrs["gen_ai.tool.name"] == "" {
			t.Fatalf("span %q attrs = %v, want MCP method and tool name", span.Name(), attrs)
		}
	}
	if seen != len(want) {
		t.Fatalf("saw %d tool spans, want %d", seen, len(want))
	}
}
