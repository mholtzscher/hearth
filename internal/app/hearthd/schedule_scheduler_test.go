//nolint:testpackage // Tests exercise the private app worker and shutdown owner.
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
	"testing/synctest"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/platform/lifecycle"
)

type scheduleProcessorStub struct {
	initialize func(context.Context, time.Time) error
	process    func(context.Context) (automations.AdmissionOutcome, error)
	stop       func()
}

func (processor scheduleProcessorStub) InitializeSchedules(ctx context.Context, at time.Time) error {
	return processor.initialize(ctx, at)
}

func (processor scheduleProcessorStub) ProcessDueSchedules(ctx context.Context) (automations.AdmissionOutcome, error) {
	return processor.process(ctx)
}

func (processor scheduleProcessorStub) StopAdmission() { processor.stop() }

func TestScheduleWorkerInitializationFailureIsSynchronous(t *testing.T) {
	t.Parallel()
	wantErr := errors.New("watermark failed")
	at := time.Date(2026, 10, 2, 9, 0, 20, 0, time.FixedZone("household", 3600))
	processor := scheduleProcessorStub{initialize: func(_ context.Context, got time.Time) error {
		if got != at.UTC() {
			t.Fatalf("activation = %v, want %v", got, at.UTC())
		}
		return wantErr
	}}
	worker, err := startScheduleScheduling(context.Background(), nil, processor,
		func() time.Time { return at }, func() (<-chan time.Time, func()) {
			t.Fatal("ticker started after failed initialization")
			return nil, nil
		})
	if worker != nil || !errors.Is(err, wantErr) {
		t.Fatalf("start = %v, %v", worker, err)
	}
}

// Processing waits for ticks, remains serial while blocked, and does not loop
// based on admission outcomes. Cancellation joins the call and stops the ticker.
//
//nolint:gocognit // One synchronized sequence protects worker ordering through shutdown.
func TestScheduleWorkerSerialTicksAndCancellation(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ticks := make(chan time.Time, 1)
		release := make(chan struct{})
		initialized, tickerStopped, calls := false, false, 0
		processor := scheduleProcessorStub{
			initialize: func(context.Context, time.Time) error { initialized = true; return nil },
			process: func(ctx context.Context) (automations.AdmissionOutcome, error) {
				calls++
				select {
				case <-release:
					return automations.AdmissionOutcome{StartedRuns: 100}, nil
				case <-ctx.Done():
					return automations.AdmissionOutcome{}, ctx.Err()
				}
			},
			stop: func() { t.Error("normal cancellation closed admission as a worker fault") },
		}
		worker, err := startScheduleScheduling(context.Background(), slog.New(slog.DiscardHandler), processor,
			time.Now, func() (<-chan time.Time, func()) {
				if !initialized {
					t.Error("ticker created before initialization")
				}
				return ticks, func() { tickerStopped = true }
			})
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if calls != 0 {
			t.Fatal("processing before first tick")
		}
		ticks <- time.Time{} // A stale ticker value cannot dictate evaluation time.
		synctest.Wait()
		ticks <- time.Time{}
		synctest.Wait()
		if calls != 1 {
			t.Fatalf("overlapping calls = %d", calls)
		}
		release <- struct{}{}
		synctest.Wait()
		if calls != 2 {
			t.Fatalf("second tick calls = %d", calls)
		}
		release <- struct{}{}
		synctest.Wait()
		if calls != 2 {
			t.Fatalf("worker drained a synthetic batch: calls = %d", calls)
		}
		ticks <- time.Time{}
		synctest.Wait()
		if calls != 3 {
			t.Fatalf("in-flight cancellation calls = %d", calls)
		}
		if stopErr := worker.Stop(context.Background()); stopErr != nil {
			t.Fatal(stopErr)
		}
		if !tickerStopped {
			t.Fatal("ticker was not stopped")
		}
	})
}

func TestScheduleWorkerUnavailableAdmissionIsUnexpectedFailure(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ticks := make(chan time.Time, 1)
		ticks <- time.Now()
		stopped := false
		processor := scheduleProcessorStub{
			initialize: func(context.Context, time.Time) error { return nil },
			process: func(context.Context) (automations.AdmissionOutcome, error) {
				return automations.AdmissionOutcome{}, automations.ErrAdmissionUnavailable
			},
			stop: func() { stopped = true },
		}
		worker, err := startScheduleScheduling(context.Background(), slog.New(slog.DiscardHandler), processor,
			time.Now, func() (<-chan time.Time, func()) { return ticks, func() {} })
		if err != nil {
			t.Fatal(err)
		}
		if workerErr := worker.Wait(
			context.Background(),
		); !errors.Is(workerErr, automations.ErrAdmissionUnavailable) ||
			!stopped {
			t.Fatalf("unavailable admission = %v, stopped = %v", workerErr, stopped)
		}
	})
}

func TestShutdownStopsCalendarBeforeClosingAutomationAdmission(t *testing.T) {
	t.Parallel()
	service := automations.NewService(nil, nil, automations.Dependencies{})
	stopped := make(chan bool, 1)
	worker := lifecycle.StartWorker(context.Background(), func(ctx context.Context) error {
		<-ctx.Done()
		stopped <- service.AdmissionOpen()
		return nil
	})
	shutdown := &coreShutdown{
		runContext: context.Background(), logger: slog.New(slog.DiscardHandler),
		scheduleWorker: worker, automationService: service,
	}
	if err := shutdown.run(); err != nil {
		t.Fatal(err)
	}
	if !<-stopped || service.AdmissionOpen() {
		t.Fatal("calendar was not joined before closing Automation admission")
	}
}

type scheduleHarness struct {
	t       *testing.T
	clock   time.Time
	ticks   chan time.Time
	calls   chan struct{}
	results chan error
	stopped chan struct{}
	worker  *lifecycle.WorkerHandle
	logs    *bytes.Buffer
}

func startScheduleHarness(ctx context.Context, t *testing.T) *scheduleHarness {
	t.Helper()
	harness := &scheduleHarness{
		t:       t,
		clock:   time.Date(2026, time.September, 23, 12, 0, 0, 0, time.UTC),
		ticks:   make(chan time.Time),
		calls:   make(chan struct{}, 1),
		results: make(chan error, 1),
		stopped: make(chan struct{}),
		logs:    &bytes.Buffer{},
	}
	processor := scheduleProcessorStub{
		initialize: func(context.Context, time.Time) error { return nil },
		process: func(context.Context) (automations.AdmissionOutcome, error) {
			harness.calls <- struct{}{}
			return automations.AdmissionOutcome{}, <-harness.results
		},
		stop: func() { close(harness.stopped) },
	}
	worker, err := startScheduleScheduling(
		ctx, slog.New(slog.NewJSONHandler(harness.logs, nil)), processor,
		func() time.Time { return harness.clock },
		func() (<-chan time.Time, func()) { return harness.ticks, func() {} },
	)
	if err != nil {
		t.Fatal(err)
	}
	harness.worker = worker
	t.Cleanup(func() { _ = harness.worker.Stop(context.Background()) })
	return harness
}

// tick delivers one tick and releases the processor with result after moving
// the clock by offset. The worker reads the clock only after the result is
// released, so moving it while the call is pending is race-free.
func (harness *scheduleHarness) tick(offset time.Duration, result error) {
	harness.t.Helper()
	select {
	case harness.ticks <- time.Time{}:
	case <-time.After(time.Second):
		harness.t.Fatal("worker did not accept the tick")
	}
	select {
	case <-harness.calls:
	case <-time.After(time.Second):
		harness.t.Fatal("worker did not process the tick")
	}
	harness.clock = harness.clock.Add(offset)
	harness.results <- result
}

// assertRunning proves the worker survived the previous tick: it only accepts
// another tick after finishing the last one.
func (harness *scheduleHarness) assertRunning() {
	harness.t.Helper()
	select {
	case harness.ticks <- time.Time{}:
	case <-harness.worker.Closed():
		harness.t.Fatalf("worker terminated: %v", harness.worker.Wait(context.Background()))
	case <-time.After(time.Second):
		harness.t.Fatal("worker did not accept a tick")
	}
	<-harness.calls
	harness.results <- nil
	select {
	case <-harness.stopped:
		harness.t.Fatal("worker closed admission")
	default:
	}
}

func (harness *scheduleHarness) waitForFailure() error {
	harness.t.Helper()
	select {
	case <-harness.stopped:
	case <-time.After(time.Second):
		harness.t.Fatal("worker failure did not close admission")
	}
	return harness.worker.Wait(context.Background())
}

func scheduleBudgetExpiry() error {
	return fmt.Errorf("automation transaction begin: %w", context.DeadlineExceeded)
}

func TestScheduleWorkerOneBudgetExpiryDoesNotFailTheStageAndProcessesTheNextTick(t *testing.T) {
	t.Parallel()
	harness := startScheduleHarness(context.Background(), t)
	harness.tick(0, scheduleBudgetExpiry())
	harness.assertRunning()
	if err := harness.worker.Stop(context.Background()); err != nil {
		t.Fatalf("worker Stop() error = %v", err)
	}
}

func TestScheduleWorkerSuccessfulTickResetsTheBudgetExpiryCount(t *testing.T) {
	t.Parallel()
	harness := startScheduleHarness(context.Background(), t)
	step := scheduleAdmissionDeadlineGrace * 5 / 6
	harness.tick(0, scheduleBudgetExpiry())
	harness.tick(step, nil)
	harness.tick(0, scheduleBudgetExpiry())
	harness.tick(step, scheduleBudgetExpiry())
	harness.tick(step, nil)
	harness.tick(0, scheduleBudgetExpiry())
	harness.tick(step, scheduleBudgetExpiry())
	harness.assertRunning()
}

func TestScheduleWorkerSustainedBudgetExpiriesFailTheStageNamingTheDeadline(t *testing.T) {
	t.Parallel()
	harness := startScheduleHarness(context.Background(), t)
	harness.tick(0, scheduleBudgetExpiry())
	harness.tick(scheduleAdmissionDeadlineGrace-time.Second, scheduleBudgetExpiry())
	harness.tick(time.Second, scheduleBudgetExpiry())

	err := harness.waitForFailure()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("worker Wait() error = %v, want it to wrap context.DeadlineExceeded", err)
	}
	for _, want := range []string{"automation schedule worker", "admission deadline", scheduleAdmissionDeadlineGrace.String()} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("worker Wait() error = %q, want it to contain %q", err, want)
		}
	}
}

func TestScheduleWorkerNonDeadlineErrorStillFailsAtOnce(t *testing.T) {
	t.Parallel()
	harness := startScheduleHarness(context.Background(), t)
	wantErr := errors.New("storage failed")
	harness.tick(0, wantErr)
	if err := harness.waitForFailure(); !errors.Is(err, wantErr) {
		t.Fatalf("worker Wait() error = %v, want %v", err, wantErr)
	}
}

func TestScheduleWorkerCancellationDuringBudgetExpiryStaysClean(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	harness := startScheduleHarness(ctx, t)
	harness.tick(0, scheduleBudgetExpiry())
	harness.assertRunning()
	harness.ticks <- time.Time{}
	<-harness.calls
	cancel()
	harness.results <- scheduleBudgetExpiry()
	if err := harness.worker.Wait(context.Background()); err != nil {
		t.Fatalf("worker Wait() error = %v, want nil on shutdown", err)
	}
	select {
	case <-harness.stopped:
		t.Fatal("clean shutdown closed admission through the failure path")
	default:
	}
}

func TestScheduleWorkerLogsBudgetExpiryWithItsEventCode(t *testing.T) {
	t.Parallel()
	harness := startScheduleHarness(context.Background(), t)
	harness.tick(0, scheduleBudgetExpiry())
	harness.assertRunning()
	if err := harness.worker.Stop(context.Background()); err != nil {
		t.Fatalf("worker Stop() error = %v", err)
	}
	var entry map[string]any
	if err := json.Unmarshal(bytes.SplitN(harness.logs.Bytes(), []byte("\n"), 2)[0], &entry); err != nil {
		t.Fatalf("decode log line %q: %v", harness.logs, err)
	}
	if entry["level"] != "WARN" || entry["event"] != "core.automation_schedule_deadline_missed" ||
		entry["error_code"] != "automation_schedule_deadline_missed" {
		t.Fatalf("log entry = %v", entry)
	}
}
