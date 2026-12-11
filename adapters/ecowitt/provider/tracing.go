package ecowitt

import (
	"context"
	"errors"
)

// connectCycleErrorCode classifies one MQTT connection generation with the
// existing fixed codes. Expected cancellation is not a fault, so it carries no
// code; the caller ends the span with FinishCycle on the run context that owns
// shutdown, which records cancellation as "cancelled".
func connectCycleErrorCode(err error) string {
	if err == nil || errors.Is(err, context.Canceled) {
		return ""
	}
	return ecowittConnectionErrorCode(err)
}
