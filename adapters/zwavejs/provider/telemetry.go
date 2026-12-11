// telemetry.go owns fixed span outcomes for Adapter-initiated work. A code never carries upstream error text.

package zwavejs

import (
	"context"

	"go.opentelemetry.io/otel/trace"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

// connectionCycleError maps one websocket connection generation's outcome to a fixed span code. Expected shutdown
// cancellation is not a fault and carries no code; the caller ends the span with FinishCycle on the run context that
// owns shutdown. An unanswered request is a transport failure rather than a clean generation end.
func connectionCycleError(err error) string {
	switch {
	case err == nil:
		return ""
	case isRequestTimeout(err):
		return codeUpstreamConnectionFailed
	case isContextCancellation(err):
		return ""
	default:
		return zwaveJSErrorCode(err)
	}
}

// reconcileCycleError maps one node reconciliation outcome to a fixed span code. A canceled reconciliation is
// generation teardown, which the caller classifies against the run context; a failed SDK Session call and a lost
// connection are distinct failures.
func reconcileCycleError(err error) string {
	switch {
	case err == nil, isContextCancellation(err):
		return ""
	case isSessionOperationFailed(err):
		return codeSessionOperationFailed
	default:
		return codeUpstreamConnectionFailed
	}
}

// finishCommandWrite ends one node.set_value span. A refused or rejected write is a modeled failure with its fixed
// code, a write whose deadline elapsed is a modeled ambiguous outcome because the Command can no longer be confirmed,
// shutdown cancellation is not a fault, and any other failure is a transport fault.
func finishCommandWrite(shutdown context.Context, span trace.Span, err error) {
	switch {
	case err == nil:
		adapter.EndCycle(span, "")
	case isSetValueRefused(err):
		adapter.EndCycleModeled(span, codeSetValueRefused)
	case isUpstreamRejection(err):
		adapter.EndCycleModeled(span, codeUpstreamRejected)
	case isRequestTimeout(err), isContextCancellation(err):
		if shutdown.Err() != nil {
			adapter.FinishCycle(shutdown, span, "")
			return
		}
		adapter.EndCycleModeled(span, codeAmbiguousSetValue)
	default:
		adapter.EndCycle(span, codeUpstreamConnectionFailed)
	}
}
