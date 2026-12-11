package agent

import (
	"context"
	"log/slog"

	"github.com/mholtzscher/hearth/internal/platform/requestdiag"
)

// Conversation operations and stream preflight do not enter the turn failure
// boundary. Diagnose them here; turn execution keeps its service-owned record.
func logHTTPFailure(ctx context.Context, logger *slog.Logger, operation, stage string, err error) {
	if requestdiag.IsCallerCancellation(ctx, err) {
		return
	}
	requestdiag.LogInternalFailure(
		ctx,
		logger,
		requestdiag.Failure{
			Event:     "agent.http_internal_failure",
			Message:   "agent HTTP operation failed",
			Operation: operation,
			Stage:     stage,
		},
		err,
	)
}
