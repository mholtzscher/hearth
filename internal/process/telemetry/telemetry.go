// Package telemetry installs the process-wide OpenTelemetry TracerProvider and
// LoggerProvider shared by every Hearth executable. The standard OTEL_* environment variables
// are its only configuration; see docs/guides/telemetry.md.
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

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
)

// flushTimeout bounds the final export at process exit.
const flushTimeout = 5 * time.Second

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
// SDK errors, which are almost always failed exports, go to logger at Debug
// without their text. Start returns an error only when the exporter or
// resource cannot be built; the message names no endpoint.
func Start(ctx context.Context, app string, logger *slog.Logger) (Shutdown, error) {
	if !enabled() {
		return func(context.Context) error { return nil }, nil
	}
	exporter, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, errors.New("telemetry: cannot create the OTLP trace exporter")
	}
	var logExporter sdklog.Exporter
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("OTEL_LOGS_EXPORTER")), "none") {
		logExporter, err = otlploghttp.New(ctx)
		if err != nil {
			return nil, errors.New("telemetry: cannot create the OTLP log exporter")
		}
	}
	return install(ctx, app, logger, exporter, logExporter)
}

// install builds the providers around the exporters and makes them global. A
// nil logExporter leaves logs unexported. Tests call it with in-memory
// exporters.
func install(
	ctx context.Context, app string, logger *slog.Logger,
	exporter sdktrace.SpanExporter, logExporter sdklog.Exporter,
) (Shutdown, error) {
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
		resource.WithAttributes(semconv.ServiceName(app), semconv.ServiceInstanceID(instanceID)),
		resource.WithFromEnv(),
	)
	if err != nil {
		return nil, errors.New("telemetry: cannot build the trace resource")
	}
	provider := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(error) {
		// The error text can carry the endpoint URL, so only a fixed code is logged.
		logger.DebugContext(context.Background(), "telemetry export failed",
			slog.String("event", "telemetry.export_failed"),
			slog.String("error_code", "otlp_export_failed"),
		)
	}))
	if logExporter == nil {
		return provider.Shutdown, nil
	}
	logProvider := sdklog.NewLoggerProvider(
		sdklog.WithProcessor(sdklog.NewBatchProcessor(logExporter)),
		sdklog.WithResource(res),
	)
	otel.SetLoggerProvider(logProvider)
	return func(ctx context.Context) error {
		return errors.Join(provider.Shutdown(ctx), logProvider.Shutdown(ctx))
	}, nil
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
