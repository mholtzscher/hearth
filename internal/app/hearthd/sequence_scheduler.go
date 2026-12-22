package hearthd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/process/lifecycle"
)

const (
	sequenceScheduleInterval = time.Second
	sequenceBatchLimit       = 100
	// sequenceAdmissionDeadlineGrace bounds how long consecutive ticks may
	// miss the admission budget before Core fails the stage; brief CPU
	// starvation is retried, a sustained one is a fault.
	sequenceAdmissionDeadlineGrace = 30 * time.Second
)

type sequenceProcessor interface {
	ProcessDueSequences(context.Context, time.Time, int) (int, error)
	StopAdmission()
}

type sequenceTickSource func() (<-chan time.Time, func())

// startSequenceScheduling owns the periodic expiry scan until Core shutdown.
func startSequenceScheduling(
	ctx context.Context,
	logger *slog.Logger,
	processor sequenceProcessor,
	now func() time.Time,
	tickSource sequenceTickSource,
) *lifecycle.WorkerHandle {
	if logger == nil {
		logger = slog.Default()
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	if tickSource == nil {
		tickSource = func() (<-chan time.Time, func()) {
			ticker := time.NewTicker(sequenceScheduleInterval)
			return ticker.C, ticker.Stop
		}
	}
	scheduler := sequenceScheduler{
		logger: logger, processor: processor, now: now, tickSource: tickSource,
	}
	return lifecycle.StartWorker(ctx, scheduler.run)
}

type sequenceScheduler struct {
	logger     *slog.Logger
	processor  sequenceProcessor
	now        func() time.Time
	tickSource sequenceTickSource
	// deadlineMissedSince is when the current run of consecutive
	// budget-expired ticks began; zero when the last tick did not expire.
	deadlineMissedSince time.Time
}

func (scheduler *sequenceScheduler) run(ctx context.Context) error {
	ticks, stop := scheduler.tickSource()
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case _, open := <-ticks:
			if !open {
				return scheduler.fail(ctx, automations.ErrAdmissionUnavailable)
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		if err := scheduler.processDueBatches(ctx); err != nil {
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
		// ErrAdmissionUnavailable also lands here: nothing was attempted, so
		// no admission deadline is being missed.
		scheduler.deadlineMissedSince = time.Time{}
	}
}

// retryAfterDeadline absorbs a tick whose admission budget expired. The
// transaction rolled back, so the next tick re-reads the same due sequences.
func (scheduler *sequenceScheduler) retryAfterDeadline(ctx context.Context, err error) error {
	at := scheduler.now()
	if scheduler.deadlineMissedSince.IsZero() {
		scheduler.deadlineMissedSince = at
	}
	if at.Sub(scheduler.deadlineMissedSince) >= sequenceAdmissionDeadlineGrace {
		return scheduler.fail(ctx, fmt.Errorf(
			"held-state scheduler missed its admission deadline for %s: %w",
			sequenceAdmissionDeadlineGrace, err,
		))
	}
	scheduler.logger.WarnContext(ctx, "held-state scheduler tick missed its admission deadline; retrying",
		slog.String("event", "core.held_state_scheduler_deadline_missed"),
		slog.String("error_code", "held_state_scheduler_deadline_missed"),
	)
	return nil
}

func (scheduler *sequenceScheduler) processDueBatches(ctx context.Context) error {
	for {
		processed, err := scheduler.processor.ProcessDueSequences(ctx, scheduler.now().UTC(), sequenceBatchLimit)
		if errors.Is(err, automations.ErrAdmissionUnavailable) {
			return nil
		}
		if err != nil {
			return err
		}
		if processed < sequenceBatchLimit {
			return nil
		}
	}
}

func (scheduler *sequenceScheduler) fail(ctx context.Context, err error) error {
	scheduler.processor.StopAdmission()
	scheduler.logger.ErrorContext(ctx, "held-state scheduler failed",
		slog.String("event", "core.held_state_scheduler_failed"),
		slog.String("error_code", "held_state_scheduler_failed"),
	)
	return err
}
