package agent

import (
	"context"
	"log/slog"
	"time"

	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

// Turn outcomes reported by agent.turn_completed and counted by
// hearth.agent.turns. An owner cancellation is neither a success nor a fault.
const (
	turnStatusCompleted = "completed"
	turnStatusFailed    = "failed"
	turnStatusCancelled = "cancelled"
)

// turnCompletion is one turn's terminal outcome. started is nil when the turn
// never held the conversation, so no duration is reported. The token totals
// accumulate each model response's usage over the turn.
type turnCompletion struct {
	status       string
	stage        string
	errorCode    string
	started      *time.Time
	inputTokens  int64
	outputTokens int64
}

// completeTurn reports a turn's outcome once from the service that ran it. A
// turn has no durable record, so this covers live turns only. The same record
// increments hearth.agent.turns, keeping outcome monitoring independent of the
// log level and log exporter.
func (service *Service) completeTurn(ctx context.Context, conversationID string, completion turnCompletion) {
	attributes := []slog.Attr{
		slog.String("conversation_id", conversationID),
	}
	if completion.stage != "" {
		attributes = append(attributes, slog.String("stage", completion.stage))
	}
	attributes = append(attributes,
		slog.Int64("input_tokens", completion.inputTokens),
		slog.Int64("output_tokens", completion.outputTokens),
	)
	var duration *time.Duration
	if completion.started != nil {
		elapsed := time.Since(*completion.started)
		duration = &elapsed
	}
	telemetry.ReportOutcome(ctx, service.logger, telemetry.Outcome{
		Event:    "agent.turn_completed",
		Message:  "agent turn completed",
		Attrs:    attributes,
		Status:   completion.status,
		CodeKey:  "failure_code",
		Code:     completion.errorCode,
		Duration: duration,
		Counter:  turnsCounter,
	})
}

// completionWithUsage adds the turn's accumulated provider usage when the
// agent runner was reached.
func completionWithUsage(completion turnCompletion, trace *turnTrace) turnCompletion {
	if trace != nil {
		completion.inputTokens, completion.outputTokens = trace.usage()
	}
	return completion
}

// turnsCounter counts finished turns by status and, for a failure, its fixed
// failure code. Tests reset it after installing their own MeterProvider.
//
//nolint:gochecknoglobals // One counter shared by the process-wide completion hook.
var turnsCounter = telemetry.NewOutcomeCounter(
	"hearth.agent.turns", "Finished Agent turns by status.", "{turn}",
)
