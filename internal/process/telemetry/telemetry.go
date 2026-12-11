// Package telemetry installs the process-wide OpenTelemetry TracerProvider,
// LoggerProvider, and MeterProvider shared by every Hearth executable. Export
// is configured only by the standard OTEL_* environment variables; Core's one
// exception is its unmatched-fact span sampling ratio. See
// docs/guides/telemetry.md.
package telemetry

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
)

// flushTimeout bounds the final export at process exit.
const flushTimeout = 5 * time.Second

// logFlushShare divides the flush budget: logs get 1/logFlushShare of it first.
const logFlushShare = 2

// Shutdown flushes buffered spans and stops the exporter. Call it once. The
// Shutdown returned while tracing is off does nothing and returns nil.
type Shutdown func(context.Context) error

// Start installs the global TracerProvider and the W3C trace-context
// propagator when OTEL_EXPORTER_OTLP_ENDPOINT or
// OTEL_EXPORTER_OTLP_TRACES_ENDPOINT is set and OTEL_SDK_DISABLED is not
// "true". Otherwise it changes no global state and returns a no-op Shutdown.
// Unless OTEL_LOGS_EXPORTER is "none", it also installs a global
// LoggerProvider, so the logging package exports its records over OTLP.
//
// The provider batches spans to an OTLP/HTTP protobuf exporter configured from
// the environment. Its resource carries service.name=app, which
// OTEL_SERVICE_NAME overrides, and a random service.instance.id. Sampling
// defaults to parent-based always-on, and OTEL_TRACES_SAMPLER overrides it.
// The first SDK error, which is almost always a failed export, logs at Warn,
// and continuing failures are summarized once a minute, without their text.
// Start logs telemetry.enabled at Info once installed. It returns an error
// only when an exporter or the resource cannot be built; the message names no
// endpoint.
func Start(ctx context.Context, app string, logger *slog.Logger, opts ...Option) (Shutdown, error) {
	if !enabled() {
		return func(context.Context) error { return nil }, nil
	}
	exporter, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, errors.New("telemetry: cannot create the OTLP trace exporter")
	}
	var logExporter sdklog.Exporter
	if !signalDisabled("OTEL_LOGS_EXPORTER") {
		logExporter, err = otlploghttp.New(ctx)
		if err != nil {
			return nil, errors.New("telemetry: cannot create the OTLP log exporter")
		}
	}
	var metricExporter sdkmetric.Exporter
	if !signalDisabled("OTEL_METRICS_EXPORTER") {
		metricExporter, err = otlpmetrichttp.New(ctx)
		if err != nil {
			return nil, errors.New("telemetry: cannot create the OTLP metric exporter")
		}
	}
	var config options
	for _, opt := range opts {
		opt(&config)
	}
	shutdown, err := install(ctx, app, logger,
		exporters{traces: exporter, logs: logExporter, metrics: metricExporter, filters: config.filters})
	if err != nil {
		return nil, err
	}
	logger.InfoContext(ctx, "telemetry enabled",
		slog.String("event", "telemetry.enabled"),
		slog.Bool("logs_exported", logExporter != nil),
		slog.Bool("metrics_exported", metricExporter != nil),
	)
	return shutdown, nil
}

// exporters holds one exporter per signal. A nil logs or metrics exporter
// leaves that signal unexported.
type exporters struct {
	traces  sdktrace.SpanExporter
	logs    sdklog.Exporter
	metrics sdkmetric.Exporter
	filters []RootSpanFilter
}

// install builds the providers around the exporters and makes them global.
// Tests call it with in-memory exporters.
func install(ctx context.Context, app string, logger *slog.Logger, signals exporters) (Shutdown, error) {
	if logger == nil {
		logger = slog.Default()
	}
	instanceID, err := newInstanceID()
	if err != nil {
		return nil, errors.New("telemetry: cannot generate the service instance ID")
	}
	// WithFromEnv comes after the defaults so OTEL_SERVICE_NAME and
	// OTEL_RESOURCE_ATTRIBUTES override them.
	res, err := resource.New(ctx,
		resource.WithTelemetrySDK(),
		resource.WithHost(),
		resource.WithAttributes(
			semconv.ServiceName(app),
			semconv.ServiceInstanceID(instanceID),
			semconv.ServiceVersion(serviceVersion()),
		),
		resource.WithFromEnv(),
	)
	if err != nil {
		return nil, errors.New("telemetry: cannot build the trace resource")
	}
	provider := sdktrace.NewTracerProvider(
		sdktrace.WithSpanProcessor(
			newRootFilterProcessor(sdktrace.NewBatchSpanProcessor(signals.traces), signals.filters),
		),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	meterShutdown, err := installMeterProvider(res, signals.metrics)
	if err != nil {
		return nil, err
	}
	reporter := newFailureReporter(logger, failureSummaryInterval)
	otel.SetErrorHandler(otel.ErrorHandlerFunc(reporter.Handle))
	logShutdown := func(context.Context) error { return nil }
	if signals.logs != nil {
		logProvider := sdklog.NewLoggerProvider(
			sdklog.WithProcessor(eventNameProcessor{}),
			sdklog.WithProcessor(sdklog.NewBatchProcessor(signals.logs)),
			sdklog.WithResource(res),
		)
		otel.SetLoggerProvider(logProvider)
		logShutdown = logProvider.Shutdown
	}
	return func(ctx context.Context) error {
		defer reporter.Close()
		// Logs flush first with half the budget, so the last records, often
		// the shutdown diagnostics, are not lost to a slow trace flush.
		logContext, cancel := halfBudget(ctx)
		defer cancel()
		return errors.Join(logShutdown(logContext), meterShutdown(ctx), provider.Shutdown(ctx))
	}, nil
}

// installMeterProvider makes a MeterProvider global and starts Go runtime
// metrics. A nil exporter leaves metrics unexported. The periodic reader
// honors OTEL_METRIC_EXPORT_INTERVAL.
func installMeterProvider(res *resource.Resource, exporter sdkmetric.Exporter) (Shutdown, error) {
	if exporter == nil {
		return func(context.Context) error { return nil }, nil
	}
	provider := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exporter)),
		sdkmetric.WithResource(res),
	)
	otel.SetMeterProvider(provider)
	if err := runtime.Start(runtime.WithMeterProvider(provider)); err != nil {
		_ = provider.Shutdown(context.Background())
		return nil, errors.New("telemetry: cannot start runtime metrics")
	}
	return provider.Shutdown, nil
}

// signalDisabled reports whether a per-signal exporter variable, such as
// OTEL_LOGS_EXPORTER, is "none".
func signalDisabled(variable string) bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv(variable)), "none")
}

// halfBudget returns a context with half of ctx's remaining time.
func halfBudget(ctx context.Context) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, time.Until(deadline)/logFlushShare)
}

// Flush calls shutdown with a fresh bounded context, because the run context is
// usually cancelled by the time a process exits.
func Flush(logger *slog.Logger, shutdown Shutdown) {
	ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
	defer cancel()
	if err := shutdown(ctx); err != nil && logger != nil {
		logger.WarnContext(ctx, "telemetry flush failed",
			slog.String("event", "telemetry.flush_failed"),
			slog.String("error_code", "otlp_flush_failed"),
		)
	}
}

func enabled() bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("OTEL_SDK_DISABLED")), "true") {
		return false
	}
	return strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")) != "" ||
		strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")) != ""
}

func newInstanceID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}
