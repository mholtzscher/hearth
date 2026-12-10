// telemetry.go owns fixed span outcomes for Adapter-initiated work. A code never carries upstream error text.

package zwavejs

// connectionCycleError maps one websocket connection generation's outcome to a fixed span code. Expected shutdown
// cancellation is not a fault, and an unanswered request is a transport failure rather than a clean generation end.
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
// generation teardown; a failed SDK Session call and a lost connection are distinct failures.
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

// commandWriteCycleError maps one node.set_value outcome to a fixed span code. A refused or rejected write is a modeled
// outcome; an unanswered write is ambiguous, and any other failure is a transport fault.
func commandWriteCycleError(err error) string {
	switch {
	case err == nil,
		isSetValueRefused(err),
		isUpstreamRejection(err):
		return ""
	case isRequestTimeout(err):
		return codeAmbiguousSetValue
	case isContextCancellation(err):
		return ""
	default:
		return codeUpstreamConnectionFailed
	}
}
