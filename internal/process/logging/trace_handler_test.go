package logging_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"github.com/mholtzscher/hearth/internal/process/logging"
)

// This test protects log-to-trace correlation: records inside a recording span
// carry its IDs, while a remote span context from NATS headers, which exists
// even with tracing off, adds nothing.
func TestApplicationLoggerAddsTraceIDsOnlyForRecordingSpans(t *testing.T) {
	t.Parallel()
	provider := sdktrace.NewTracerProvider()
	recordingCtx, span := provider.Tracer("test").Start(context.Background(), "probe")
	t.Cleanup(func() { span.End() })
	remote := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{1}, SpanID: trace.SpanID{2}, TraceFlags: trace.FlagsSampled, Remote: true,
	})
	tests := []struct {
		name    string
		ctx     context.Context
		wantIDs bool
	}{
		{name: "recording span", ctx: recordingCtx, wantIDs: true},
		{name: "remote span context", ctx: trace.ContextWithRemoteSpanContext(context.Background(), remote)},
		{name: "no span", ctx: context.Background()},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var output bytes.Buffer
			logger, err := logging.NewApplicationLogger(&output, "hearthd", logging.LogOptions{Format: "json"})
			if err != nil {
				t.Fatal(err)
			}
			logger.With("component", "test").InfoContext(test.ctx, "probe")
			var record map[string]any
			if decodeErr := json.Unmarshal(output.Bytes(), &record); decodeErr != nil {
				t.Fatal(decodeErr)
			}
			_, hasTrace := record["trace_id"]
			_, hasSpan := record["span_id"]
			if hasTrace != test.wantIDs || hasSpan != test.wantIDs {
				t.Fatalf("record = %v, want trace fields %v", record, test.wantIDs)
			}
			if test.wantIDs && record["trace_id"] != span.SpanContext().TraceID().String() {
				t.Fatalf("trace_id = %v, want %s", record["trace_id"], span.SpanContext().TraceID())
			}
		})
	}
}
