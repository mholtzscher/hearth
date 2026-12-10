package telemetry

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
)

// meterName is the instrumentation scope for telemetry's own metrics.
const meterName = "github.com/mholtzscher/hearth/internal/process/telemetry"

// failureSummaryInterval is how often continuing export failures are summarized.
const failureSummaryInterval = time.Minute

// failureReporter makes export failures visible at the default log level
// without flooding it: the first failure logs at Warn, and while failures
// continue, a Warn summary with the count follows once per interval. Error
// text can carry the endpoint URL, so only fixed codes and counts are logged.
// Its "telemetry." events stay on stderr: the logging package never exports
// them, so a failing pipeline never reports through itself.
type failureReporter struct {
	logger   *slog.Logger
	counter  metric.Int64Counter
	interval time.Duration
	failures atomic.Int64
	reported atomic.Bool
	stop     chan struct{}
	done     sync.WaitGroup
}

func newFailureReporter(logger *slog.Logger, interval time.Duration) *failureReporter {
	// The instrument cannot fail to build on the global meter; a nil-safe
	// no-op counter keeps Handle simple if it ever does.
	counter, err := otel.Meter(meterName).Int64Counter("hearth.telemetry.export.failures",
		metric.WithDescription("Failed OpenTelemetry SDK operations, almost always exports."),
		metric.WithUnit("{failure}"))
	if err != nil {
		counter = noop.Int64Counter{}
	}
	reporter := &failureReporter{logger: logger, counter: counter, interval: interval, stop: make(chan struct{})}
	reporter.done.Add(1)
	go reporter.summarize()
	return reporter
}

// Handle is the OpenTelemetry error handler. SDK errors are almost always
// failed exports.
func (reporter *failureReporter) Handle(error) {
	reporter.failures.Add(1)
	reporter.counter.Add(context.Background(), 1)
	if reporter.reported.CompareAndSwap(false, true) {
		reporter.logger.WarnContext(context.Background(), "telemetry export failing",
			slog.String("event", "telemetry.export_failed"),
			slog.String("error_code", "otlp_export_failed"),
		)
	}
}

func (reporter *failureReporter) summarize() {
	defer reporter.done.Done()
	ticker := time.NewTicker(reporter.interval)
	defer ticker.Stop()
	for {
		select {
		case <-reporter.stop:
			return
		case <-ticker.C:
			if failures := reporter.failures.Swap(0); failures > 0 {
				reporter.logger.WarnContext(context.Background(), "telemetry export failures continue",
					slog.String("event", "telemetry.export_failures"),
					slog.String("error_code", "otlp_export_failed"),
					slog.Int64("failures", failures),
				)
			}
		}
	}
}

// Close stops the summary loop and waits for it to return.
func (reporter *failureReporter) Close() {
	close(reporter.stop)
	reporter.done.Wait()
}
