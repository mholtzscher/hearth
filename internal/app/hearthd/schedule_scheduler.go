package hearthd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/processkit/lifecycle"
)

// scheduleAdmissionDeadlineGrace bounds how long consecutive ticks may miss the
// admission budget before Core fails the stage. Retrying is safe because Run
// and Skip rows commit with the schedule watermark in one transaction that
// rolls back on any error, and its in-transaction watermark check refuses a
// second admission of the minute. Admission only inspects the current minute,
// so the grace must stay below one minute: otherwise a minute could pass with
// every tick missing and no stage failure.
const scheduleAdmissionDeadlineGrace = 30 * time.Second

type scheduleProcessor interface {
	InitializeSchedules(context.Context, time.Time) error
	ProcessDueSchedules(context.Context) (automations.AdmissionOutcome, error)
	StopAdmission()
}

type scheduleTickSource func() (<-chan time.Time, func())

// startScheduleScheduling persists the activation barrier before starting the
// single calendar worker. Ticker timestamps never enter admission decisions.
func startScheduleScheduling(
	ctx context.Context,
	logger *slog.Logger,
	processor scheduleProcessor,
	now func() time.Time,
	tickSource scheduleTickSource,
) (*lifecycle.WorkerHandle, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if now == nil {
		now = time.Now
	}
	if err := processor.InitializeSchedules(ctx, now().UTC()); err != nil {
		return nil, err
	}
	if tickSource == nil {
		tickSource = func() (<-chan time.Time, func()) {
			ticker := time.NewTicker(time.Second)
			return ticker.C, ticker.Stop
		}
	}
	scheduler := scheduleScheduler{
		logger: logger, processor: processor, now: now, tickSource: tickSource,
	}
	return lifecycle.StartWorker(ctx, scheduler.run), nil
}

type scheduleScheduler struct {
	logger     *slog.Logger
	processor  scheduleProcessor
	now        func() time.Time
	tickSource scheduleTickSource
	// deadlineMissedSince is when the current run of consecutive
	// budget-expired ticks began; zero when the last tick did not expire.
	deadlineMissedSince time.Time
}

func (scheduler *scheduleScheduler) run(ctx context.Context) error {
	ticks, stop := scheduler.tickSource()
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case _, open := <-ticks:
			if ctx.Err() != nil {
				return nil
			}
			if !open {
				return scheduler.fail(ctx, automations.ErrAdmissionUnavailable)
			}
		}
		if _, err := scheduler.processor.ProcessDueSchedules(ctx); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if !errors.Is(err, context.DeadlineExceeded) {
				return scheduler.fail(ctx, err)
			}
			if err = scheduler.retryAfterDeadline(ctx, err); err != nil {
				return err
			}
			continue
		}
		scheduler.deadlineMissedSince = time.Time{}
	}
}

// retryAfterDeadline absorbs a tick whose admission budget expired; the next
// tick processes the schedules again.
func (scheduler *scheduleScheduler) retryAfterDeadline(ctx context.Context, err error) error {
	at := scheduler.now()
	if scheduler.deadlineMissedSince.IsZero() {
		scheduler.deadlineMissedSince = at
	}
	if at.Sub(scheduler.deadlineMissedSince) >= scheduleAdmissionDeadlineGrace {
		return scheduler.fail(ctx, fmt.Errorf(
			"automation schedule worker missed its admission deadline for %s: %w",
			scheduleAdmissionDeadlineGrace, err,
		))
	}
	scheduler.logger.WarnContext(ctx, "automation schedule tick missed its admission deadline; retrying",
		slog.String("event", "core.automation_schedule_deadline_missed"),
		slog.String("error_code", "automation_schedule_deadline_missed"),
	)
	return nil
}

func (scheduler *scheduleScheduler) fail(ctx context.Context, err error) error {
	scheduler.processor.StopAdmission()
	scheduler.logger.ErrorContext(ctx, "automation schedule worker failed",
		slog.String("event", "core.automation_schedule_failed"),
		slog.String("error_code", "automation_schedule_failed"),
	)
	return err
}
