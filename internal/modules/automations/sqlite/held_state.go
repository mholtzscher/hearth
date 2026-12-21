package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// updateHeldStateFacts advances receive-order cursors and updates matching holds in the Fact transaction.
func (repo *AutomationRepository) updateHeldStateFacts(
	ctx context.Context,
	queries *dbsqlc.Queries,
	record automations.Record,
	fact *automations.ObservationFact,
	admittedAt time.Time,
	startupAt time.Time,
) error {
	if fact == nil {
		return nil
	}
	triggers := heldStateTriggersForEntity(record.Definition.Triggers, fact.EntityID)
	sequences, err := activeSequences(ctx, queries, record, fact.EntityID, admittedAt)
	if err != nil {
		return err
	}
	if len(triggers) == 0 && len(sequences) == 0 {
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
	for _, progress := range sequences {
		if err = progress.observe(ctx, queries, fact, receiveOrder, admittedAt, startupAt); err != nil {
			return err
		}
	}
	for _, trigger := range triggers {
		if updateErr := repo.updateHeldStateFact(
			ctx, queries, record, trigger.id, trigger.body, fact, admittedAt, startupAt, receiveOrder,
		); updateErr != nil {
			return updateErr
		}
	}
	return nil
}

type heldStateTrigger struct {
	id   automations.TriggerID
	body automations.HeldStateTrigger
}

func heldStateTriggersForEntity(triggers []automations.Trigger, entityID devices.EntityID) []heldStateTrigger {
	matching := make([]heldStateTrigger, 0, len(triggers))
	for _, trigger := range triggers {
		switch body := trigger.Body.(type) {
		case automations.HeldStateTrigger:
			if body.EntityID == entityID {
				matching = append(matching, heldStateTrigger{id: trigger.ID, body: body})
			}
		case automations.SequenceTrigger, automations.ObservationTrigger,
			automations.EntityEventTrigger, automations.CronTrigger:
		default:
			panic("invalid normalized Trigger body")
		}
	}
	return matching
}

func (repo *AutomationRepository) updateHeldStateFact(
	ctx context.Context,
	queries *dbsqlc.Queries,
	record automations.Record,
	triggerID automations.TriggerID,
	trigger automations.HeldStateTrigger,
	fact *automations.ObservationFact,
	admittedAt time.Time,
	startupAt time.Time,
	receiveOrder int64,
) error {
	matched, err := automations.MatchHeldState(trigger, fact.Value)
	if err != nil {
		return err
	}
	eligible := matched && admittedAt.Sub(fact.EmittedAt) <= automations.FactMaximumAge &&
		fact.EmittedAt.After(record.UpdatedAt) && fact.EmittedAt.After(startupAt)
	if !matched {
		return queries.CancelHeldStateFact(ctx, dbsqlc.CancelHeldStateFactParams{
			AutomationID: string(record.ID), Revision: record.Revision,
			TriggerID: string(triggerID), LastReceiveOrder: receiveOrder,
		})
	}
	if !eligible {
		return queries.AdvanceStaleHeldStateFact(ctx, dbsqlc.AdvanceStaleHeldStateFactParams{
			AutomationID: string(record.ID), Revision: record.Revision,
			TriggerID: string(triggerID), LastReceiveOrder: receiveOrder,
		})
	}
	duration, err := automations.HeldStateDuration(trigger.ForSeconds)
	if err != nil {
		return err
	}
	return queries.StartHeldStateFact(ctx, dbsqlc.StartHeldStateFactParams{
		AutomationID: string(record.ID), Revision: record.Revision,
		TriggerID: string(triggerID), LastReceiveOrder: receiveOrder,
		StartedAt: sql.NullString{String: encodeAutomationTimestamp(fact.EmittedAt), Valid: true},
		DueAt:     sql.NullString{String: encodeAutomationTimestamp(fact.EmittedAt.Add(duration)), Valid: true},
	})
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
	var candidates []automations.HeldStateCandidate
	err := repo.transaction(ctx, func(queries *dbsqlc.Queries, _ *runCollector) error {
		rows, err := queries.ListDueHeldStateCandidates(ctx, dbsqlc.ListDueHeldStateCandidatesParams{
			DueAt: sql.NullString{String: encodeAutomationTimestamp(at), Valid: true}, Limit: int64(limit),
		})
		if err != nil {
			return err
		}
		candidates = make([]automations.HeldStateCandidate, 0, len(rows))
		for _, row := range rows {
			var candidate automations.HeldStateCandidate
			candidate.Kind = automations.TriggerKind(row.Kind)
			candidate.FinalStage = true
			if candidate.Kind == automations.TriggerKindSequence {
				_, p, loadErr := dueSequence(ctx, queries, row)
				if loadErr != nil {
					return loadErr
				}
				candidate.FinalStage = !p.expired(at) && len(p.completed)+1 == len(p.body.Stages)
			}
			candidate.AutomationID = automations.AutomationID(row.AutomationID)
			candidate.Revision = row.Revision
			candidate.TriggerID = automations.TriggerID(row.TriggerID)
			candidate.DueAt, err = decodeAutomationTimestamp(row.DueAt.String)
			if err != nil {
				return err
			}
			candidates = append(candidates, candidate)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return candidates, nil
}

// AdmitDueHeldStates rechecks due holds, definitions, current State, and busy/Condition outcomes atomically.
func (repo *AutomationRepository) AdmitDueHeldStates(
	ctx context.Context,
	snapshot devices.EntityStateSnapshot,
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
	err := repo.transaction(ctx, func(queries *dbsqlc.Queries, _ *runCollector) error {
		holds, queryErr := queries.ListDueHeldStateCandidates(ctx, dbsqlc.ListDueHeldStateCandidatesParams{
			DueAt: sql.NullString{String: encodeAutomationTimestamp(dueCutoff), Valid: true}, Limit: int64(limit),
		})
		if queryErr != nil {
			return queryErr
		}
		for _, candidate := range holds {
			processed++
			if err := repo.processDueCandidate(
				ctx,
				queries,
				candidate,
				snapshot,
				dueCutoff,
				evaluatedAt,
				&result,
			); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return automations.AdmissionResult{}, 0, err
	}
	return result, processed, nil
}

func (repo *AutomationRepository) processDueCandidate(
	ctx context.Context, queries *dbsqlc.Queries, candidate dbsqlc.ListDueHeldStateCandidatesRow,
	snapshot devices.EntityStateSnapshot, cutoff, at time.Time, result *automations.AdmissionResult,
) error {
	if candidate.Kind == string(automations.TriggerKindSequence) {
		return repo.advanceSequence(ctx, queries, candidate, snapshot, at.UTC(), result)
	}
	hold, err := queries.GetHeldState(ctx, dbsqlc.GetHeldStateParams{
		AutomationID: candidate.AutomationID, Revision: candidate.Revision, TriggerID: candidate.TriggerID,
	})
	if err != nil {
		return err
	}
	return repo.admitDueHeldState(ctx, queries, hold, snapshot, cutoff, at, result)
}

func (repo *AutomationRepository) admitDueHeldState(
	ctx context.Context,
	queries *dbsqlc.Queries,
	hold dbsqlc.AutomationHold,
	snapshot devices.EntityStateSnapshot,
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
	var trigger *automations.Trigger
	for i := range record.Definition.Triggers {
		if record.Definition.Triggers[i].ID == triggerID {
			trigger = &record.Definition.Triggers[i]
			break
		}
	}
	if record.Revision != hold.Revision || !record.Definition.Enabled || trigger == nil ||
		trigger.Kind() != automations.TriggerKindHeldState {
		return deleteHeldState(ctx, queries, hold)
	}
	body, validBody := trigger.Body.(automations.HeldStateTrigger)
	if !validBody {
		return fmt.Errorf("%w: invalid retained held-state Trigger", automations.ErrInvalidAutomation)
	}
	state, err := queries.GetHeldStateEntityState(ctx, dbsqlc.GetHeldStateEntityStateParams{
		EntityID: string(body.EntityID),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return cancelHeldState(ctx, queries, hold, nil)
	}
	if err != nil {
		return err
	}
	matched, err := automations.MatchHeldState(body, devices.Value(state.ValueJson))
	if err != nil {
		return fmt.Errorf("decode current held-state Entity State: %w", err)
	}
	if !matched {
		return cancelHeldState(ctx, queries, hold, &state.ReceiveOrder)
	}
	evidence, err := heldStateEvidenceFromHoldRow(hold)
	if err != nil {
		return err
	}
	if err = repo.persistDueHeldStateOutcome(
		ctx, queries, record, triggerID, automations.HeldStateCause{Evidence: evidence}, snapshot, evaluatedAt, result,
	); err != nil {
		return err
	}
	return queries.ConsumeDueHeldState(ctx, dbsqlc.ConsumeDueHeldStateParams{
		MAX: state.ReceiveOrder, AutomationID: hold.AutomationID,
		TriggerID: hold.TriggerID, Revision: hold.Revision,
		DueAt: sql.NullString{String: encodeAutomationTimestamp(dueCutoff), Valid: true},
	})
}

func (repo *AutomationRepository) persistDueHeldStateOutcome(
	ctx context.Context,
	queries *dbsqlc.Queries,
	record automations.Record,
	triggerID automations.TriggerID,
	cause automations.AdmissionCause,
	snapshot devices.EntityStateSnapshot,
	at time.Time,
	result *automations.AdmissionResult,
) error {
	running, err := queries.CountRunningRuns(ctx, dbsqlc.CountRunningRunsParams{AutomationID: string(record.ID)})
	if err != nil {
		return err
	}
	decision, reason, err := automaticConditionDecision(record.Definition.Conditions, running, snapshot, at)
	if err != nil {
		return err
	}
	result.Outcome.MatchedAutomations++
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
		if err = repo.persistHistorySkip(ctx, queries, skip); err != nil {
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

// ResetPendingHeldStates clears timers while preserving cursors and unexpired confirmations.
func (repo *AutomationRepository) ResetPendingHeldStates(ctx context.Context) error {
	return repo.ResetPendingHeldStatesAt(ctx, repo.now())
}

// ResetPendingHeldStatesAt uses Core's startup cutoff for both expiry and Fact freshness.
func (repo *AutomationRepository) ResetPendingHeldStatesAt(ctx context.Context, at time.Time) error {
	return repo.transaction(ctx, func(queries *dbsqlc.Queries, _ *runCollector) error {
		if err := validateRetainedSequences(ctx, queries); err != nil {
			return err
		}
		if err := queries.ResetPendingHeldStates(ctx); err != nil {
			return err
		}
		if err := queries.ResetPendingAutomationSequences(ctx); err != nil {
			return err
		}
		return queries.ResetExpiredAutomationSequences(ctx, dbsqlc.ResetExpiredAutomationSequencesParams{
			AtTime: encodeAutomationTimestamp(at),
		})
	})
}
