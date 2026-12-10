package sqlite

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// updateObservationHoldFacts advances Observation receive-order cursors and
// updates matching State and Baseline holds in the Fact transaction.
func (repo *AutomationRepository) updateObservationHoldFacts(
	ctx context.Context,
	queries *dbsqlc.Queries,
	record automations.Record,
	fact *automations.ObservationFact,
	baselines automations.Baselines,
	admittedAt time.Time,
	startupAt time.Time,
) error {
	if fact == nil {
		return nil
	}
	triggers := observationHoldTriggersForEntity(record.Definition.Triggers, fact.EntityID)
	if len(triggers) == 0 {
		return nil
	}
	observation := dbsqlc.GetHeldStateObservationReceiveOrderParams{
		ObservationID: string(fact.ObservationID),
	}
	receiveOrder, err := queries.GetHeldStateObservationReceiveOrder(ctx, observation)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// Observation history may be pruned before a delayed Fact is delivered.
			// Without its receive order it cannot safely advance a hold cursor;
			// leave immediate Fact admission independent of history retention.
			return nil
		}
		return err
	}
	for _, trigger := range triggers {
		if updateErr := repo.updateObservationHoldFact(
			ctx, queries, record, trigger, fact, baselines, admittedAt, startupAt, receiveOrder,
		); updateErr != nil {
			return updateErr
		}
	}
	return nil
}

// holdTrigger is the kind-erased view of one Trigger backed by automation_holds.
type holdTrigger struct {
	id           automations.TriggerID
	state        *automations.HeldStateTrigger
	baseline     *automations.HeldBaselineTrigger
	availability *automations.HeldAvailabilityTrigger
}

func (trigger holdTrigger) entityID() devices.EntityID {
	if trigger.state != nil {
		return trigger.state.EntityID
	}
	if trigger.baseline != nil {
		return trigger.baseline.EntityID
	}
	if trigger.availability != nil {
		return trigger.availability.EntityID
	}
	return ""
}

func (trigger holdTrigger) forSeconds() int64 {
	if trigger.state != nil {
		return trigger.state.ForSeconds
	}
	if trigger.baseline != nil {
		return trigger.baseline.ForSeconds
	}
	if trigger.availability != nil {
		return trigger.availability.ForSeconds
	}
	return 0
}

// observationHoldTriggersForEntity selects only holds driven by an Observation.
func observationHoldTriggersForEntity(
	triggers []automations.Trigger,
	entityID devices.EntityID,
) []holdTrigger {
	matching := make([]holdTrigger, 0, len(triggers))
	for _, trigger := range triggers {
		switch body := trigger.Body.(type) {
		case automations.HeldStateTrigger:
			if body.EntityID == entityID {
				matching = append(matching, holdTrigger{id: trigger.ID, state: &body})
			}
		case automations.HeldBaselineTrigger:
			if body.EntityID == entityID {
				matching = append(matching, holdTrigger{id: trigger.ID, baseline: &body})
			}
		case automations.HeldAvailabilityTrigger, automations.ObservationTrigger,
			automations.EntityEventTrigger, automations.CronTrigger:
		default:
			panic("invalid normalized Trigger body")
		}
	}
	return matching
}

// availabilityHoldTriggersForEntity selects only holds driven by availability.
func availabilityHoldTriggersForEntity(
	triggers []automations.Trigger,
	entityID devices.EntityID,
) []holdTrigger {
	matching := make([]holdTrigger, 0, len(triggers))
	for _, trigger := range triggers {
		switch body := trigger.Body.(type) {
		case automations.HeldAvailabilityTrigger:
			if body.EntityID == entityID {
				matching = append(matching, holdTrigger{id: trigger.ID, availability: &body})
			}
		case automations.HeldStateTrigger, automations.HeldBaselineTrigger,
			automations.ObservationTrigger, automations.EntityEventTrigger, automations.CronTrigger:
		default:
			panic("invalid normalized Trigger body")
		}
	}
	return matching
}

func holdTriggerFromDefinition(definition automations.Definition, id automations.TriggerID) (holdTrigger, bool) {
	for _, trigger := range definition.Triggers {
		if trigger.ID != id {
			continue
		}
		switch body := trigger.Body.(type) {
		case automations.HeldStateTrigger:
			return holdTrigger{id: trigger.ID, state: &body}, true
		case automations.HeldBaselineTrigger:
			return holdTrigger{id: trigger.ID, baseline: &body}, true
		case automations.HeldAvailabilityTrigger:
			return holdTrigger{id: trigger.ID, availability: &body}, true
		case automations.ObservationTrigger, automations.EntityEventTrigger, automations.CronTrigger:
			return holdTrigger{}, false
		default:
			panic("invalid normalized Trigger body")
		}
	}
	return holdTrigger{}, false
}

func (repo *AutomationRepository) updateObservationHoldFact(
	ctx context.Context,
	queries *dbsqlc.Queries,
	record automations.Record,
	trigger holdTrigger,
	fact *automations.ObservationFact,
	baselines automations.Baselines,
	admittedAt time.Time,
	startupAt time.Time,
	receiveOrder int64,
) error {
	matched, err := repo.matchHeldTrigger(trigger, fact.Value, baselines, fact.EmittedAt)
	if err != nil {
		return err
	}
	eligible := holdFactEligible(record, matched, fact.EmittedAt, admittedAt, startupAt)
	return repo.recordHeldFactOutcome(
		ctx, queries, record, trigger, matched, eligible, fact.EmittedAt, receiveOrder,
	)
}

// updateHeldAvailabilityFacts advances hold cursors from one Availability Fact
// and applies its status to every held_availability Trigger on the same Entity.
func (repo *AutomationRepository) updateHeldAvailabilityFacts(
	ctx context.Context,
	queries *dbsqlc.Queries,
	record automations.Record,
	fact *automations.AvailabilityFact,
	admittedAt time.Time,
	startupAt time.Time,
) error {
	if fact == nil {
		return nil
	}
	for _, trigger := range availabilityHoldTriggersForEntity(
		record.Definition.Triggers, fact.EntityID,
	) {
		matched := automations.MatchHeldAvailability(*trigger.availability, fact.Status)
		eligible := holdFactEligible(record, matched, fact.EmittedAt, admittedAt, startupAt)
		if err := repo.recordHeldFactOutcome(
			ctx, queries, record, trigger, matched, eligible, fact.EmittedAt, fact.ReceiveOrder,
		); err != nil {
			return err
		}
	}
	return nil
}

// holdFactEligible applies the shared freshness, definition-update and startup
// boundary to one matched hold Fact.
func holdFactEligible(
	record automations.Record,
	matched bool,
	emittedAt time.Time,
	admittedAt time.Time,
	startupAt time.Time,
) bool {
	return matched && admittedAt.Sub(emittedAt) <= automations.FactMaximumAge &&
		emittedAt.After(record.UpdatedAt) && emittedAt.After(startupAt)
}

// recordHeldFactOutcome applies one hold decision in the Fact transaction.
func (repo *AutomationRepository) recordHeldFactOutcome(
	ctx context.Context,
	queries *dbsqlc.Queries,
	record automations.Record,
	trigger holdTrigger,
	matched bool,
	eligible bool,
	startedAt time.Time,
	receiveOrder int64,
) error {
	if !matched {
		return queries.CancelHeldStateFact(ctx, dbsqlc.CancelHeldStateFactParams{
			AutomationID: string(record.ID), Revision: record.Revision,
			TriggerID: string(trigger.id), LastReceiveOrder: receiveOrder,
		})
	}
	if !eligible {
		return queries.AdvanceStaleHeldStateFact(ctx, dbsqlc.AdvanceStaleHeldStateFactParams{
			AutomationID: string(record.ID), Revision: record.Revision,
			TriggerID: string(trigger.id), LastReceiveOrder: receiveOrder,
		})
	}
	duration, err := automations.HeldStateDuration(trigger.forSeconds())
	if err != nil {
		return err
	}
	return queries.StartHeldStateFact(ctx, dbsqlc.StartHeldStateFactParams{
		AutomationID: string(record.ID), Revision: record.Revision,
		TriggerID: string(trigger.id), LastReceiveOrder: receiveOrder,
		StartedAt: sql.NullString{String: encodeAutomationTimestamp(startedAt), Valid: true},
		DueAt:     sql.NullString{String: encodeAutomationTimestamp(startedAt.Add(duration)), Valid: true},
	})
}

// matchHeldTrigger evaluates one hold predicate at at. A Baseline Trigger reads
// its prepared Baseline for at's household-local hour; absence is an error, not a
// non-match, so admission can retry after the Service prepares it.
func (repo *AutomationRepository) matchHeldTrigger(
	trigger holdTrigger,
	value devices.Value,
	baselines automations.Baselines,
	at time.Time,
) (bool, error) {
	switch {
	case trigger.state != nil:
		return automations.MatchHeldState(*trigger.state, value)
	case trigger.baseline != nil:
		evidence, _, err := repo.preparedBaseline(*trigger.baseline, at, baselines)
		if err != nil {
			return false, err
		}
		match, err := automations.MatchHeldBaseline(*trigger.baseline, value, evidence.Baseline, evidence.Exists)
		return match.Matched, err
	default:
		return false, errors.New("automation Observation hold Trigger has no supported kind")
	}
}

func (repo *AutomationRepository) baselineKey(
	trigger automations.HeldBaselineTrigger,
	at time.Time,
) (automations.BaselineKey, error) {
	if repo.householdLocation == nil {
		return automations.BaselineKey{},
			errors.New("automation household location is required to evaluate a Baseline Trigger")
	}
	return automations.BaselineKey{
		EntityID: trigger.EntityID, Pointer: trigger.Pointer,
		HourStart: automations.BaselineHourStart(at, repo.householdLocation),
	}, nil
}

func (repo *AutomationRepository) preparedBaseline(
	trigger automations.HeldBaselineTrigger,
	at time.Time,
	baselines automations.Baselines,
) (automations.BaselineEvidence, automations.BaselineKey, error) {
	key, err := repo.baselineKey(trigger, at)
	if err != nil {
		return automations.BaselineEvidence{}, automations.BaselineKey{}, err
	}
	evidence, prepared := baselines[key]
	if !prepared {
		return automations.BaselineEvidence{}, key, &automations.BaselineRequiredError{
			Keys: []automations.BaselineKey{key},
		}
	}
	return evidence, key, nil
}

// requireFactBaselines collects every Baseline every enabled Baseline Trigger on
// this Observation's Entity needs, so admission can retry with one complete read.
func (repo *AutomationRepository) requireFactBaselines(
	rows []dbsqlc.AutomationDefinition,
	fact automations.ObservationFact,
	baselines automations.Baselines,
) error {
	missing := make(map[automations.BaselineKey]struct{})
	for _, row := range rows {
		record, err := automationRecordFromRow(row)
		if err != nil {
			return err
		}
		for _, trigger := range record.Definition.Triggers {
			body, ok := trigger.Body.(automations.HeldBaselineTrigger)
			if !ok || body.EntityID != fact.EntityID {
				continue
			}
			key, keyErr := repo.baselineKey(body, fact.EmittedAt)
			if keyErr != nil {
				return keyErr
			}
			if _, prepared := baselines[key]; prepared {
				continue
			}
			missing[key] = struct{}{}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return &automations.BaselineRequiredError{Keys: orderBaselineKeys(missing)}
}

// ListDueHeldStates returns up to limit pending holds ordered by deadline and identity.
func (repo *AutomationRepository) ListDueHeldStates(
	ctx context.Context,
	at time.Time,
	limit int,
) ([]automations.HeldStateCandidate, error) {
	if limit < 1 {
		return nil, fmt.Errorf("%w: positive limit is required", automations.ErrInvalidAutomation)
	}
	if at.IsZero() {
		return nil, errors.New("automation held-state due time is required")
	}
	rows, err := repo.queries.ListDueHeldStateCandidates(ctx, dbsqlc.ListDueHeldStateCandidatesParams{
		DueAt: sql.NullString{String: encodeAutomationTimestamp(at), Valid: true}, Limit: int64(limit),
	})
	if err != nil {
		return nil, err
	}
	candidates := make([]automations.HeldStateCandidate, 0, limit)
	for _, row := range rows {
		var candidate automations.HeldStateCandidate
		candidate.AutomationID = automations.AutomationID(row.AutomationID)
		candidate.Revision = row.Revision
		candidate.TriggerID = automations.TriggerID(row.TriggerID)
		candidate.DueAt, err = decodeAutomationTimestamp(row.DueAt.String)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, candidate)
	}
	return candidates, nil
}

// AdmitDueHeldStates rechecks due holds, definitions, current State or Baseline,
// and busy/Condition outcomes atomically.
func (repo *AutomationRepository) AdmitDueHeldStates(
	ctx context.Context,
	snapshot devices.EntityStateSnapshot,
	baselines automations.Baselines,
	dueCutoff time.Time,
	evaluatedAt time.Time,
	limit int,
) (automations.AdmissionResult, int, error) {
	if limit < 1 {
		return automations.AdmissionResult{}, 0, fmt.Errorf(
			"%w: positive limit is required", automations.ErrInvalidAutomation,
		)
	}
	if dueCutoff.IsZero() || evaluatedAt.IsZero() {
		return automations.AdmissionResult{}, 0, errors.New(
			"automation held-state due and evaluation times are required",
		)
	}
	var result automations.AdmissionResult
	processed := 0
	missing := make(map[automations.BaselineKey]struct{})
	err := repo.transaction(ctx, func(queries *dbsqlc.Queries) error {
		holds, queryErr := queries.ListDueHeldStateRows(ctx, dbsqlc.ListDueHeldStateRowsParams{
			DueAt: sql.NullString{String: encodeAutomationTimestamp(dueCutoff), Valid: true}, Limit: int64(limit),
		})
		if queryErr != nil {
			return queryErr
		}
		for _, hold := range holds {
			processed++
			if err := repo.admitDueHeldState(
				ctx,
				queries,
				hold,
				snapshot,
				baselines,
				missing,
				dueCutoff,
				evaluatedAt,
				&result,
			); err != nil {
				return err
			}
		}
		if len(missing) > 0 {
			return &automations.BaselineRequiredError{Keys: orderBaselineKeys(missing)}
		}
		return nil
	})
	if err != nil {
		return automations.AdmissionResult{}, 0, err
	}
	return result, processed, nil
}

func (repo *AutomationRepository) admitDueHeldState(
	ctx context.Context,
	queries *dbsqlc.Queries,
	hold dbsqlc.AutomationHold,
	snapshot devices.EntityStateSnapshot,
	baselines automations.Baselines,
	missing map[automations.BaselineKey]struct{},
	dueCutoff time.Time,
	evaluatedAt time.Time,
	result *automations.AdmissionResult,
) error {
	row, err := queries.GetAutomation(ctx, dbsqlc.GetAutomationParams{ID: hold.AutomationID})
	if errors.Is(err, sql.ErrNoRows) {
		return deleteHeldState(ctx, queries, hold)
	}
	if err != nil {
		return err
	}
	record, err := automationRecordFromRow(row)
	if err != nil {
		return err
	}
	triggerID := automations.TriggerID(hold.TriggerID)
	trigger, found := holdTriggerFromDefinition(record.Definition, triggerID)
	if record.Revision != hold.Revision || !record.Definition.Enabled || !found {
		return deleteHeldState(ctx, queries, hold)
	}
	evidence, err := repo.dueHeldCause(
		ctx, queries, trigger, hold, baselines, evaluatedAt, missing,
	)
	if err != nil {
		return err
	}
	if !evidence.prepared {
		return nil
	}
	if !evidence.matched {
		if evidence.cursor < 0 {
			return cancelHeldState(ctx, queries, hold, nil)
		}
		return cancelHeldState(ctx, queries, hold, &evidence.cursor)
	}
	cause := evidence.cause
	running, err := queries.CountRunningRuns(ctx, dbsqlc.CountRunningRunsParams{AutomationID: hold.AutomationID})
	if err != nil {
		return err
	}
	decision, reason, err := automaticConditionDecision(record.Definition.Conditions, running, snapshot, evaluatedAt)
	if err != nil {
		return err
	}
	if err = repo.persistDueHeldStateOutcome(
		ctx, queries, record, triggerID, cause, decision, reason, evaluatedAt, result,
	); err != nil {
		return err
	}
	result.Outcome.MatchedAutomations++
	return queries.ConsumeDueHeldState(ctx, dbsqlc.ConsumeDueHeldStateParams{
		MAX: evidence.cursor, AutomationID: hold.AutomationID,
		TriggerID: hold.TriggerID, Revision: hold.Revision,
		DueAt: sql.NullString{String: encodeAutomationTimestamp(dueCutoff), Valid: true},
	})
}

// dueHeldCause evaluates one due hold against current evidence. The cursor is
// the receive order a cancel or consume advances; -1 means no stronger evidence
// exists. An unprepared Baseline key reports prepared false so the transaction can
// roll back and the Service can retry.
type dueHeldEvidence struct {
	cause    automations.AdmissionCause
	matched  bool
	prepared bool
	cursor   int64
}

func (repo *AutomationRepository) dueHeldCause(
	ctx context.Context,
	queries *dbsqlc.Queries,
	trigger holdTrigger,
	hold dbsqlc.AutomationHold,
	baselines automations.Baselines,
	evaluatedAt time.Time,
	missing map[automations.BaselineKey]struct{},
) (dueHeldEvidence, error) {
	window, err := heldStateEvidenceFromHoldRow(hold)
	if err != nil {
		return dueHeldEvidence{}, err
	}
	if trigger.availability != nil {
		return repo.dueHeldAvailabilityCause(ctx, queries, trigger, hold, window)
	}
	state, err := queries.GetHeldStateEntityState(ctx, dbsqlc.GetHeldStateEntityStateParams{
		EntityID: string(trigger.entityID()),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return dueHeldEvidence{prepared: true, cursor: -1}, nil
	}
	if err != nil {
		return dueHeldEvidence{}, err
	}
	value := devices.Value(state.ValueJson)
	switch {
	case trigger.state != nil:
		matched, matchErr := automations.MatchHeldState(*trigger.state, value)
		if matchErr != nil {
			return dueHeldEvidence{}, matchErr
		}
		return dueHeldEvidence{
			cause: automations.HeldStateCause{Evidence: window}, matched: matched,
			prepared: true, cursor: state.ReceiveOrder,
		}, nil
	case trigger.baseline != nil:
		evidence, key, baselineErr := repo.preparedBaseline(*trigger.baseline, evaluatedAt, baselines)
		if baselineErr != nil {
			if errors.Is(baselineErr, automations.ErrBaselineRequired) {
				missing[key] = struct{}{}
				return dueHeldEvidence{}, nil
			}
			return dueHeldEvidence{}, baselineErr
		}
		match, matchErr := automations.MatchHeldBaseline(
			*trigger.baseline, value, evidence.Baseline, evidence.Exists,
		)
		if matchErr != nil {
			return dueHeldEvidence{prepared: true, cursor: state.ReceiveOrder}, matchErr
		}
		if !match.Matched {
			return dueHeldEvidence{prepared: true, cursor: state.ReceiveOrder}, nil
		}
		return dueHeldEvidence{
			cause: automations.HeldBaselineCause{Evidence: automations.HeldBaselineEvidence{
				TriggerID: window.TriggerID, StartedAt: window.StartedAt, DueAt: window.DueAt,
				Value: match.Reading, Threshold: match.Threshold, Baseline: evidence.Baseline,
			}},
			matched: true, prepared: true, cursor: state.ReceiveOrder,
		}, nil
	default:
		return dueHeldEvidence{}, errors.New("automation hold Trigger has no supported kind")
	}
}

func (repo *AutomationRepository) dueHeldAvailabilityCause(
	ctx context.Context,
	queries *dbsqlc.Queries,
	trigger holdTrigger,
	hold dbsqlc.AutomationHold,
	window automations.HeldStateEvidence,
) (dueHeldEvidence, error) {
	row, err := queries.GetHeldAvailabilityEffective(
		ctx, dbsqlc.GetHeldAvailabilityEffectiveParams{EntityID: string(trigger.entityID())},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return dueHeldEvidence{prepared: true, cursor: hold.LastReceiveOrder}, nil
	}
	if err != nil {
		return dueHeldEvidence{}, err
	}
	status := devices.EntityAvailabilityStatus(row.Status)
	if !automations.MatchHeldAvailability(*trigger.availability, status) {
		return dueHeldEvidence{prepared: true, cursor: hold.LastReceiveOrder}, nil
	}
	return dueHeldEvidence{
		cause: automations.HeldAvailabilityCause{Evidence: automations.HeldAvailabilityEvidence{
			TriggerID: window.TriggerID, StartedAt: window.StartedAt, DueAt: window.DueAt,
			Status: status, ReasonCode: row.ReasonCode,
		}},
		matched: true, prepared: true, cursor: hold.LastReceiveOrder,
	}, nil
}

func (repo *AutomationRepository) persistDueHeldStateOutcome(
	ctx context.Context,
	queries *dbsqlc.Queries,
	record automations.Record,
	triggerID automations.TriggerID,
	cause automations.AdmissionCause,
	decision automations.ConditionDecision,
	reason automations.SkipReason,
	at time.Time,
	result *automations.AdmissionResult,
) error {
	if reason != "" {
		skipID, idErr := repo.newSkipID()
		if idErr != nil {
			return fmt.Errorf("allocate automation skip ID: %w", idErr)
		}
		triggers, snapshotErr := automations.MatchedTriggerSnapshots(
			record.Definition, []automations.TriggerID{triggerID},
		)
		if snapshotErr != nil {
			return snapshotErr
		}
		skip := automations.Skip{
			ID: skipID, AutomationID: record.ID, AutomationName: record.Definition.Name,
			Revision: record.Revision, Cause: cause,
			MatchedTriggers: triggers, Reason: reason, ConditionDecision: decision, SkippedAt: at.UTC(),
		}
		if err := repo.persistHistorySkip(ctx, queries, skip); err != nil {
			return err
		}
		result.Skips = append(result.Skips, automations.AdmissionSkip{
			SkipID: skipID, AutomationID: record.ID, Revision: record.Revision,
			Cause: cause, Reason: reason,
		})
		result.Outcome.RecordedSkips++
		return nil
	}
	runID, err := repo.newRunID()
	if err != nil {
		return fmt.Errorf("allocate automation run ID: %w", err)
	}
	run := automations.NewRunSnapshot(record, runID, cause,
		[]automations.TriggerID{triggerID}, decision, at)
	if err = repo.persistRun(ctx, queries, run); err != nil {
		return err
	}
	result.StartedRuns = append(result.StartedRuns, run)
	result.Outcome.StartedRuns++
	return nil
}

func cancelHeldState(
	ctx context.Context,
	queries *dbsqlc.Queries,
	hold dbsqlc.AutomationHold,
	receiveOrder *int64,
) error {
	if receiveOrder == nil {
		return queries.CancelHeldStateWithoutState(ctx, dbsqlc.CancelHeldStateWithoutStateParams{
			AutomationID: hold.AutomationID, TriggerID: hold.TriggerID,
		})
	}
	return queries.CancelHeldStateWithReceiveOrder(ctx, dbsqlc.CancelHeldStateWithReceiveOrderParams{
		MAX: *receiveOrder, AutomationID: hold.AutomationID, TriggerID: hold.TriggerID,
	})
}

func deleteHeldState(ctx context.Context, queries *dbsqlc.Queries, hold dbsqlc.AutomationHold) error {
	return queries.DeleteHeldState(ctx, dbsqlc.DeleteHeldStateParams{
		AutomationID: hold.AutomationID, TriggerID: hold.TriggerID,
	})
}

// orderBaselineKeys returns a deterministic order for retry diagnostics.
func orderBaselineKeys(keys map[automations.BaselineKey]struct{}) []automations.BaselineKey {
	ordered := make([]automations.BaselineKey, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	slices.SortFunc(ordered, func(left, right automations.BaselineKey) int {
		return cmp.Or(
			cmp.Compare(left.EntityID, right.EntityID),
			cmp.Compare(left.Pointer, right.Pointer),
			left.HourStart.Compare(right.HourStart),
		)
	})
	return ordered
}

// DropMissedHeldStates returns pending holds due at or before startupAt to idle while
// preserving cursor watermarks and consumed holds. Holds due later stay pending.
func (repo *AutomationRepository) DropMissedHeldStates(
	ctx context.Context,
	startupAt time.Time,
) (int64, error) {
	if startupAt.IsZero() {
		return 0, errors.New("automation hold startup time is required")
	}
	return repo.queries.DropMissedHeldStates(ctx, dbsqlc.DropMissedHeldStatesParams{
		DueAt: sql.NullString{String: encodeAutomationTimestamp(startupAt), Valid: true},
	})
}
