package automations

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/notifications"
)

// AutomationDevices provides reference validation, Command execution, and ownership verification.
type AutomationDevices interface {
	ValidateCommandReference(context.Context, devices.EntityID, devices.OperationName) error
	// ValidateObservationTrigger reports whether the Entity currently exists and
	// can be the source of an Observation Trigger and whether each comparison
	// pointer can select from its current State value when one is present.
	ValidateObservationTrigger(context.Context, devices.EntityID, []string) error
	// ValidateConditionEntity reports whether the Entity currently exists and is
	// stateful, so a Condition may select its retained State.
	ValidateConditionEntity(context.Context, devices.EntityID) error
	// GetEntityStateSnapshot reads one coherent State snapshot covering exactly
	// the requested Entity IDs.
	GetEntityStateSnapshot(context.Context, []devices.EntityID) (devices.EntityStateSnapshot, error)
	// ValidateEntityEventTrigger reports whether the Entity currently exists and
	// supports the exact Entity Event name.
	ValidateEntityEventTrigger(context.Context, devices.EntityID, devices.EntityEventName) error
	// ValidateNumericHistoryField reports whether the Entity exists and the pointer
	// is one of its catalogued numeric State fields.
	ValidateNumericHistoryField(context.Context, devices.EntityID, string) error
	// HistoryFieldInfo reports the kind and canonical quantity of one catalogued
	// State field ahead of a retained-history read.
	HistoryFieldInfo(context.Context, devices.EntityID, string) (devices.HistoryFieldInfo, error)
	// ValidateCommand validates current Operation support and returns the
	// normalized static parameters.
	ValidateCommand(context.Context, devices.CommandInput) (devices.CommandParameters, error)
	// CommandAdmissionOpen reports whether device Command admission is still open.
	CommandAdmissionOpen() bool
	// ExecuteCommand creates and executes one Command.
	ExecuteCommand(context.Context, devices.CommandInput) (devices.CommandResult, error)
	// GetCommand reads one Command for ownership verification.
	GetCommand(context.Context, devices.CommandID) (devices.CommandRecord, error)
}

// AutomationHistory reads the retained evidence Baselines need. Later Trigger
// preview support extends this capability with its other evidence reads.
type AutomationHistory interface {
	QueryHistory(context.Context, devices.HistoryQuery) (devices.HistoryQueryResult, error)
	QueryStateChanges(context.Context, devices.StateChangeQuery) (devices.StateChangeQueryResult, error)
	ReadFieldMinuteExtremes(
		context.Context,
		devices.FieldMinuteExtremesQuery,
	) ([]devices.FieldMinuteExtreme, error)
	ReadAvailabilityTimeline(
		context.Context,
		devices.AvailabilityTimelineQuery,
	) ([]devices.AvailabilityInterval, error)
}

// AutomationNotifications validates destinations and sends/verifies notification attempts.
type AutomationNotifications interface {
	GetDestination(context.Context, notifications.DestinationID) (notifications.Destination, error)
	Send(context.Context, notifications.SendInput) (notifications.Attempt, error)
	GetAttempt(context.Context, notifications.AttemptID) (notifications.Attempt, error)
}

// AutomationFunctions validates contracts and invokes/verifies reserved attempts.
type AutomationFunctions interface {
	ValidateContractReference(context.Context, adapters.ContractReference) error
	ValidateContractInput(context.Context, adapters.ContractInput) (json.RawMessage, error)
	InvokeReserved(context.Context, adapters.ReservedInvokeInput) (adapters.Invocation, error)
	GetInvocation(context.Context, adapters.InvocationID) (adapters.Invocation, error)
}

// Dependencies supplies logging, time, and identity constructors; zero-valued
// fields use production defaults except Functions, History, Notifications,
// HistoryRetention and HouseholdLocation.
type Dependencies struct {
	Functions       AutomationFunctions
	NewInvocationID func() (adapters.InvocationID, error)
	// History is required when evaluating a Baseline Trigger.
	History AutomationHistory
	// Notifications is required when saving or executing notification Steps.
	Notifications            AutomationNotifications
	NewNotificationAttemptID func() (notifications.AttemptID, error)
	Logger                   *slog.Logger
	Now                      func() time.Time
	// HouseholdLocation is required by schedule activation and processing.
	HouseholdLocation *time.Location
	// HeldStateStartupAt is the Core startup cutoff for buffered held-state Facts.
	// When unset, NewService uses Now at construction time.
	HeldStateStartupAt time.Time
	NewAutomationID    func() (AutomationID, error)
	NewRunID           func() (RunID, error)
	NewSkipID          func() (SkipID, error)
	NewCommandID       func() (devices.CommandID, error)
	NewCorrelationID   func() (devices.CorrelationID, error)
	// HistoryRetention is the terminal Automation history retention window
	// PruneHistory applies. It must be at least
	// MinimumAutomationHistoryRetention; zero is unconfigured and fails safely
	// at prune time, never at construction.
	HistoryRetention time.Duration
	// ObservationRetention is the retained Observation window a Trigger preview
	// uses when its request omits a range. Zero is unconfigured and fails at
	// preview time.
	ObservationRetention time.Duration
}

// WithDefaults returns a copy with every zero-valued collaborator replaced by
// its production default. Functions, History, Notifications, HistoryRetention
// and HouseholdLocation remain unconfigured so their workflows fail explicitly
// rather than invent defaults.
func (dependencies Dependencies) WithDefaults() Dependencies {
	if dependencies.NewInvocationID == nil {
		dependencies.NewInvocationID = adapters.NewInvocationID
	}
	if dependencies.NewNotificationAttemptID == nil {
		dependencies.NewNotificationAttemptID = notifications.NewAttemptID
	}
	logger := dependencies.Logger
	if logger == nil {
		logger = slog.Default().With(slog.String("component", "automations"))
	}
	dependencies.Logger = logger
	if dependencies.Now == nil {
		dependencies.Now = time.Now
	}
	if dependencies.NewAutomationID == nil {
		dependencies.NewAutomationID = NewAutomationID
	}
	if dependencies.NewRunID == nil {
		dependencies.NewRunID = NewRunID
	}
	if dependencies.NewSkipID == nil {
		dependencies.NewSkipID = NewSkipID
	}
	if dependencies.NewCommandID == nil {
		dependencies.NewCommandID = devices.NewCommandID
	}
	if dependencies.NewCorrelationID == nil {
		dependencies.NewCorrelationID = devices.NewCorrelationID
	}
	return dependencies
}
