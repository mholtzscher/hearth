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
	return nil
}

// ListDueHeldStates returns up to limit pending sequences ordered by due time or deadline and identity.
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
			record, p, loadErr := dueSequence(ctx, queries, row)
			if loadErr != nil {
				return loadErr
			}
			candidate := automations.HeldStateCandidate{
				FinalStage: !p.expired(at) && len(p.completed)+1 == len(p.body.Stages),
			}
			if candidate.FinalStage {
				candidate.Conditions = record.Definition.Conditions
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
		rows, queryErr := queries.ListDueHeldStateCandidates(ctx, dbsqlc.ListDueHeldStateCandidatesParams{
			DueAt: sql.NullString{String: encodeAutomationTimestamp(dueCutoff), Valid: true}, Limit: int64(limit),
		})
		if queryErr != nil {
			return queryErr
		}
		for _, candidate := range rows {
			processed++
			if err := repo.advanceSequence(
				ctx,
				queries,
				candidate,
				snapshot,
				evaluatedAt.UTC(),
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

func (repo *AutomationRepository) persistSequenceOutcome(
	ctx context.Context,
	queries *dbsqlc.Queries,
	record automations.Record,
	cause automations.SequenceCause,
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
		if err := queries.ResetPendingAutomationSequences(ctx); err != nil {
			return err
		}
		return queries.ResetExpiredAutomationSequences(ctx, dbsqlc.ResetExpiredAutomationSequencesParams{
			AtTime: encodeAutomationTimestamp(at),
		})
	})
}
