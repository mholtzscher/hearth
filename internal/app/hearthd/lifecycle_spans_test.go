package hearthd //nolint:testpackage // Tests exercise package-private span assembly.

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

// recordLifecycleSpans installs a span recorder for one test and restores a
// no-op provider, because the global delegate binds once.
func recordLifecycleSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })
	return recorder
}

// assertNoOutcome fails when a domain timing span classifies its outcome:
// error.type and Error status belong to transport and system boundaries only.
func assertNoOutcome(t *testing.T, span sdktrace.ReadOnlySpan) {
	t.Helper()
	if span == nil {
		t.Fatal("missing timing span")
	}
	for _, attr := range span.Attributes() {
		if attr.Key == "error.type" || attr.Key == "hearth.outcome" {
			t.Fatalf("span %q carries outcome attribute %s=%s", span.Name(), attr.Key, attr.Value.String())
		}
	}
	if span.Status().Code != codes.Unset || span.Status().Description != "" {
		t.Fatalf("span %q status = %v %q, want unset", span.Name(), span.Status().Code, span.Status().Description)
	}
}

func spanByName(spans []sdktrace.ReadOnlySpan, name string) sdktrace.ReadOnlySpan {
	for _, span := range spans {
		if span.Name() == name {
			return span
		}
	}
	return nil
}

type failingDrain struct{ err error }

func (drain failingDrain) Drain() error          { return drain.err }
func (failingDrain) Close(context.Context) error { return nil }

// TestShutdownSpanRecordsStagesWithoutOutcome protects shutdown's timing span:
// a failed stage still emits its stage event and log, but the span never
// records error.type or Error status.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestShutdownSpanRecordsStagesWithoutOutcome(t *testing.T) {
	recorder := recordLifecycleSpans(t)
	shutdown := &coreShutdown{
		runContext: context.Background(),
		logger:     slog.New(slog.DiscardHandler),
		transports: []registeredDrain{{
			stage: "drain_test_transport",
			drain: failingDrain{err: errors.New("drain failed")},
		}},
	}
	if err := shutdown.run(); err == nil {
		t.Fatal("shutdown returned no error")
	}
	span := spanByName(recorder.Ended(), "core.shutdown")
	if span == nil {
		t.Fatal("missing core.shutdown span")
	}
	assertNoOutcome(t, span)
	recorded := false
	for _, event := range span.Events() {
		if event.Name != "core.shutdown_stage_completed" {
			continue
		}
		for _, attr := range event.Attributes {
			if attr.Key == "hearth.stage" && attr.Value.AsString() == "drain_test_transport" {
				recorded = true
			}
		}
	}
	if !recorded {
		t.Fatalf("core.shutdown events = %v, want the failed stage", span.Events())
	}
}

// TestHistoryPruneSpansAreTimingOnly protects pruning as a timing trace: pass
// and module spans carry the module ID and no outcome, while the failure stays
// in the log record.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestHistoryPruneSpansAreTimingOnly(t *testing.T) {
	recorder := recordLifecycleSpans(t)
	scheduler := newHistoryPruneScheduler(
		slog.New(slog.DiscardHandler),
		[]historyPruneTask{
			{name: devicesHistoryPruneModule, pruner: &stubHistoryPruner{
				name: devicesHistoryPruneModule, fail: errors.New("prune failed"),
			}},
			{name: automationsHistoryPruneModule, pruner: &stubHistoryPruner{
				name: automationsHistoryPruneModule,
			}},
		},
	)
	scheduler.runPass(context.Background(), time.Now().UTC())

	spans := recorder.Ended()
	pass := spanByName(spans, "core.history.prune")
	if pass == nil {
		t.Fatal("missing core.history.prune span")
	}
	assertNoOutcome(t, pass)
	modules := 0
	for _, span := range spans {
		if span.Name() != "core.history.prune.module" {
			continue
		}
		modules++
		assertNoOutcome(t, span)
		found := false
		for _, attr := range span.Attributes() {
			if attr.Key == "hearth.history.module" {
				found = true
			}
		}
		if !found {
			t.Fatalf("module span %v has no hearth.history.module", span.Attributes())
		}
	}
	if modules != 2 {
		t.Fatalf("module spans = %d, want 2", modules)
	}
}

// TestFailedStartupSpanCarriesNoOutcome drives an early startup failure through
// the production assembly, so a stage error stays in the startup log and never
// becomes error.type or Error status on the timing span.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestFailedStartupSpanCarriesNoOutcome(t *testing.T) {
	recorder := recordLifecycleSpans(t)
	// An empty Config fails validation before any infrastructure opens.
	if err := runWithOptions(
		context.Background(), Config{}, slog.New(slog.DiscardHandler), runOptions{},
	); err == nil {
		t.Fatal("startup with an empty Config succeeded")
	}
	span := spanByName(recorder.Ended(), "core.startup")
	assertNoOutcome(t, span)
}

// TestStartupSpanRecordsStageEventsWithoutOutcome protects startup's timing
// span: stages are events with the stage name, and the span classifies no
// outcome.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestStartupSpanRecordsStageEventsWithoutOutcome(t *testing.T) {
	recorder := recordLifecycleSpans(t)
	ctx, startup := otel.Tracer(coreTracerName).Start(
		context.Background(), "core.startup", trace.WithNewRoot(),
	)
	logStartupStage(ctx, slog.New(slog.DiscardHandler), startup, "database_migrated")
	startup.End()

	span := spanByName(recorder.Ended(), "core.startup")
	if span == nil {
		t.Fatal("missing core.startup span")
	}
	assertNoOutcome(t, span)
	recorded := false
	for _, event := range span.Events() {
		if event.Name != "core.startup_stage_completed" {
			continue
		}
		for _, attr := range event.Attributes {
			if attr.Key == "hearth.stage" && attr.Value.AsString() == "database_migrated" {
				recorded = true
			}
		}
	}
	if !recorded {
		t.Fatalf("core.startup events = %v, want the finished stage", span.Events())
	}
}
