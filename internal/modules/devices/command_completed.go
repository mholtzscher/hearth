package devices

import (
	"context"
	"log/slog"
	"time"

	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

// CommandCompleted reports one Command that reached a terminal state and
// committed it. The devices repository calls it after a successful commit,
// once per changed row, with the committed record. A rollback or an idempotent
// replay reports nothing. It must not block or panic.
type CommandCompleted func(ctx context.Context, record CommandRecord)

// NewCommandCompleted builds the one completion-event and counter owner for
// Commands. It records the durable outcome as an Info event and increments
// hearth.commands with the same status and failure code.
func NewCommandCompleted(logger *slog.Logger) CommandCompleted {
	logger = telemetry.OutcomeLogger(logger, "devices")
	return func(ctx context.Context, record CommandRecord) {
		var duration *time.Duration
		if record.CompletedAt != nil {
			elapsed := record.CompletedAt.Sub(record.RequestedAt)
			duration = &elapsed
		}
		failureCode := ""
		if record.FailureCode != nil {
			failureCode = string(*record.FailureCode)
		}
		telemetry.ReportOutcome(ctx, logger, telemetry.Outcome{
			Event:   "command.completed",
			Message: "command completed",
			Attrs: []slog.Attr{
				slog.String("command_id", string(record.ID)),
				slog.String("entity_id", string(record.EntityID)),
			},
			Status:   string(record.Status),
			CodeKey:  "failure_code",
			Code:     failureCode,
			Duration: duration,
			Counter:  commandCounter,
		})
	}
}

// DiscardCommandCompleted drops every completion report, for tests and
// assemblies that do not need Command outcomes.
func DiscardCommandCompleted(context.Context, CommandRecord) {}

// commandCounter counts terminal Commands by status and failure code.
//
//nolint:gochecknoglobals // One counter shared by the process-wide completion hook.
var commandCounter = telemetry.NewOutcomeCounter(
	"hearth.commands", "Terminal Commands by status.", "{command}",
)
