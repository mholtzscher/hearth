package adapters

import (
	"context"
	"log/slog"

	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

// InvocationCompleted reports one Function invocation's committed terminal
// state to the module's completion event and counter. The sqlite transaction
// helper calls it once after a terminal record commits.
type InvocationCompleted func(ctx context.Context, invocation Invocation)

// NewInvocationCompleted builds the Function invocation completion owner. It
// logs the committed record and counts it; it never reads or classifies outside
// the record it receives.
func NewInvocationCompleted(logger *slog.Logger) InvocationCompleted {
	logger = telemetry.OutcomeLogger(logger, "adapters")
	return func(ctx context.Context, invocation Invocation) {
		status, reasonCode, ok := invocationCompletion(invocation)
		if !ok || invocation.Completion == nil {
			return
		}
		duration := invocation.Completion.At.Sub(invocation.StartedAt)
		telemetry.ReportOutcome(ctx, logger, telemetry.Outcome{
			Event:    "function.invocation_completed",
			Message:  "function invocation completed",
			Attrs:    []slog.Attr{slog.String("invocation_id", string(invocation.ID))},
			Status:   status,
			CodeKey:  "reason_code",
			Code:     reasonCode,
			Duration: &duration,
			Counter:  functionInvocationCounter,
		})
	}
}

// DiscardInvocationCompleted is a no-op InvocationCompleted for tests and
// callers that do not observe completion events.
func DiscardInvocationCompleted(context.Context, Invocation) {}

func invocationCompletion(invocation Invocation) (string, string, bool) {
	if invocation.Completion == nil {
		return "", "", false
	}
	switch evidence := invocation.Completion.Evidence.(type) {
	case Succeeded:
		return "succeeded", "", true
	case Failed:
		return "failed", evidence.ReasonCode, true
	case NotExecuted:
		return "not_executed", evidence.ReasonCode, true
	case Unknown:
		return "unknown", evidence.ReasonCode, true
	default:
		return "", "", false
	}
}

// functionInvocationCounter counts finished Function invocations by status.
//
//nolint:gochecknoglobals // One counter shared by the process-wide completion hook.
var functionInvocationCounter = telemetry.NewOutcomeCounter(
	"hearth.function.invocations", "Finished Function invocations by status.", "{invocation}",
)
