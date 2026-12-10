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

// HeldBaselineCause retains the window, reading, and Baseline its matched Trigger compared.
type HeldBaselineCause struct{ Evidence HeldBaselineEvidence }

// HeldAvailabilityCause retains the window and the status found at expiry.
type HeldAvailabilityCause struct{ Evidence HeldAvailabilityEvidence }

// ScheduleCause identifies a sampled household-local schedule match.
type ScheduleCause struct{}

// InvocationCause identifies the parent Step that admitted a child Run or Skip.
type InvocationCause struct {
	ParentAutomationID AutomationID
	ParentRunID        RunID
	ParentStepID       StepID
}

func (ManualCause) isAdmissionCause()           {}
func (DeviceFactCause) isAdmissionCause()       {}
func (HeldStateCause) isAdmissionCause()        {}
func (HeldBaselineCause) isAdmissionCause()     {}
func (HeldAvailabilityCause) isAdmissionCause() {}
func (ScheduleCause) isAdmissionCause()         {}
func (InvocationCause) isAdmissionCause()       {}
