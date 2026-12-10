package automations

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// FactMaximumAge is the fixed freshness limit measured from emitted_at.
// Older matching Facts record stale_fact Skips instead of starting Runs.
const FactMaximumAge = 30 * time.Second

// ReceiveDeviceFact admits one Device Fact against current enabled definitions.
// Run workers start only after the admission transaction commits.
func (service *Service) ReceiveDeviceFact(
	ctx context.Context,
	fact DeviceFact,
) (AdmissionOutcome, error) {
	reservation, admitted := service.admission.TryAcquire()
	if !admitted {
		return AdmissionOutcome{}, ErrAdmissionUnavailable
	}
	defer reservation.Release()
	if err := ValidateDeviceFact(fact); err != nil {
		return AdmissionOutcome{}, err
	}
	result, err := service.admitAutomaticFact(ctx, fact)
	if err != nil {
		reservation.Release()
		service.logConditionStateCorrupt(ctx, err)
		return AdmissionOutcome{}, err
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
	return result.Outcome, nil
}

// admitAutomaticFact reads the State and Baselines enabled matching definitions
// need before opening the admission transaction, then retries within the
// admission deadline when the transaction needs a Baseline it did not see.
func (service *Service) admitAutomaticFact(
	ctx context.Context,
	fact DeviceFact,
) (AdmissionResult, error) {
	admissionContext, cancel := context.WithTimeout(ctx, AdmissionTimeout)
	defer cancel()
	definitions, err := service.repository.ListEnabledAutomations(admissionContext)
	if err != nil {
		return AdmissionResult{}, err
	}
	required, err := requiredMatchingConditionEntityIDs(fact, definitions)
	if err != nil {
		return AdmissionResult{}, err
	}
	snapshot := emptyEntityStateSnapshot()
	if len(required) > 0 {
		snapshot, err = service.readConditionStateSnapshot(admissionContext, required)
		if err != nil {
			return AdmissionResult{}, err
		}
	}
	baselineKeys, err := service.requiredFactBaselineKeys(fact, definitions)
	if err != nil {
		return AdmissionResult{}, err
	}
	for {
		baselines, baselineErr := service.readBaselines(admissionContext, baselineKeys)
		if baselineErr != nil {
			return AdmissionResult{}, baselineErr
		}
		result, admitErr := service.repository.AdmitDeviceFact(
			admissionContext,
			fact,
			snapshot,
			baselines,
			service.dependencies.Now(),
			service.heldStateStartupAt,
		)
		if !errors.Is(admitErr, ErrBaselineRequired) {
			return result, admitErr
		}
		missing, ok := errors.AsType[*BaselineRequiredError](admitErr)
		if !ok {
			return AdmissionResult{}, admitErr
		}
		baselineKeys = appendMissingBaselineKeys(baselineKeys, missing.Keys)
		if err = admissionContext.Err(); err != nil {
			return AdmissionResult{}, err
		}
	}
}

// requiredFactBaselineKeys returns the Baseline keys every enabled Baseline
// Trigger on one Observation's Entity needs at its emitted hour.
func (service *Service) requiredFactBaselineKeys(
	fact DeviceFact,
	definitions []Record,
) ([]BaselineKey, error) {
	observation, ok := fact.(ObservationFact)
	if !ok {
		return nil, nil
	}
	var keys []BaselineKey
	for _, record := range definitions {
		for _, trigger := range record.Definition.Triggers {
			body, isBaseline := trigger.Body.(HeldBaselineTrigger)
			if !isBaseline || body.EntityID != observation.EntityID {
				continue
			}
			key, keyErr := service.baselineKey(body, observation.EmittedAt)
			if keyErr != nil {
				return nil, keyErr
			}
			keys = appendMissingBaselineKeys(keys, []BaselineKey{key})
		}
	}
	return keys, nil
}

// baselineKey resolves the household-local hour Baseline one Trigger needs at at.
func (service *Service) baselineKey(trigger HeldBaselineTrigger, at time.Time) (BaselineKey, error) {
	if service.dependencies.HouseholdLocation == nil {
		return BaselineKey{}, errors.New("household location is required to evaluate a Baseline Trigger")
	}
	return BaselineKey{
		EntityID: trigger.EntityID, Pointer: trigger.Pointer,
		HourStart: BaselineHourStart(at, service.dependencies.HouseholdLocation),
	}, nil
}

// appendMissingBaselineKeys adds keys in order without duplicating an existing one.
func appendMissingBaselineKeys(existing, missing []BaselineKey) []BaselineKey {
	seen := make(map[BaselineKey]struct{}, len(existing))
	for _, key := range existing {
		seen[key] = struct{}{}
	}
	for _, key := range missing {
		if _, present := seen[key]; present {
			continue
		}
		seen[key] = struct{}{}
		existing = append(existing, key)
	}
	return existing
}

// requiredMatchingConditionEntityIDs returns the sorted, deduplicated Entity
// union every enabled definition matching fact requires for its Conditions.
func requiredMatchingConditionEntityIDs(
	fact DeviceFact,
	definitions []Record,
) ([]devices.EntityID, error) {
	required := make(map[devices.EntityID]struct{})
	for _, record := range definitions {
		conditions := record.Definition.Conditions
		if conditions == nil {
			continue
		}
		matched, err := MatchTriggers(fact, record.Definition)
		if err != nil {
			return nil, err
		}
		if len(matched) == 0 {
			continue
		}
		entityIDs, err := RequiredConditionEntityIDs(*conditions)
		if err != nil {
			return nil, err
		}
		for _, entityID := range entityIDs {
			required[entityID] = struct{}{}
		}
	}
	ids := make([]devices.EntityID, 0, len(required))
	for entityID := range required {
		ids = append(ids, entityID)
	}
	slices.Sort(ids)
	return ids, nil
}
