//go:build integration

package agent //nolint:testpackage // Tests drive the real service and inspect its terminal records.

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// assistantWithUsage answers with provider-reported token usage.
func assistantWithUsage(content string, calls []schema.ToolCall, input, output int) *schema.Message {
	message := schema.AssistantMessage(content, calls)
	message.ResponseMeta = &schema.ResponseMeta{Usage: &schema.TokenUsage{
		PromptTokens: input, CompletionTokens: output, TotalTokens: input + output,
	}}
	return message
}

// This test protects the turn completion record: a successful turn reports
// once after its final message commits, with its duration and the token totals
// accumulated over every model call.
func TestTurnCompletedReportsAccumulatedTokens(t *testing.T) {
	t.Parallel()
	calls := 0
	script := &scriptedTurnModel{generate: func(
		context.Context, []*schema.Message, ...model.Option,
	) (*schema.Message, error) {
		calls++
		if calls == 1 {
			return assistantWithUsage("", []schema.ToolCall{nativeTestCall("token-call", "noop", `{}`)}, 100, 10), nil
		}
		return assistantWithUsage("Done.", nil, 200, 20), nil
	}}
	service := newTurnService(t, script)
	service.tools = []tool.BaseTool{
		callbackTool{name: "noop", invoke: func(context.Context, string) (string, error) { return "ok", nil }},
	}
	var logs lockedBuffer
	service.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	conversation := mustCreateConversation(t, service)
	if _, err := service.SendMessage(t.Context(), conversation.ID, MessageInput{Text: "Count."}); err != nil {
		t.Fatal(err)
	}
	record := recordWithEvent(t, logs.String(), "agent.turn_completed")
	if record["status"] != turnStatusCompleted || record["conversation_id"] != conversation.ID {
		t.Fatalf("completion = %v, want completed for this conversation", record)
	}
	if record["input_tokens"] != float64(300) || record["output_tokens"] != float64(30) {
		t.Fatalf("completion tokens = %v/%v, want the accumulated totals",
			record["input_tokens"], record["output_tokens"])
	}
	if duration, ok := record["duration_ms"].(float64); !ok || duration < 0 {
		t.Fatalf("completion duration = %v, want integer milliseconds", record["duration_ms"])
	}
	for _, field := range []string{"stage", "failure_code"} {
		if _, present := record[field]; present {
			t.Fatalf("completed turn carries %s: %v", field, record)
		}
	}
	assertNoRecordWithEvent(t, logs.String(), "agent.turn_failed")
}

// This test protects the failure/cancellation distinction: an error that merely
// carries a dependency's context cancellation is a failure, because the turn
// owner did not cancel it.
func TestTurnDependencyCancellationIsAFailure(t *testing.T) {
	t.Parallel()
	service := newTurnService(t, failingChatModel{err: context.Canceled})
	var logs lockedBuffer
	service.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	conversation := mustCreateConversation(t, service)
	if _, err := service.SendMessage(
		t.Context(),
		conversation.ID,
		MessageInput{Text: "synthetic request"},
	); !errors.Is(err, context.Canceled) {
		t.Fatalf("turn error = %v, want the provider cancellation", err)
	}
	completion := recordWithEvent(t, logs.String(), "agent.turn_completed")
	if completion["status"] != turnStatusFailed || completion["stage"] != turnStageModel ||
		completion["failure_code"] != "model_call_failed" {
		t.Fatalf("completion = %v, want a model failure", completion)
	}
	recordWithEvent(t, logs.String(), "agent.turn_failed")
}

// This test protects outcome monitoring independent of the log level: the same
// completion report increments hearth.agent.turns by status and failure code.
//
//nolint:paralleltest // Replaces the process-wide MeterProvider and the counter.
func TestTurnCompletedCounterCountsEveryStatus(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	turnsCounter.Reset()
	t.Cleanup(func() {
		otel.SetMeterProvider(noop.NewMeterProvider())
		turnsCounter.Reset()
	})
	logger := slog.New(slog.NewJSONHandler(&lockedBuffer{}, nil))

	successService := newTurnService(t, usageChatModel{})
	successService.logger = logger
	successConversation := mustCreateConversation(t, successService)
	if _, err := successService.SendMessage(
		t.Context(), successConversation.ID, MessageInput{Text: "Count."},
	); err != nil {
		t.Fatal(err)
	}

	failureService := newTurnService(t, failingChatModel{err: errors.New("synthetic provider failure")})
	failureService.logger = logger
	failureConversation := mustCreateConversation(t, failureService)
	if _, err := failureService.SendMessage(
		t.Context(), failureConversation.ID, MessageInput{Text: "Fail."},
	); err == nil {
		t.Fatal("failing model produced a reply")
	}

	chatModel := newFakeChatModel("unused")
	cancelService := newTurnService(t, chatModel)
	cancelService.logger = logger
	cancelConversation := mustCreateConversation(t, cancelService)
	done := make(chan error, 1)
	go func() {
		_, err := cancelService.SendMessage(
			context.Background(), cancelConversation.ID, MessageInput{Text: "Cancel."},
		)
		done <- err
	}()
	<-chatModel.started
	if err := cancelService.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.As(err, &turnCancellationError{}) {
		t.Fatalf("cancelled turn error = %v, want the owner cancellation", err)
	}

	points := collectTurnCounter(t, reader)
	assertTurnCounterPoint(t, points, map[string]string{
		"hearth.status": turnStatusCompleted,
	})
	assertTurnCounterPoint(t, points, map[string]string{
		"hearth.status":       turnStatusFailed,
		"hearth.failure_code": "model_call_failed",
	})
	assertTurnCounterPoint(t, points, map[string]string{
		"hearth.status": turnStatusCancelled,
	})
	if len(points) != 3 {
		t.Fatalf("hearth.agent.turns points = %d, want one per status", len(points))
	}
}

func collectTurnCounter(t *testing.T, reader *sdkmetric.ManualReader) []metricdata.DataPoint[int64] {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	for _, scope := range data.ScopeMetrics {
		for _, recorded := range scope.Metrics {
			if recorded.Name != "hearth.agent.turns" {
				continue
			}
			sum, ok := recorded.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatalf("hearth.agent.turns data = %T, want an int64 sum", recorded.Data)
			}
			return sum.DataPoints
		}
	}
	t.Fatal("hearth.agent.turns was not recorded")
	return nil
}

func assertTurnCounterPoint(t *testing.T, points []metricdata.DataPoint[int64], want map[string]string) {
	t.Helper()
	for _, point := range points {
		if attributesEqual(point.Attributes, want) && point.Value == 1 {
			return
		}
	}
	t.Fatalf("hearth.agent.turns has no point %v with value 1: %v", want, points)
}

func attributesEqual(set attribute.Set, want map[string]string) bool {
	attributes := set.ToSlice()
	if len(attributes) != len(want) {
		return false
	}
	for key, value := range want {
		got, ok := set.Value(attribute.Key(key))
		if !ok || got.AsString() != value {
			return false
		}
	}
	return true
}
