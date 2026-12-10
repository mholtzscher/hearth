package telemetry

import (
	"context"
	"sync"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// maxHeldSpans bounds how many spans of one undecided trace are held. A trace
// that grows past it is exported in full, so a runaway trace can never pile up
// in memory.
const maxHeldSpans = 512

// maxHeldTraces bounds how many undecided traces are held at once. Past it, a
// new filtered trace is exported unfiltered rather than held, so roots that
// never end cannot grow memory without bound.
const maxHeldTraces = 4096

// maxDroppedTraces bounds how many recently dropped traces are remembered, so
// a span that ends after its dropped root is dropped too.
const maxDroppedTraces = 1024

// RootSpanFilter decides, when a trace's root span ends, whether the whole
// trace is exported. It applies only to traces whose local root span has one
// of Names; every other span passes straight through. Keep receives the ended
// root span, so it can read attributes the operation set while it ran.
type RootSpanFilter struct {
	Names []string
	Keep  func(root sdktrace.ReadOnlySpan) bool
}

// Option configures Start.
type Option func(*options)

type options struct {
	filters []RootSpanFilter
}

// WithRootSpanFilter applies filter before spans are exported.
func WithRootSpanFilter(filter RootSpanFilter) Option {
	return func(config *options) { config.filters = append(config.filters, filter) }
}

// rootFilterProcessor holds the spans of each filtered trace until its root
// ends, then exports or drops them together.
type rootFilterProcessor struct {
	next    sdktrace.SpanProcessor
	filters map[string]func(sdktrace.ReadOnlySpan) bool
	mu      sync.Mutex
	held    map[trace.TraceID]*heldTrace
	// dropped remembers recently dropped traces, oldest first in droppedOrder.
	dropped      map[trace.TraceID]struct{}
	droppedOrder []trace.TraceID
}

type heldTrace struct {
	root  trace.SpanID
	keep  func(sdktrace.ReadOnlySpan) bool
	spans []sdktrace.ReadOnlySpan
}

func newRootFilterProcessor(next sdktrace.SpanProcessor, filters []RootSpanFilter) sdktrace.SpanProcessor {
	if len(filters) == 0 {
		return next
	}
	processor := &rootFilterProcessor{
		next: next, filters: map[string]func(sdktrace.ReadOnlySpan) bool{},
		held: map[trace.TraceID]*heldTrace{}, dropped: map[trace.TraceID]struct{}{},
	}
	for _, filter := range filters {
		if filter.Keep == nil {
			continue
		}
		for _, name := range filter.Names {
			processor.filters[name] = filter.Keep
		}
	}
	return processor
}

func (processor *rootFilterProcessor) OnStart(parent context.Context, span sdktrace.ReadWriteSpan) {
	if keep, filtered := processor.filters[span.Name()]; filtered && !span.Parent().IsValid() {
		processor.mu.Lock()
		if len(processor.held) < maxHeldTraces {
			processor.held[span.SpanContext().TraceID()] = &heldTrace{root: span.SpanContext().SpanID(), keep: keep}
		}
		processor.mu.Unlock()
	}
	processor.next.OnStart(parent, span)
}

func (processor *rootFilterProcessor) OnEnd(span sdktrace.ReadOnlySpan) {
	traceID := span.SpanContext().TraceID()
	processor.mu.Lock()
	held, ok := processor.held[traceID]
	if !ok {
		_, dropped := processor.dropped[traceID]
		processor.mu.Unlock()
		if !dropped {
			processor.next.OnEnd(span)
		}
		return
	}
	if span.SpanContext().SpanID() != held.root {
		if len(held.spans) < maxHeldSpans {
			held.spans = append(held.spans, span)
			processor.mu.Unlock()
			return
		}
		// Too large to hold: stop filtering and export what is held.
		delete(processor.held, traceID)
		processor.mu.Unlock()
		processor.forward(append(held.spans, span))
		return
	}
	delete(processor.held, traceID)
	keep := held.keep(span)
	if !keep {
		processor.rememberDropped(traceID)
	}
	processor.mu.Unlock()
	if keep {
		processor.forward(append(held.spans, span))
	}
}

// rememberDropped records a dropped trace, forgetting the oldest past
// maxDroppedTraces. The caller holds mu.
func (processor *rootFilterProcessor) rememberDropped(traceID trace.TraceID) {
	if len(processor.droppedOrder) == maxDroppedTraces {
		delete(processor.dropped, processor.droppedOrder[0])
		processor.droppedOrder = processor.droppedOrder[1:]
	}
	processor.dropped[traceID] = struct{}{}
	processor.droppedOrder = append(processor.droppedOrder, traceID)
}

func (processor *rootFilterProcessor) forward(spans []sdktrace.ReadOnlySpan) {
	for _, span := range spans {
		processor.next.OnEnd(span)
	}
}

// Shutdown exports the spans of traces still undecided, since their roots
// will never end now, then shuts down the next processor.
func (processor *rootFilterProcessor) Shutdown(ctx context.Context) error {
	processor.mu.Lock()
	held := processor.held
	processor.held = map[trace.TraceID]*heldTrace{}
	processor.mu.Unlock()
	for _, trace := range held {
		processor.forward(trace.spans)
	}
	return processor.next.Shutdown(ctx)
}

// ForceFlush flushes decided spans. Undecided traces stay held until their
// roots end, so a flush never splits a trace's keep or drop decision.
func (processor *rootFilterProcessor) ForceFlush(ctx context.Context) error {
	return processor.next.ForceFlush(ctx)
}
