package hearthd //nolint:testpackage // Tests exercise package-private assembly and lifecycle behavior.

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	automationsnats "github.com/mholtzscher/hearth/internal/modules/automations/nats"
)

func consumeRoot(t *testing.T, matched int, attrs ...attribute.KeyValue) sdktrace.ReadOnlySpan {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	tracer := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)).Tracer("test")
	_, span := tracer.Start(context.Background(), automationsnats.DeviceFactConsumeSpan)
	span.SetAttributes(attribute.Int(automationsnats.MatchedAutomationsAttribute, matched))
	span.SetAttributes(attrs...)
	span.End()
	return recorder.Ended()[0]
}

// This test protects what sampling may drop: a consume trace that matched an
// Automation or failed is always kept, and unmatched ones follow the
// configured ratio.
func TestUnmatchedFactSamplerKeepsMatchedAndFollowsRatio(t *testing.T) {
	t.Parallel()
	sampler := NewUnmatchedFactSampler()
	sampler.SetRatio(0)
	if !sampler.keep(consumeRoot(t, 2)) {
		t.Fatal("a matched consume trace was dropped")
	}
	if sampler.keep(consumeRoot(t, 0)) {
		t.Fatal("ratio 0 kept an unmatched consume trace")
	}
	if !sampler.keep(consumeRoot(t, 0, attribute.String("error.type", "admission_failed"))) {
		t.Fatal("a failed consume trace was dropped")
	}
	sampler.SetRatio(1)
	if !sampler.keep(consumeRoot(t, 0)) {
		t.Fatal("ratio 1 dropped an unmatched consume trace")
	}
}
