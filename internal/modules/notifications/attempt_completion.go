package notifications

import (
	"context"
	"log/slog"
	"time"

	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

// AttemptCompleted reports one Notification attempt's committed terminal state
// to the module's completion event and counter. The sqlite transaction helper
// calls it once after a terminal record commits.
type AttemptCompleted func(ctx context.Context, attempt Attempt)

// NewAttemptCompleted builds the Notification attempt completion owner. It logs
// the committed record and counts it; it never reads or classifies outside the
// record it receives.
func NewAttemptCompleted(logger *slog.Logger) AttemptCompleted {
	logger = telemetry.OutcomeLogger(logger, "notifications")
	return func(ctx context.Context, attempt Attempt) {
		status, duration, ok := attemptCompletion(attempt)
		if !ok {
			return
		}
		telemetry.ReportOutcome(ctx, logger, telemetry.Outcome{
			Event:    "notification.attempt_completed",
			Message:  "notification attempt completed",
			Attrs:    []slog.Attr{slog.String("attempt_id", string(attempt.ID))},
			Status:   status,
			CodeKey:  "reason_code",
			Code:     attempt.ReasonCode,
			Duration: &duration,
			Counter:  notificationAttemptCounter,
		})
	}
}

// DiscardAttemptCompleted is a no-op AttemptCompleted for tests and callers that
// do not observe completion events.
func DiscardAttemptCompleted(context.Context, Attempt) {}

func attemptCompletion(attempt Attempt) (string, time.Duration, bool) {
	if attempt.CompletedAt == nil || attempt.Outcome == "" {
		return "", 0, false
	}
	return string(attempt.Outcome), attempt.CompletedAt.Sub(attempt.StartedAt), true
}

// notificationAttemptCounter counts finished Notification attempts by outcome.
//
//nolint:gochecknoglobals // One counter shared by the process-wide completion hook.
var notificationAttemptCounter = telemetry.NewOutcomeCounter(
	"hearth.notification.attempts", "Finished Notification attempts by outcome.", "{attempt}",
)
