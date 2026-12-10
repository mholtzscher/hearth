package ecowitt

import (
	"context"
	"errors"
)

// connectCycleErrorCode classifies one MQTT connection generation with the
// existing fixed codes. Expected cancellation is not a fault, so the span
// records a success outcome instead.
func connectCycleErrorCode(err error) string {
	if err == nil || errors.Is(err, context.Canceled) {
		return ""
	}
	return ecowittConnectionErrorCode(err)
}
