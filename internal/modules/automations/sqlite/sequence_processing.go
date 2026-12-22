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

// updateSequenceFacts applies one accepted Observation in the Fact transaction.
func updateSequenceFacts(
	ctx context.Context,
	queries *dbsqlc.Queries,
	record automations.Record,
	fact *automations.ObservationFact,
	admittedAt time.Time,
	startupAt time.Time,
) error {
	sequences, err := activeSequences(ctx, queries, record, fact.EntityID, admittedAt)
	if err != nil {
		return err
	}
	if len(sequences) == 0 {
		return nil
	}
	observation := dbsqlc.GetObservationReceiveOrderParams{
		ObservationID: string(fact.ObservationID),
	}
	receiveOrder, err := queries.GetObservationReceiveOrder(ctx, observation)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// Observation history may be pruned before a delayed Fact is delivered.
			// Without its receive order it cannot safely advance a sequence cursor;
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
	return nil
}

// The candidate, current revision and progress are read in the same transaction.
func dueSequence(
	ctx context.Context, queries *dbsqlc.Queries, candidate dbsqlc.ListDueSequencesRow,
) (automations.Record, sequenceProgress, error) {
	head, err := queries.GetAutomation(ctx, dbsqlc.GetAutomationParams{ID: candidate.AutomationID})
	if err != nil {
		return automations.Record{}, sequenceProgress{}, err
	}
	record, err := automationRecordFromRow(head)
	if err != nil {
		return record, sequenceProgress{}, err
	}
	row, err := queries.GetAutomationSequence(ctx, dbsqlc.GetAutomationSequenceParams{
		AutomationID: candidate.AutomationID, Revision: candidate.Revision, TriggerID: candidate.TriggerID,
	})
	if err != nil {
		return record, sequenceProgress{}, err
	}
	p, err := sequenceFromRow(record, row)
	return record, p, err
}

func (repo *AutomationRepository) advanceSequence(
	ctx context.Context, queries *dbsqlc.Queries, candidate dbsqlc.ListDueSequencesRow,
	snapshot devices.EntityStateSnapshot, at time.Time, location *time.Location, result *automations.AdmissionResult,
) error {
	record, p, err := dueSequence(ctx, queries, candidate)
	if err != nil {
		return err
	}
	if p.resetIfExpired(at) {
		return p.save(ctx, queries)
	}
	if p.due == nil || at.Before(*p.due) {
		return nil
	}
	state, err := queries.GetSequenceEntityState(ctx, dbsqlc.GetSequenceEntityStateParams{
		EntityID: string(p.stage().EntityID),
	})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	matched := false
	if err == nil {
		matched, err = automations.MatchSequenceStage(p.stage(), devices.Value(state.ValueJson))
		if err != nil {
			return storedDataErrorf("sequence current State: %w", err)
		}
	}
	if !matched {
		p.started, p.due = nil, nil
		p.cursor = max(p.cursor, state.ReceiveOrder)
		return p.save(ctx, queries)
	}
	p.completed = append(p.completed, automations.StageEvidence{
		StartedAt: *p.started, DueAt: *p.due, ConfirmedAt: at,
	})
	if len(p.completed) < len(p.body.Stages) {
		if len(p.completed) == 1 && p.body.WithinSeconds != nil {
			window, windowErr := automations.SequenceDuration(*p.body.WithinSeconds)
			if windowErr != nil {
				return windowErr
			}
			p.deadline = new(at.Add(window))
		}
		p.activated, p.started, p.due, p.cursor = at, nil, nil, 0
		return p.save(ctx, queries)
	}
	id := automations.TriggerID(candidate.TriggerID)
	cause := automations.SequenceCause{Evidence: automations.SequenceEvidence{
		TriggerID: id, Stages: p.completed, Deadline: p.deadline,
	}}
	if err = repo.persistSequenceOutcome(ctx, queries, record, cause, snapshot, at, location, result); err != nil {
		return err
	}
	// State may already include reports whose Facts are still in transit.
	cursor := max(p.cursor, state.ReceiveOrder)
	p.reset(at)
	p.rearming, p.cursor = true, cursor
	return p.save(ctx, queries)
}

// Validate before cleanup can erase malformed timers or expired confirmations.
// Read the current heads in the recovery transaction, independent of the enabled cache.
func validateRetainedSequences(ctx context.Context, queries *dbsqlc.Queries) error {
	ids, err := queries.ListSequenceOwnerIDs(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		head, headErr := queries.GetAutomation(ctx, dbsqlc.GetAutomationParams{ID: id})
		if headErr != nil {
			return headErr
		}
		record, decodeErr := automationRecordFromRow(head)
		if decodeErr != nil {
			return decodeErr
		}
		positions, loadErr := loadSequenceProgress(ctx, queries, record)
		if loadErr != nil {
			return loadErr
		}
		if len(positions) == 0 {
			return storedDataErrorf("stored sequence has no owning Trigger on %q", id)
		}
	}
	return nil
}

func (repo *AutomationRepository) persistSequenceOutcome(
	ctx context.Context,
	queries *dbsqlc.Queries,
	record automations.Record,
	cause automations.SequenceCause,
	snapshot devices.EntityStateSnapshot,
	at time.Time,
	location *time.Location,
	result *automations.AdmissionResult,
) error {
	running, err := queries.CountRunningRuns(ctx, dbsqlc.CountRunningRunsParams{AutomationID: string(record.ID)})
	if err != nil {
		return err
	}
	decision, reason, err := automaticConditionDecision(record.Definition.Conditions, running, snapshot, at, location)
	if err != nil {
		return err
	}
	triggerID := cause.Evidence.TriggerID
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
