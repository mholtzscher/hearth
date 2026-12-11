package hearthd

import "context"

// ReadinessChecker reports whether the Core runtime can currently serve work.
type ReadinessChecker interface {
	Check(context.Context) error
}

// CommandAdmissionChecker is the narrow readiness seam for Command
// admission. It stays separate from the broad Devices API so readiness can
// never bypass admission.
type CommandAdmissionChecker interface {
	CommandAdmissionOpen() bool
}

// OperationAdmissionChecker keeps readiness separate from operation APIs.
// Automation, Function, and Agent services each supply their own independent
// gate.
type OperationAdmissionChecker interface {
	AdmissionOpen() bool
}

// CoreReadiness is the single Core readiness computation shared by /readyz and
// the hearth.core.ready gauge. Dependency readiness is evaluated first, then
// every admission gate, so both surfaces agree on whether Core can serve work
// and on the fixed reason when it cannot. Only NewCoreReadiness builds one, so
// a bare dependency checker cannot be wired into either surface.
type CoreReadiness struct {
	base       ReadinessChecker
	command    CommandAdmissionChecker
	automation OperationAdmissionChecker
	function   OperationAdmissionChecker
	agent      OperationAdmissionChecker
}

// NewCoreReadiness composes dependency readiness with the Command, Automation,
// Function, and Agent admission gates. The assembled value is the one check
// the HTTP readiness endpoint and the readiness gauge must both use. A nil
// dependency checker or gate counts as unready, because a runtime that omits
// one cannot serve the work it admits.
func NewCoreReadiness(
	base ReadinessChecker,
	command CommandAdmissionChecker,
	automation OperationAdmissionChecker,
	function OperationAdmissionChecker,
	agent OperationAdmissionChecker,
) *CoreReadiness {
	return &CoreReadiness{
		base: base, command: command, automation: automation, function: function, agent: agent,
	}
}

// Check reports the first readiness dependency or admission gate that is
// closed. Dependency failures keep their own code; a closed gate has its own.
func (readiness *CoreReadiness) Check(ctx context.Context) error {
	if readiness.base == nil {
		return readinessError{code: "dependencies_uninitialized"}
	}
	if err := readiness.base.Check(ctx); err != nil {
		return err
	}
	switch {
	case readiness.command == nil || !readiness.command.CommandAdmissionOpen():
		return readinessError{code: "command_admission_closed"}
	case readiness.automation == nil || !readiness.automation.AdmissionOpen():
		return readinessError{code: "automation_admission_closed"}
	case readiness.function == nil || !readiness.function.AdmissionOpen():
		return readinessError{code: "function_admission_closed"}
	case readiness.agent == nil || !readiness.agent.AdmissionOpen():
		return readinessError{code: "agent_admission_closed"}
	default:
		return nil
	}
}
