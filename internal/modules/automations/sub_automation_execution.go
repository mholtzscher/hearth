package automations

import (
	"context"
	"errors"
	"log/slog"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func (service *Service) executeSubAutomation(ctx context.Context, parent Run, id StepID, step SubAutomationStep) bool {
	if !service.executionOpen() || ctx.Err() != nil {
		service.interruptBranchRun(ctx, parent.ID, id, service.executionStopReason())
		return false
	}
	reservation, ok := service.admission.TryAcquire()
	if !ok {
		service.interruptBranchRun(ctx, parent.ID, id, service.executionStopReason())
		return false
	}
	admission, cancel := context.WithTimeout(ctx, AdmissionTimeout)
	snapshot := emptyEntityStateSnapshot()
	record, err := service.repository.GetAutomation(admission, step.AutomationID)
	if err == nil && record.Definition.Conditions != nil {
		var required []devices.EntityID
		required, err = RequiredConditionEntityIDs(*record.Definition.Conditions)
		if err == nil {
			snapshot, err = service.readConditionStateSnapshot(admission, required)
		}
	} else if errors.Is(err, ErrAutomationNotFound) {
		err = nil
	}
	var child *Run
	var rejection *SubAutomationExecutionDetails
	input := SubAutomationStepInput{ParentRunID: parent.ID, StepID: id}
	if err == nil {
		child, rejection, err = service.repository.AdmitSubAutomationRun(
			admission,
			input,
			snapshot,
			service.dependencies.Now().UTC(),
		)
	}
	cancel()
	reservation.Release()
	if err != nil {
		service.interruptRunExecutorFault(ctx, parent.ID, id)
		return false
	}
	if rejection != nil || child == nil {
		service.rejectSubAutomation(ctx, parent, id, rejection)
		return false
	}
	service.logRunStarted(ctx, *child)
	service.executeRun(ctx, *child)
	if !service.executionOpen() || ctx.Err() != nil {
		write, cancelWrite := context.WithTimeout(ctx, automationPersistenceTimeout)
		err = service.repository.CompleteStep(write, StepExecutionCompletion{RunID: parent.ID, StepID: id,
			Evidence: SubAutomationStopped{At: service.dependencies.Now().UTC(), ReasonCode: FailureCoreStopping}})
		cancelWrite()
		if err != nil {
			service.interruptRunExecutorFault(ctx, parent.ID, id)
			return false
		}
		service.logRunCompleted(ctx, parent.ID, InterruptedRun{FailureCode: FailureCoreStopping})
		return false
	}
	write, cancelWrite := context.WithTimeout(ctx, automationPersistenceTimeout)
	details, err := service.repository.CompleteSubAutomationStep(write, input, service.dependencies.Now().UTC())
	cancelWrite()
	if err != nil {
		service.interruptRunExecutorFault(ctx, parent.ID, id)
		return false
	}
	service.recordStepOutcome(ctx, parent.ID, details)
	_, succeeded := details.State.(SubAutomationSucceeded)
	return succeeded
}

// rejectSubAutomation records a committed rejection and logs it. A nil rejection
// breaks the admission contract and is treated as an executor fault.
func (service *Service) rejectSubAutomation(
	ctx context.Context,
	parent Run,
	id StepID,
	rejection *SubAutomationExecutionDetails,
) {
	if rejection == nil {
		service.interruptRunExecutorFault(ctx, parent.ID, id)
		return
	}
	service.recordStepOutcome(ctx, parent.ID, *rejection)
	service.dependencies.Logger.InfoContext(ctx, "automation invocation rejected",
		slog.String("event", "automation.sub_automation_rejected"),
		slog.String("run_id", string(parent.ID)), slog.String("step_id", string(id)))
}
