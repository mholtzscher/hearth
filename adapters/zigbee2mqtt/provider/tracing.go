package zigbee2mqtt

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel/trace"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

// commandDeadlineCode is the fixed code for a Command whose upstream write
// outlived the Command deadline.
const commandDeadlineCode = "command_deadline"

// cycleErrorCode classifies one Adapter cycle failure with the same fixed codes
// as the reconnect diagnostics. Expected cancellation is not a fault, so it
// carries no code; the caller ends the span with FinishCycle on the run context
// that owns shutdown, which records cancellation as "cancelled".
func cycleErrorCode(err error) string {
	if err == nil || errors.Is(err, context.Canceled) {
		return ""
	}
	return zigbee2MQTTErrorCode(err)
}

// finishCommandWrite ends one MQTT Command-write span. An expired Command is a
// modeled failure: the Command's own deadline ended the publication after the
// Command could no longer be observed. Cancellation is not a fault, and any
// other publication failure is an upstream transport fault.
func finishCommandWrite(ctx context.Context, span trace.Span, err error) {
	switch {
	case err == nil:
		adapter.EndCycle(span, "")
	case errors.Is(err, context.DeadlineExceeded):
		adapter.EndCycleModeled(span, commandDeadlineCode)
	case errors.Is(err, context.Canceled) && ctx.Err() != nil:
		adapter.FinishCycle(ctx, span, "")
	default:
		adapter.EndCycle(span, zigbee2MQTTErrorCode(err))
	}
}
