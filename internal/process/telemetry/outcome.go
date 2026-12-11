package telemetry

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
)

// Outcome is one terminal domain record, ready to report after its write
// commits. Modules map their own record into it; this package owns the one
// event shape and the one counter shape, so completion telemetry cannot drift
// between modules.
type Outcome struct {
	// Event is the stable dotted event name, such as "command.completed".
	Event string
	// Message is the short human-readable log message.
	Message string
	// Attrs carries the domain's canonical IDs and other flat fields. It must
	// not repeat status, the code field, or duration_ms, which this package
	// appends.
	Attrs []slog.Attr
	// Status is the domain's own status. An empty Status means the record is not
	// terminal, so nothing is reported and no counter point is added.
	Status string
	// CodeKey names the domain's own code field, "failure_code" or "reason_code".
	// An empty Code omits it from both outputs.
	CodeKey string
	// Code is the domain's stored failure or reason code.
	Code string
	// Duration is the operation's elapsed time. A nil Duration omits duration_ms;
	// a non-nil zero duration reports 0 ms.
	Duration *time.Duration
	// Counter is the operation's outcome counter, or nil to report only the event.
	Counter *OutcomeCounter
}

// ReportOutcome writes one Info completion event and increments its operation
// counter. It reports nothing for a non-terminal record, so every module treats
// an unmapped terminal state, a reset record, and an absent code the same way.
// A nil logger falls back to the process default, so reporting a committed
// record never panics.
func ReportOutcome(ctx context.Context, logger *slog.Logger, outcome Outcome) {
	if outcome.Status == "" {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}
	attributes := []slog.Attr{
		slog.String("event", outcome.Event),
		slog.String("status", outcome.Status),
	}
	attributes = append(attributes, outcome.Attrs...)
	if outcome.Code != "" && outcome.CodeKey != "" {
		attributes = append(attributes, slog.String(outcome.CodeKey, outcome.Code))
	}
	if outcome.Duration != nil {
		attributes = append(attributes, slog.Int64("duration_ms", outcome.Duration.Milliseconds()))
	}
	logger.LogAttrs(ctx, slog.LevelInfo, outcome.Message, attributes...)
	if outcome.Counter != nil {
		outcome.Counter.add(ctx, outcome.Status, outcome.CodeKey, outcome.Code)
	}
}

// OutcomeLogger returns logger, or the process default tagged with component
// when logger is nil. It is the one nil-logger policy for completion hooks.
func OutcomeLogger(logger *slog.Logger, component string) *slog.Logger {
	if logger != nil {
		return logger
	}
	return slog.Default().With(slog.String("component", component))
}

// OutcomeCounter counts one operation's terminal outcomes by status and, when
// present, the domain's own failure or reason code. Build one per operation with
// NewOutcomeCounter; it binds lazily to the global MeterProvider. Tests call
// Reset after installing their own MeterProvider.
type OutcomeCounter struct {
	name        string
	description string
	unit        string

	mutex   sync.Mutex
	once    sync.Once
	counter metric.Int64Counter
}

// NewOutcomeCounter declares one operation outcome counter. The instrument is
// built on first use so a test provider installed after process assembly still
// receives the data point.
func NewOutcomeCounter(name, description, unit string) *OutcomeCounter {
	return &OutcomeCounter{name: name, description: description, unit: unit}
}

// Reset discards the cached instrument so the next report builds against the
// current global MeterProvider. Tests call it only while no report is running.
func (counter *OutcomeCounter) Reset() {
	counter.mutex.Lock()
	defer counter.mutex.Unlock()
	counter.once = sync.Once{}
	counter.counter = nil
}

func (counter *OutcomeCounter) add(ctx context.Context, status, codeKey, code string) {
	attributes := []attribute.KeyValue{attribute.String("hearth.status", status)}
	if code != "" && codeKey != "" {
		attributes = append(attributes, attribute.String("hearth."+codeKey, code))
	}
	counter.instrument().Add(ctx, 1, metric.WithAttributes(attributes...))
}

func (counter *OutcomeCounter) instrument() metric.Int64Counter {
	counter.mutex.Lock()
	defer counter.mutex.Unlock()
	counter.once.Do(func() {
		instrument, err := otel.Meter(meterName).Int64Counter(
			counter.name,
			metric.WithDescription(counter.description),
			metric.WithUnit(counter.unit),
		)
		if err != nil {
			instrument = noop.Int64Counter{}
		}
		counter.counter = instrument
	})
	return counter.counter
}

// Skipped names a terminal row that could not be mapped into a completion
// record. Its Event is the completion event the row would have produced, and its
// Attrs identify the row by canonical ID.
type Skipped struct {
	Event string
	Attrs []slog.Attr
}

// Changed collects terminal records one transaction wrote so none is reported
// before Commit succeeds. A rollback or a no-op write never calls Report, so it
// reports nothing.
type Changed[T any] struct {
	values  []T
	skipped []Skipped
}

// Add collects one record the transaction actually changed.
func (changed *Changed[T]) Add(value T) {
	changed.values = append(changed.values, value)
}

// Skip collects one changed row that could not be mapped into a record. It is
// reported at Error after Commit instead, so mapping never vetoes the write.
func (changed *Changed[T]) Skip(skipped Skipped) {
	changed.skipped = append(changed.skipped, skipped)
}

// Report hands each collected record to hook and logs each skipped row. Call it
// only after Commit succeeds. component tags a skipped row's record because the
// persistence seam has no injected logger.
func (changed *Changed[T]) Report(ctx context.Context, component string, hook func(context.Context, T)) {
	for _, value := range changed.values {
		hook(ctx, value)
	}
	for _, skipped := range changed.skipped {
		reportSkipped(ctx, component, skipped)
	}
}

// reportSkipped diagnoses a terminal row that committed but could not become a
// completion event. The default logger is the only one available inside the
// persistence seam; the record still reaches stderr at the process level.
func reportSkipped(ctx context.Context, component string, skipped Skipped) {
	logger := OutcomeLogger(nil, component)
	attributes := []slog.Attr{
		slog.String("event", "completion.report_skipped"),
		slog.String("error_code", "completion_report_skipped"),
		slog.String("outcome_event", skipped.Event),
	}
	attributes = append(attributes, skipped.Attrs...)
	logger.LogAttrs(ctx, slog.LevelError, "completion report skipped", attributes...)
}
