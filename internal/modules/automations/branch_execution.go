package automations

import (
	"context"
	"errors"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func (service *Service) executionOpen() bool {
	return service.executionStop.Err() == nil && service.AdmissionOpen() && service.devices != nil &&
		service.devices.CommandAdmissionOpen()
}

func (service *Service) executeSequence(
	ctx context.Context,
	run Run,
	steps []Step,
	values *runValues,
) bool {
	for _, step := range steps {
		stepContext, span := startStepSpan(ctx, step)
		completed := service.executeStep(stepContext, run, step, values)
		endStepSpan(span, completed)
		if !completed {
			return false
		}
	}
	return true
}

// executeStep dispatches one Step of the closed Step family, preserving
// per-kind gates and Run stop behavior. It reports whether the Run may continue.
func (service *Service) executeStep(ctx context.Context, run Run, step Step, values *runValues) bool {
	switch body := step.Body.(type) {
	case CommandStep:
		return service.executeCommand(ctx, run, step.ID, body, values)
	case IfStep, ChooseStep:
		return service.executeBranch(ctx, run, step, values)
	case DelayStep:
		return service.executeDelay(ctx, run, step.ID, body)
	case NotificationStep:
		return service.executeNotification(ctx, run, step.ID, body, values)
	case FunctionStep:
		return service.executeFunction(ctx, run, step.ID, body, values)
	case SubAutomationStep:
		return service.executeSubAutomation(ctx, run, step.ID, body)
	case SetVariablesStep:
		return service.executeAssignment(ctx, run, values, step.ID, body)
	case ReadStateStep:
		return service.executeReadState(ctx, run, values, step.ID, body)
	default:
		service.interruptBranchRun(ctx, run.ID, step.ID, FailureExecutorFault)
		return false
	}
}

func (service *Service) executeBranch(
	ctx context.Context,
	run Run,
	step Step,
	values *runValues,
) bool {
	if !service.executionOpen() {
		service.interruptBranchRun(ctx, run.ID, step.ID, service.executionStopReason())
		return false
	}
	decision, err := service.evaluateReachedBranch(ctx, run, step, values)
	if !service.executionOpen() || ctx.Err() != nil {
		service.interruptBranchRun(ctx, run.ID, step.ID, service.executionStopReason())
		return false
	}
	if err != nil && decision.Outcome() != BranchError {
		service.interruptBranchRun(ctx, run.ID, step.ID, FailureExecutorFault)
		return false
	}
	var failure *ValueFailure
	if _, ok := errors.AsType[*valueResolutionError](err); ok {
		f := valueFailure("", err, nil)
		failure = &f
	}
	writeContext, cancel := context.WithTimeout(ctx, automationPersistenceTimeout)
	err = service.repository.RecordStep(
		writeContext,
		StepExecutionRecord{
			RunID:    run.ID,
			StepID:   step.ID,
			Evidence: BranchDecided{Decision: decision, ValueFailure: failure},
		},
	)
	cancel()
	if err != nil {
		service.interruptBranchRun(ctx, run.ID, step.ID, FailureExecutorFault)
		return false
	}
	service.recordStepOutcome(ctx, run.ID, BranchExecutionDetails{Decision: decision, ValueFailure: failure})
	if decision.Outcome() == BranchError || decision.Outcome() == BranchUnknown {
		return false // Repository committed the evidence and failed Run atomically.
	}
	if !service.executionOpen() {
		service.interruptBranchRun(ctx, run.ID, step.ID, service.executionStopReason())
		return false
	}
	children, selectionErr := selectedBranchChildren(step, decision)
	if selectionErr != nil {
		service.interruptBranchRun(ctx, run.ID, step.ID, FailureExecutorFault)
		return false
	}
	return service.executeSequence(ctx, run, children, values)
}

// evaluateReachedBranch reads only a reached construct's immediate references.
// Invalid prepared shapes return no decision; operational errors retain evidence.
func (service *Service) evaluateReachedBranch(
	ctx context.Context,
	run Run,
	step Step,
	values *runValues,
) (BranchDecision, error) {
	values.evaluationContext, values.stopContext = ctx, service.executionStop
	roots, err := branchRoots(step)
	if err != nil {
		return BranchDecision{}, err
	}
	ids, err := requiredPreparedConditionEntityIDs(roots...)
	if err != nil {
		return BranchDecision{}, err
	}
	readAt := service.dependencies.Now().UTC()
	snapshot := devices.EntityStateSnapshot{}
	if len(ids) > 0 {
		readContext, cancel := context.WithTimeout(ctx, automationPersistenceTimeout)
		snapshot, err = service.devices.GetEntityStateSnapshot(readContext, ids)
		cancel()
	}
	if err != nil {
		code := "branch_state_read_failed"
		if errors.Is(err, devices.ErrEntityStateSnapshotCorrupt) {
			code = branchFailureStateCorrupt
		}
		return branchErrorDecision(step.Body, BranchDecision{StepID: step.ID, EvaluatedAt: readAt}, nil, code, err)
	}
	return evaluateBranch(step, roots, ids, run.MatchedTriggerIDs, snapshot, service.dependencies.Now().UTC(), values)
}

// interruptBranchRun never attributes a control-flow fault to a command attempt.
func (service *Service) interruptBranchRun(ctx context.Context, runID RunID, stepID StepID, code string) {
	if code == FailureExecutorFault {
		service.interruptRunExecutorFault(ctx, runID, stepID)
		return
	}
	service.completeRun(ctx, runID, InterruptedRun{FailureCode: code})
}

func selectedBranchChildren(step Step, decision BranchDecision) ([]Step, error) {
	switch body := step.Body.(type) {
	case IfStep:
		switch decision.Outcome() {
		case BranchThen:
			return body.Then, nil
		case BranchElse:
			return body.Else, nil
		case BranchNoMatch:
			return nil, nil // An omitted fallback executes no children.
		case BranchChosen, BranchDefault, BranchUnknown, BranchError:
			return nil, invalid("invalid If selection")
		}
	case ChooseStep:
		switch decision.Outcome() {
		case BranchDefault:
			return body.Default, nil
		case BranchChosen:
			selected, ok := decision.Body.(ChooseDecision)
			if !ok {
				return nil, invalid("invalid Choose decision body")
			}
			result, ok := selected.Result.(ChooseSelected)
			if !ok {
				return nil, invalid("invalid Choose selected result")
			}
			for _, branch := range body.Branches {
				if branch.ID == result.BranchID {
					return branch.Steps, nil
				}
			}
		case BranchNoMatch:
			return nil, nil // An omitted fallback executes no children.
		case BranchThen, BranchElse, BranchUnknown, BranchError:
			return nil, invalid("invalid Choose selection")
		}
	case CommandStep, DelayStep, NotificationStep, FunctionStep, SubAutomationStep, SetVariablesStep, ReadStateStep:
		return nil, invalid("Step is not a branch")
	default:
		return nil, invalid("unsupported Step body")
	}
	return nil, invalid("invalid branch selection")
}
