package automations

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// ProcessDueHeldStates commits due held-state Runs or Skips and starts committed Run workers.
func (service *Service) ProcessDueHeldStates(ctx context.Context, at time.Time, limit int) (int, error) {
	reservation, admitted := service.admission.TryAcquire()
	if !admitted {
		return 0, ErrAdmissionUnavailable
	}
	defer reservation.Release()
	if service.devices == nil || !service.devices.CommandAdmissionOpen() {
		return 0, ErrAdmissionUnavailable
	}

	deadline := time.Now().Add(AdmissionTimeout)
	result, processed, err := service.processDueHeldStateBatch(ctx, at, limit, deadline)
	if err != nil {
		return 0, err
	}
	workerContext := context.WithoutCancel(ctx)
	for _, run := range result.StartedRuns {
		reservation.Go(func() { service.executeRun(workerContext, run) })
	}
	reservation.Release()
	for _, run := range result.StartedRuns {
		service.logRunStarted(ctx, run)
	}
	for _, skip := range result.Skips {
		service.logSkipped(ctx, skip)
	}
	return processed, nil
}

func (service *Service) processDueHeldStateBatch(
	ctx context.Context,
	at time.Time,
	limit int,
	deadline time.Time,
) (AdmissionResult, int, error) {
	for {
		result, processed, retry, err := service.attemptDueHeldStateBatch(ctx, at, limit, deadline)
		if err != nil {
			return AdmissionResult{}, 0, err
		}
		if !retry {
			return result, processed, nil
		}
		if time.Now().After(deadline) {
			return AdmissionResult{}, 0, context.DeadlineExceeded
		}
	}
}

// attemptDueHeldStateBatch prepares one admission attempt and reports retry when
// a definition edit requires fresh State or Baseline evidence.
func (service *Service) attemptDueHeldStateBatch(
	ctx context.Context,
	at time.Time,
	limit int,
	deadline time.Time,
) (AdmissionResult, int, bool, error) {
	admissionContext, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	candidates, err := service.repository.ListDueHeldStates(admissionContext, at, limit)
	if err != nil {
		return AdmissionResult{}, 0, false, err
	}
	required, baselineTriggers, err := service.dueAdmissionRequirements(admissionContext, candidates)
	if err != nil {
		return AdmissionResult{}, 0, false, err
	}
	snapshot := emptyEntityStateSnapshot()
	if len(required) > 0 {
		snapshot, err = service.readConditionStateSnapshot(admissionContext, required)
		if err != nil {
			return AdmissionResult{}, 0, false, err
		}
	}
	// The evaluation instant follows the State snapshot, so an expired hold is
	// judged against the same observation the Conditions saw.
	evaluatedAt := service.dependencies.Now()
	baselineKeys, err := service.baselineKeysFor(baselineTriggers, evaluatedAt)
	if err != nil {
		return AdmissionResult{}, 0, false, err
	}
	baselines, err := service.readBaselines(admissionContext, baselineKeys)
	if err != nil {
		return AdmissionResult{}, 0, false, err
	}
	result, processed, err := service.repository.AdmitDueHeldStates(
		admissionContext, snapshot, baselines, at, evaluatedAt, limit,
	)
	if errors.Is(err, ErrConditionSnapshotRequired) || errors.Is(err, ErrBaselineRequired) {
		return AdmissionResult{}, 0, true, nil
	}
	if err != nil {
		return AdmissionResult{}, 0, false, err
	}
	return result, processed, false, nil
}

// dueAdmissionRequirements reads the Entity State and Baseline Triggers every
// current due hold's Conditions and Trigger need.
func (service *Service) dueAdmissionRequirements(
	ctx context.Context,
	candidates []HeldStateCandidate,
) ([]devices.EntityID, []HeldBaselineTrigger, error) {
	ids := make(map[devices.EntityID]struct{})
	var baselineTriggers []HeldBaselineTrigger
	for _, candidate := range candidates {
		record, err := service.repository.GetAutomation(ctx, candidate.AutomationID)
		if err != nil {
			if errors.Is(err, ErrAutomationNotFound) {
				continue
			}
			return nil, nil, err
		}
		if record.Revision != candidate.Revision {
			continue
		}
		if err = collectDueConditions(record, ids); err != nil {
			return nil, nil, err
		}
		baselineTriggers = appendDefinedBaselineTrigger(baselineTriggers, record, candidate.TriggerID)
	}
	result := make([]devices.EntityID, 0, len(ids))
	for id := range ids {
		result = append(result, id)
	}
	slices.Sort(result)
	return result, baselineTriggers, nil
}

// collectDueConditions adds the Entity IDs the record's Conditions require to ids.
func collectDueConditions(record Record, ids map[devices.EntityID]struct{}) error {
	if record.Definition.Conditions == nil {
		return nil
	}
	conditionIDs, err := RequiredConditionEntityIDs(*record.Definition.Conditions)
	if err != nil {
		return err
	}
	for _, id := range conditionIDs {
		ids[id] = struct{}{}
	}
	return nil
}

// appendDefinedBaselineTrigger appends the defined Baseline Trigger matching the ID.
func appendDefinedBaselineTrigger(
	triggers []HeldBaselineTrigger,
	record Record,
	triggerID TriggerID,
) []HeldBaselineTrigger {
	for _, trigger := range record.Definition.Triggers {
		if trigger.ID != triggerID {
			continue
		}
		if body, ok := trigger.Body.(HeldBaselineTrigger); ok {
			return append(triggers, body)
		}
		return triggers
	}
	return triggers
}

// baselineKeysFor returns each Trigger's Baseline key at at, deduplicated.
func (service *Service) baselineKeysFor(
	triggers []HeldBaselineTrigger,
	at time.Time,
) ([]BaselineKey, error) {
	var keys []BaselineKey
	for _, trigger := range triggers {
		key, err := service.baselineKey(trigger, at)
		if err != nil {
			return nil, err
		}
		keys = appendMissingBaselineKeys(keys, []BaselineKey{key})
	}
	return keys, nil
}
