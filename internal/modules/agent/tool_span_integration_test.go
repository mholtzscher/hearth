//go:build integration

package agent //nolint:testpackage // Tests inspect the spans the real service records.

import (
	"context"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

// This test protects the collapsed MCP boundary: a tool call bridged to
// Hearth's own catalog records only the tools/call span, directly under the
// turn, while a native tool keeps agent.tool.
//
//nolint:paralleltest,gocognit // Replaces the process-wide TracerProvider and covers both boundaries.
func TestToolCallSpansFollowTheBoundary(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	for _, testCase := range []struct {
		name    string
		bridged bool
	}{{name: "bridged", bridged: true}, {name: "native", bridged: false}} {
		t.Run(testCase.name, func(t *testing.T) {
			toolName := "native_probe"
			if testCase.bridged {
				toolName = "echo_text"
			}
			calls := 0
			script := &scriptedTurnModel{generate: func(
				context.Context, []*schema.Message, ...model.Option,
			) (*schema.Message, error) {
				calls++
				if calls == 1 {
					return schema.AssistantMessage(
						"", []schema.ToolCall{nativeTestCall("span-call", toolName, `{}`)},
					), nil
				}
				return schema.AssistantMessage("Done.", nil), nil
			}}
			service := newTurnService(t, script)
			if testCase.bridged {
				service.tools = mustBridgeTools(t, newBridgeTestServer())
			} else {
				service.tools = []tool.BaseTool{
					callbackTool{name: toolName, invoke: func(context.Context, string) (string, error) {
						return "ok", nil
					}},
				}
			}
			conversation := mustCreateConversation(t, service)
			before := len(recorder.Ended())
			if _, err := service.SendMessage(
				t.Context(), conversation.ID, MessageInput{Text: "Call it."},
			); err != nil {
				t.Fatal(err)
			}
			spans := recorder.Ended()[before:]

			turns := spansNamed(spans, "agent.turn")
			if len(turns) != 1 {
				t.Fatalf("agent.turn spans = %d, want one", len(turns))
			}
			if got, ok := spanAttributeValue(turns[0], "hearth.agent.conversation.id"); !ok || got != conversation.ID {
				t.Fatalf("turn conversation = %q, %t, want %q", got, ok, conversation.ID)
			}

			boundaryName := "agent.tool"
			if testCase.bridged {
				boundaryName = "tools/call " + toolName
			}
			boundaries := spansNamed(spans, boundaryName)
			if len(boundaries) != 1 {
				t.Fatalf("%s spans = %d, want one", boundaryName, len(boundaries))
			}
			if boundaries[0].Parent().SpanID() != turns[0].SpanContext().SpanID() {
				t.Fatalf("%s parent = %s, want the turn span", boundaryName, boundaries[0].Parent().SpanID())
			}
			duplicate := "agent.tool"
			if !testCase.bridged {
				duplicate = "tools/call " + toolName
			}
			if extra := spansNamed(spans, duplicate); len(extra) != 0 {
				t.Fatalf("duplicate %s spans = %d, want none", duplicate, len(extra))
			}
			for _, span := range spans {
				if _, present := spanAttributeValue(span, "hearth.outcome"); present {
					t.Fatalf("span %q carries hearth.outcome", span.Name())
				}
			}
		})
	}
}

func spansNamed(spans []sdktrace.ReadOnlySpan, name string) []sdktrace.ReadOnlySpan {
	matched := []sdktrace.ReadOnlySpan{}
	for _, span := range spans {
		if span.Name() == name {
			matched = append(matched, span)
		}
	}
	return matched
}

func spanAttributeValue(span sdktrace.ReadOnlySpan, key string) (string, bool) {
	for _, attr := range span.Attributes() {
		if string(attr.Key) == key {
			return attr.Value.AsString(), true
		}
	}
	return "", false
}
