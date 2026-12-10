package zigbee2mqtt

import (
	"context"
	"errors"
)

// cycleErrorCode classifies one Adapter cycle failure with the same fixed codes
// as the reconnect diagnostics. Expected cancellation is not a fault, so the
// span records a success outcome instead.
func cycleErrorCode(err error) string {
	if err == nil || errors.Is(err, context.Canceled) {
		return ""
	}
	return zigbee2MQTTErrorCode(err)
}

// commandWriteErrorCode classifies one MQTT Command publication. A Command
// deadline or cancellation is an expected outcome, not a transport fault.
func commandWriteErrorCode(err error) string {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return ""
	}
	return zigbee2MQTTErrorCode(err)
}
