package automations

import (
	"errors"
	"fmt"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// invalid reports one invalid Automation value behind the shared class prefix.
func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalidAutomation}, args...)...)
}

// Stable domain error classes for transport mapping without inspecting error text.
var (
	// ErrAutomationNotFound reports that no current Automation definition exists
	// for the requested identity.
	ErrAutomationNotFound = errors.New("automation not found")
	// ErrHistoryNotFound reports that no retained Run or Skip exists for the
	// requested identity within the Automation.
	ErrHistoryNotFound = errors.New("automation history not found")
	// ErrInvalidAutomation reports definition, identifier, comparison, or
	// admission input that cannot be accepted.
	ErrInvalidAutomation = errors.New("invalid automation")
	// ErrRevisionConflict reports an expected revision that is not the current one.
	ErrRevisionConflict = errors.New("automation revision conflict")
	// ErrAutomationBusy reports that the Automation already has a running Run.
	ErrAutomationBusy = errors.New("automation is busy")
	// ErrAdmissionUnavailable reports that automation or Command admission is already closed.
	ErrAdmissionUnavailable = errors.New("automation admission is unavailable")
	// ErrInvalidDeviceFact reports one Device Fact whose family, identity, or
	// payload is contradictory or malformed.
	ErrInvalidDeviceFact = errors.New("invalid device fact")
	// ErrConditionSnapshotRequired reports an Entity missing from the Service's
	// pre-read State snapshot.
	ErrConditionSnapshotRequired = errors.New("automation condition snapshot coverage is incomplete")
	// ErrAutomationConditionsBlocked reports that manual admission committed a
	// Condition Skip instead of a Run.
	ErrAutomationConditionsBlocked = errors.New("automation conditions prevented manual admission")
	// ErrBaselineRequired reports Baseline keys the Service did not prepare before
	// an admission transaction that needs them.
	ErrBaselineRequired = errors.New("automation Baseline evidence is required")
	// ErrPreviewInvalidQuery reports a malformed Trigger preview request.
	ErrPreviewInvalidQuery = errors.New("automation trigger preview query is invalid")
	// ErrPreviewInvalidTrigger reports a preview Trigger that fails definition validation.
	ErrPreviewInvalidTrigger = errors.New("automation preview Trigger is invalid")
	// ErrPreviewUnsupportedTriggerKind reports a preview Trigger that is not a hold.
	ErrPreviewUnsupportedTriggerKind = errors.New("automation preview Trigger kind is unsupported")
	// ErrPreviewUnsupportedField reports a value pointer whose catalogued type
	// does not fit the comparison.
	ErrPreviewUnsupportedField = errors.New("automation preview field is unsupported")
	// ErrPreviewUnsupportedComparison reports eq or ne on a numeric field.
	ErrPreviewUnsupportedComparison = errors.New("automation preview comparison is unsupported")
	// ErrPreviewInvalidRange reports a range outside the retained observation window.
	ErrPreviewInvalidRange = errors.New("automation preview range is invalid")
	// ErrPreviewQueryLimit reports evidence wider than its row bound.
	ErrPreviewQueryLimit = errors.New("automation preview evidence exceeds its row bound")
	// ErrPreviewInsufficientHistory reports too little evidence to propose a value.
	ErrPreviewInsufficientHistory = errors.New("automation proposal history is insufficient")
)

// BaselineRequiredError reports a definition-edit race between the Service's
// Baseline pre-read and the admission transaction. Keys carries the
// transaction's complete missing set.
type BaselineRequiredError struct {
	Keys []BaselineKey
}

// Error reports the fixed class message without echoing Baseline identities.
func (*BaselineRequiredError) Error() string {
	return "automation Baseline evidence is required"
}

// Is matches [ErrBaselineRequired] for [errors.Is].
func (*BaselineRequiredError) Is(target error) bool {
	return target == ErrBaselineRequired
}

// ConditionSnapshotRequiredError reports a definition-edit race between the
// Service's State pre-read and the admission transaction. RequiredEntityIDs
// carries the transaction's complete required set.
type ConditionSnapshotRequiredError struct {
	RequiredEntityIDs []devices.EntityID
}

// Error reports the fixed class message without echoing Entity identities.
func (*ConditionSnapshotRequiredError) Error() string {
	return "automation condition snapshot coverage is incomplete"
}

// Is matches [ErrConditionSnapshotRequired] for [errors.Is].
func (*ConditionSnapshotRequiredError) Is(target error) bool {
	return target == ErrConditionSnapshotRequired
}

// ConditionsBlockedError reports a manual admission that already committed a
// Condition Skip; the Service constructs it after the transaction commits.
type ConditionsBlockedError struct {
	AutomationID AutomationID
	SkipID       SkipID
	Reason       SkipReason
}

// Error reports the fixed class message without echoing definitions or values.
func (*ConditionsBlockedError) Error() string {
	return "automation conditions prevented manual admission"
}

// Is matches [ErrAutomationConditionsBlocked] for [errors.Is].
func (*ConditionsBlockedError) Is(target error) bool {
	return target == ErrAutomationConditionsBlocked
}
