//nolint:testpackage // These tests exercise the app-owned private scheduler.
package hearthd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/platform/lifecycle"
)

type heldStateProcessorStub struct {
	results chan heldStateProcessResult
	calls   chan heldStateProcessCall
	stopped chan struct{}
}

type heldStateProcessResult struct {
	processed int
	err       error
}

type heldStateProcessCall struct {
	at    time.Time
	limit int
}

func (processor *heldStateProcessorStub) ProcessDueHeldStates(
	_ context.Context,
	at time.Time,
	limit int,
) (int, error) {
	processor.calls <- heldStateProcessCall{at: at, limit: limit}
	result := <-processor.results
	return result.processed, result.err
}

func (processor *heldStateProcessorStub) StopAdmission() {
	close(processor.stopped)
}

func TestHeldStateSchedulerWaitsForTickAndDrainsFullBatches(t *testing.T) {
	t.Parallel()
	ticks := make(chan time.Time)
	results := make(chan heldStateProcessResult, 2)
	results <- heldStateProcessResult{processed: heldStateBatchLimit}
	results <- heldStateProcessResult{processed: 4}
	processor := &heldStateProcessorStub{
		results: results, calls: make(chan heldStateProcessCall, 2), stopped: make(chan struct{}),
	}
	instant := time.Date(2026, time.September, 23, 12, 0, 0, 0, time.FixedZone("test", 3600))
	worker := startHeldStateScheduling(
		context.Background(), slog.New(slog.DiscardHandler), processor,
		func() time.Time { return instant },
		func() (<-chan time.Time, func()) { return ticks, func() {} },
	)
	t.Cleanup(func() { _ = worker.Stop(context.Background()) })

	select {
	case call := <-processor.calls:
		t.Fatalf("scheduler processed before the first tick: %#v", call)
	default:
	}
	ticks <- instant.Add(time.Second)
	for range 2 {
		select {
		case call := <-processor.calls:
			if call.at != instant.UTC() || call.limit != heldStateBatchLimit {
				t.Fatalf("ProcessDueHeldStates call = %#v", call)
			}
		case <-time.After(time.Second):
			t.Fatal("scheduler did not drain due batches")
		}
	}
	select {
	case call := <-processor.calls:
		t.Fatalf("scheduler spun after a short batch: %#v", call)
	default:
	}

	if err := worker.Stop(context.Background()); err != nil {
		t.Fatalf("worker Stop() error = %v", err)
	}
}

func TestHeldStateSchedulerFailureStopsAdmissionAndTerminates(t *testing.T) {
	t.Parallel()
	ticks := make(chan time.Time, 1)
	ticks <- time.Now()
	wantErr := errors.New("storage failed")
	processor := &heldStateProcessorStub{
		results: make(chan heldStateProcessResult, 1),
		calls:   make(chan heldStateProcessCall, 1),
		stopped: make(chan struct{}),
	}
	processor.results <- heldStateProcessResult{err: wantErr}
	worker := startHeldStateScheduling(
		context.Background(), slog.New(slog.DiscardHandler), processor, time.Now,
		func() (<-chan time.Time, func()) { return ticks, func() {} },
	)
	select {
	case <-processor.stopped:
	case <-time.After(time.Second):
		t.Fatal("scheduler failure did not close admission")
	}
	if err := worker.Wait(context.Background()); !errors.Is(err, wantErr) {
		t.Fatalf("worker Wait() error = %v, want %v", err, wantErr)
	}
}

// Closing automation admission elsewhere leaves Core serving while the
// scheduler waits for ticks; it must not report a second worker fault.
func TestHeldStateSchedulerWaitsWhenAdmissionIsUnavailable(t *testing.T) {
	t.Parallel()
	ticks := make(chan time.Time)
	processor := &heldStateProcessorStub{
		results: make(chan heldStateProcessResult, 2),
		calls:   make(chan heldStateProcessCall, 2),
		stopped: make(chan struct{}),
	}
	for range 2 {
		processor.results <- heldStateProcessResult{err: automations.ErrAdmissionUnavailable}
	}
	worker := startHeldStateScheduling(
		context.Background(), slog.New(slog.DiscardHandler), processor, time.Now,
		func() (<-chan time.Time, func()) { return ticks, func() {} },
	)
	t.Cleanup(func() { _ = worker.Stop(context.Background()) })
	for range 2 {
		select {
		case ticks <- time.Now():
		case <-time.After(time.Second):
			t.Fatal("scheduler stopped before the next tick")
		}
		select {
		case <-processor.calls:
		case <-time.After(time.Second):
			t.Fatal("scheduler did not process a tick")
		}
	}
	if err := worker.Stop(context.Background()); err != nil {
		t.Fatalf("unavailable admission terminated scheduler: %v", err)
	}
	select {
	case <-processor.stopped:
		t.Fatal("scheduler closed an already-unavailable admission gate")
	default:
	}
}

type heldStateHarness struct {
	t         *testing.T
	clock     time.Time
	ticks     chan time.Time
	processor *heldStateProcessorStub
	worker    *lifecycle.WorkerHandle
	logs      *bytes.Buffer
}

func startHeldStateHarness(ctx context.Context, t *testing.T) *heldStateHarness {
	t.Helper()
	harness := &heldStateHarness{
		t:     t,
		clock: time.Date(2026, time.September, 23, 12, 0, 0, 0, time.UTC),
		ticks: make(chan time.Time),
		processor: &heldStateProcessorStub{
			results: make(chan heldStateProcessResult, 1),
			calls:   make(chan heldStateProcessCall, 1),
			stopped: make(chan struct{}),
		},
		logs: &bytes.Buffer{},
	}
	harness.worker = startHeldStateScheduling(
		ctx, slog.New(slog.NewJSONHandler(harness.logs, nil)), harness.processor,
		func() time.Time { return harness.clock },
		func() (<-chan time.Time, func()) { return harness.ticks, func() {} },
	)
	t.Cleanup(func() { _ = harness.worker.Stop(context.Background()) })
	return harness
}

// tick delivers one tick at the given offset from the start. The scheduler
// reads the clock only after the result is released, so moving it while the
// processor call is pending is race-free.
func (harness *heldStateHarness) tick(offset time.Duration, result heldStateProcessResult) {
	harness.t.Helper()
	select {
	case harness.ticks <- time.Time{}:
	case <-time.After(time.Second):
		harness.t.Fatal("scheduler did not accept the tick")
	}
	select {
	case <-harness.processor.calls:
	case <-time.After(time.Second):
		harness.t.Fatal("scheduler did not process the tick")
	}
	harness.clock = harness.clock.Add(offset)
	harness.processor.results <- result
}

// assertRunning proves the scheduler survived the previous tick: it only
// accepts another tick after finishing the last one.
func (harness *heldStateHarness) assertRunning() {
	harness.t.Helper()
	select {
	case harness.ticks <- time.Time{}:
	case <-harness.worker.Closed():
		harness.t.Fatalf("scheduler terminated: %v", harness.worker.Wait(context.Background()))
	case <-time.After(time.Second):
		harness.t.Fatal("scheduler did not accept a tick")
	}
	<-harness.processor.calls
	harness.processor.results <- heldStateProcessResult{}
	select {
	case <-harness.processor.stopped:
		harness.t.Fatal("scheduler closed admission")
	default:
	}
}

func (harness *heldStateHarness) waitForFailure() error {
	harness.t.Helper()
	select {
	case <-harness.processor.stopped:
	case <-time.After(time.Second):
		harness.t.Fatal("scheduler failure did not close admission")
	}
	return harness.worker.Wait(context.Background())
}

func budgetExpiry() heldStateProcessResult {
	return heldStateProcessResult{err: fmt.Errorf("automation transaction begin: %w", context.DeadlineExceeded)}
}

func TestHeldStateSchedulerOneBudgetExpiryDoesNotFailTheStageAndProcessesTheNextTick(t *testing.T) {
	t.Parallel()
	harness := startHeldStateHarness(context.Background(), t)
	harness.tick(0, budgetExpiry())
	harness.assertRunning()
	if err := harness.worker.Stop(context.Background()); err != nil {
		t.Fatalf("worker Stop() error = %v", err)
	}
}

func TestHeldStateSchedulerSuccessfulTickResetsTheBudgetExpiryCount(t *testing.T) {
	t.Parallel()
	harness := startHeldStateHarness(context.Background(), t)
	step := heldStateAdmissionDeadlineGrace * 5 / 6
	harness.tick(0, budgetExpiry())
	harness.tick(step, heldStateProcessResult{processed: 1})
	harness.tick(0, budgetExpiry())
	harness.tick(step, budgetExpiry())
	harness.tick(step, heldStateProcessResult{err: automations.ErrAdmissionUnavailable})
	harness.tick(0, budgetExpiry())
	harness.tick(step, budgetExpiry())
	harness.assertRunning()
}

func TestHeldStateSchedulerSustainedBudgetExpiriesFailTheStageNamingTheDeadline(t *testing.T) {
	t.Parallel()
	harness := startHeldStateHarness(context.Background(), t)
	harness.tick(0, budgetExpiry())
	harness.tick(heldStateAdmissionDeadlineGrace-time.Second, budgetExpiry())
	harness.tick(time.Second, budgetExpiry())

	err := harness.waitForFailure()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("worker Wait() error = %v, want it to wrap context.DeadlineExceeded", err)
	}
	for _, want := range []string{"held-state scheduler", "admission deadline", heldStateAdmissionDeadlineGrace.String()} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("worker Wait() error = %q, want it to contain %q", err, want)
		}
	}
}

func TestHeldStateSchedulerNonDeadlineErrorStillFailsAtOnce(t *testing.T) {
	t.Parallel()
	harness := startHeldStateHarness(context.Background(), t)
	wantErr := errors.New("storage failed")
	harness.tick(0, heldStateProcessResult{err: wantErr})
	if err := harness.waitForFailure(); !errors.Is(err, wantErr) {
		t.Fatalf("worker Wait() error = %v, want %v", err, wantErr)
	}
}

func TestHeldStateSchedulerCancellationDuringBudgetExpiryStaysClean(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	harness := startHeldStateHarness(ctx, t)
	harness.tick(0, budgetExpiry())
	harness.assertRunning()
	harness.ticks <- time.Time{}
	<-harness.processor.calls
	cancel()
	harness.processor.results <- budgetExpiry()
	if err := harness.worker.Wait(context.Background()); err != nil {
		t.Fatalf("worker Wait() error = %v, want nil on shutdown", err)
	}
	select {
	case <-harness.processor.stopped:
		t.Fatal("clean shutdown closed admission through the failure path")
	default:
	}
}

func TestHeldStateSchedulerLogsBudgetExpiryWithItsEventCode(t *testing.T) {
	t.Parallel()
	harness := startHeldStateHarness(context.Background(), t)
	harness.tick(0, budgetExpiry())
	harness.assertRunning()
	if err := harness.worker.Stop(context.Background()); err != nil {
		t.Fatalf("worker Stop() error = %v", err)
	}
	var entry map[string]any
	if err := json.Unmarshal(bytes.SplitN(harness.logs.Bytes(), []byte("\n"), 2)[0], &entry); err != nil {
		t.Fatalf("decode log line %q: %v", harness.logs, err)
	}
	if entry["level"] != "WARN" || entry["event"] != "core.held_state_scheduler_deadline_missed" ||
		entry["error_code"] != "held_state_scheduler_deadline_missed" {
		t.Fatalf("log entry = %v", entry)
	}
}
