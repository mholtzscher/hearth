package automations

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/mholtzscher/hearth/internal/process/lifecycle"
)

// AdmissionTimeout bounds one automatic or manual admission, including its
// definition pre-read, Condition State snapshot read, and repository transaction.
const AdmissionTimeout = 2 * time.Second

// Service manages automation definitions, Run admission, and execution.
type Service struct {
	repository   Repository
	devices      AutomationDevices
	history      AutomationHistory
	dependencies Dependencies

	// admission tracks both admission transactions and Run workers for Drain.
	admission       *lifecycle.AdmissionGroup
	executionStop   context.Context
	cancelExecution context.CancelCauseFunc

	// Function reservation commits and execution closure share one cutoff.
	functionReservationMutex sync.Mutex

	// baselineMutex guards the per-key Baseline cache.
	baselineMutex sync.Mutex
	baselineCache map[BaselineKey]baselineCacheEntry

	heldStateStartupAt time.Time
}

// NewService assembles the automation service from its persistence seam, the
// devices-facing seam, and process-owned collaborators.
func NewService(
	repository Repository,
	automationDevices AutomationDevices,
	dependencies Dependencies,
) *Service {
	dependencies = dependencies.WithDefaults()
	executionStop, cancelExecution := context.WithCancelCause(context.Background())
	startupAt := dependencies.HeldStateStartupAt
	if startupAt.IsZero() {
		startupAt = dependencies.Now()
	}
	service := &Service{
		repository:         repository,
		devices:            automationDevices,
		history:            dependencies.History,
		dependencies:       dependencies,
		admission:          lifecycle.NewAdmissionGroup(),
		executionStop:      executionStop,
		cancelExecution:    cancelExecution,
		baselineCache:      make(map[BaselineKey]baselineCacheEntry),
		heldStateStartupAt: startupAt.UTC(),
	}
	return service
}

// StopAdmission rejects new Runs with [ErrAdmissionUnavailable], wakes pending
// delays, and lets admitted Runs finish their current external operation.
// An in-progress bounded Function reservation write settles before closure.
func (service *Service) StopAdmission() {
	service.stopExecution(FailureCoreStopping)
}

// stopExecution broadcasts the first stop cause without canceling device Commands.
func (service *Service) stopExecution(reason string) {
	service.functionReservationMutex.Lock()
	defer service.functionReservationMutex.Unlock()
	service.cancelExecution(errors.New(reason))
	service.admission.CloseAdmission()
}

func (service *Service) executionStopReason() string {
	if cause := context.Cause(service.executionStop); cause != nil {
		return cause.Error()
	}
	return FailureCoreStopping
}

// AdmissionOpen reports whether lifecycle gates allow new Runs.
func (service *Service) AdmissionOpen() bool {
	return service.admission.AdmissionOpen()
}

// Drain closes admission and joins admitted Runs without canceling external operations. A
// context error stops waiting, not the Runs.
func (service *Service) Drain(ctx context.Context) error {
	service.StopAdmission()
	return service.admission.Wait(ctx)
}

// InterruptActiveRuns marks running Runs and Steps interrupted on restart.
func (service *Service) InterruptActiveRuns(ctx context.Context, at time.Time) error {
	if err := service.repository.InterruptActiveRuns(ctx, at, FailureCoreRestarted); err != nil {
		return err
	}
	service.dependencies.Logger.WarnContext(
		ctx,
		"automation runs interrupted",
		slog.String("event", "automation.run_interrupted"),
		slog.String("reason", FailureCoreRestarted),
	)
	return nil
}
