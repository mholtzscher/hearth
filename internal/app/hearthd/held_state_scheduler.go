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

const (
	heldStateScheduleInterval = time.Second
	heldStateBatchLimit       = 100
	// heldStateAdmissionDeadlineGrace bounds how long consecutive ticks may
	// miss the admission budget before Core fails the stage; brief CPU
	// starvation is retried, a sustained one is a fault.
	heldStateAdmissionDeadlineGrace = 30 * time.Second
)

type heldStateProcessor interface {
	ProcessDueHeldStates(context.Context, time.Time, int) (int, error)
	StopAdmission()
}

type heldStateTickSource func() (<-chan time.Time, func())

// startHeldStateScheduling owns the periodic expiry scan until Core shutdown.
func startHeldStateScheduling(
	ctx context.Context,
	logger *slog.Logger,
	processor heldStateProcessor,
	now func() time.Time,
	tickSource heldStateTickSource,
) *lifecycle.WorkerHandle {
	if logger == nil {
		logger = slog.Default()
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	if tickSource == nil {
		tickSource = func() (<-chan time.Time, func()) {
			ticker := time.NewTicker(heldStateScheduleInterval)
			return ticker.C, ticker.Stop
		}
	}
	scheduler := heldStateScheduler{
		logger: logger, processor: processor, now: now, tickSource: tickSource,
	}
	return lifecycle.StartWorker(ctx, scheduler.run)
}

type heldStateScheduler struct {
	logger     *slog.Logger
	processor  heldStateProcessor
	now        func() time.Time
	tickSource heldStateTickSource
	// deadlineMissedSince is when the current run of consecutive
	// budget-expired ticks began; zero when the last tick did not expire.
	deadlineMissedSince time.Time
}

func (scheduler *heldStateScheduler) run(ctx context.Context) error {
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
// transaction rolled back, so the next tick re-reads the same due holds.
func (scheduler *heldStateScheduler) retryAfterDeadline(ctx context.Context, err error) error {
	at := scheduler.now()
	if scheduler.deadlineMissedSince.IsZero() {
		scheduler.deadlineMissedSince = at
	}
	if at.Sub(scheduler.deadlineMissedSince) >= heldStateAdmissionDeadlineGrace {
		return scheduler.fail(ctx, fmt.Errorf(
			"held-state scheduler missed its admission deadline for %s: %w",
			heldStateAdmissionDeadlineGrace, err,
		))
	}
	scheduler.logger.WarnContext(ctx, "held-state scheduler tick missed its admission deadline; retrying",
		slog.String("event", "core.held_state_scheduler_deadline_missed"),
		slog.String("error_code", "held_state_scheduler_deadline_missed"),
	)
	return nil
}

func (scheduler *heldStateScheduler) processDueBatches(ctx context.Context) error {
	for {
		processed, err := scheduler.processor.ProcessDueHeldStates(ctx, scheduler.now().UTC(), heldStateBatchLimit)
		if errors.Is(err, automations.ErrAdmissionUnavailable) {
			return nil
		}
		if err != nil {
			return err
		}
		if processed < heldStateBatchLimit {
			return nil
		}
	}
}

func (scheduler *heldStateScheduler) fail(ctx context.Context, err error) error {
	scheduler.processor.StopAdmission()
	scheduler.logger.ErrorContext(ctx, "held-state scheduler failed",
		slog.String("event", "core.held_state_scheduler_failed"),
		slog.String("error_code", "held_state_scheduler_failed"),
	)
	return err
}
