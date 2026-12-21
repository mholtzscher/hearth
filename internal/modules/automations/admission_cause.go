package automations

// AdmissionCause is the immutable evidence for one admission attempt.
//
//sumtype:decl
type AdmissionCause interface{ isAdmissionCause() }

// ManualCause identifies an operator invocation with no matched Triggers.
type ManualCause struct{}

// DeviceFactCause retains the complete owned Fact that matched the definition.
type DeviceFactCause struct{ Fact DeviceFact }

// HeldStateCause retains the elapsed window and its matched Trigger.
type HeldStateCause struct{ Evidence HeldStateEvidence }

// SequenceCause retains the complete ordered confirmations for one sequence.
type SequenceCause struct{ Evidence SequenceEvidence }

// ScheduleCause identifies a sampled household-local schedule match.
type ScheduleCause struct{}

// InvocationCause identifies the parent Step that admitted a child Run or Skip.
type InvocationCause struct {
	ParentAutomationID AutomationID
	ParentRunID        RunID
	ParentStepID       StepID
}

func (ManualCause) isAdmissionCause()     {}
func (DeviceFactCause) isAdmissionCause() {}
func (HeldStateCause) isAdmissionCause()  {}
func (SequenceCause) isAdmissionCause()   {}
func (ScheduleCause) isAdmissionCause()   {}
func (InvocationCause) isAdmissionCause() {}
