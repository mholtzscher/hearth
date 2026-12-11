package automations

import (
	"context"
	"log/slog"

	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

// RunCompleted reports one Run after its terminal state has committed. A
// repository calls it once per Run its transaction changed, after Commit.
type RunCompleted func(ctx context.Context, run Run)

// NewRunCompleted builds the completion hook that logs one automation.run_completed
// record and counts one hearth.automation.runs point from the committed Run.
func NewRunCompleted(logger *slog.Logger) RunCompleted {
	logger = telemetry.OutcomeLogger(logger, "automations")
	return func(ctx context.Context, run Run) {
		completedAt, failureCode := RunStateCompletion(run.State)
		if completedAt == nil {
			// Only a committed terminal Run reaches the hook; a reset or
			// malformed record must not panic the durable path.
			return
		}
		status := RunStateStatus(run.State)
		attributes := []slog.Attr{
			slog.String("run_id", string(run.ID)),
			slog.String("automation_id", string(run.AutomationID)),
		}
		if cause, invocation := run.Cause.(InvocationCause); invocation {
			attributes = append(attributes, slog.String("parent_run_id", string(cause.ParentRunID)))
		}
		code := ""
		if failureCode != nil {
			code = *failureCode
		}
		duration := completedAt.Sub(run.StartedAt)
		telemetry.ReportOutcome(ctx, logger, telemetry.Outcome{
			Event:    "automation.run_completed",
			Message:  "automation run completed",
			Attrs:    attributes,
			Status:   string(status),
			CodeKey:  "failure_code",
			Code:     code,
			Duration: &duration,
			Counter:  runCounter,
		})
	}
}

// DiscardRunCompleted ignores every Run. Tests and assemblies without telemetry
// pass it as the required completion hook.
func DiscardRunCompleted(context.Context, Run) {}

// runCounter counts terminal Runs by status and failure code.
//
//nolint:gochecknoglobals // One counter shared by the process-wide completion hook.
var runCounter = telemetry.NewOutcomeCounter(
	"hearth.automation.runs", "Completed Automation Runs by status.", "{run}",
)
