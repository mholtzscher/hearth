package telemetry //nolint:testpackage // Tests the package-private filtering processor.

import (
	"context"
	"fmt"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// This test protects trace-level sampling: a filtered trace is exported whole
// or dropped whole when its root ends, other traces pass through, and a trace
// too large to hold is exported rather than buffered without bound.
func TestRootFilterProcessorDecidesWholeTraces(t *testing.T) {
	t.Parallel()
	recorder := tracetest.NewSpanRecorder()
	keepNext := false
	processor := newRootFilterProcessor(recorder, []RootSpanFilter{{
		Names: []string{"filtered.root"},
		Keep:  func(sdktrace.ReadOnlySpan) bool { return keepNext },
	}})
	tracer := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(processor)).Tracer("test")
	runTrace := func(root string, children int) {
		ctx, span := tracer.Start(context.Background(), root)
		for i := range children {
			_, child := tracer.Start(ctx, fmt.Sprintf("child-%d", i))
			child.End()
		}
		span.End()
	}

	runTrace("filtered.root", 2)
	if got := len(recorder.Ended()); got != 0 {
		t.Fatalf("dropped trace exported %d spans", got)
	}
	keepNext = true
	runTrace("filtered.root", 2)
	if got := len(recorder.Ended()); got != 3 {
		t.Fatalf("kept trace exported %d spans, want 3", got)
	}
	keepNext = false
	runTrace("other.root", 1)
	if got := len(recorder.Ended()); got != 5 {
		t.Fatalf("unfiltered trace was held: %d spans exported, want 5", got)
	}
	runTrace("filtered.root", maxHeldSpans+1)
	// Every child and the root are exported.
	if want := 5 + maxHeldSpans + 2; len(recorder.Ended()) != want {
		t.Fatalf("oversized trace exported %d spans in total, want %d", len(recorder.Ended()), want)
	}
}

// This test protects the edges of whole-trace decisions: a span that ends
// after its dropped root is dropped too, and shutdown exports the spans of a
// trace whose root never ended instead of losing them.
func TestRootFilterProcessorHandlesLateSpansAndShutdown(t *testing.T) {
	t.Parallel()
	recorder := tracetest.NewSpanRecorder()
	processor := newRootFilterProcessor(recorder, []RootSpanFilter{{
		Names: []string{"filtered.root"},
		Keep:  func(sdktrace.ReadOnlySpan) bool { return false },
	}})
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(processor))
	tracer := provider.Tracer("test")

	ctx, root := tracer.Start(context.Background(), "filtered.root")
	_, late := tracer.Start(ctx, "late.child")
	root.End()
	late.End()
	if got := len(recorder.Ended()); got != 0 {
		t.Fatalf("late child of a dropped trace exported %d spans", got)
	}

	ctx, unfinished := tracer.Start(context.Background(), "filtered.root")
	_, child := tracer.Start(ctx, "child")
	child.End()
	if err := provider.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := len(recorder.Ended()); got != 1 {
		t.Fatalf("shutdown exported %d held spans, want 1", got)
	}
	unfinished.End()
}
