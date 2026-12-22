package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// The candidate, current revision and progress are read in the same transaction.
func dueSequence(
	ctx context.Context, queries *dbsqlc.Queries, candidate dbsqlc.ListDueHeldStateCandidatesRow,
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
	ctx context.Context, queries *dbsqlc.Queries, candidate dbsqlc.ListDueHeldStateCandidatesRow,
	snapshot devices.EntityStateSnapshot, at time.Time, result *automations.AdmissionResult,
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
	state, err := queries.GetHeldStateEntityState(ctx, dbsqlc.GetHeldStateEntityStateParams{
		EntityID: string(p.stage().EntityID),
	})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	matched := false
	if err == nil {
		matched, err = automations.MatchHeldState(p.stage(), devices.Value(state.ValueJson))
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
			window, windowErr := automations.HeldStateDuration(*p.body.WithinSeconds)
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
	if err = repo.persistSequenceOutcome(ctx, queries, record, cause, snapshot, at, result); err != nil {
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
