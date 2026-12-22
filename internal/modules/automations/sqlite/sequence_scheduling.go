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

// ListDueSequenceConditions returns Conditions for unexpired final stages in the next due batch.
func (repo *AutomationRepository) ListDueSequenceConditions(
	ctx context.Context,
	at time.Time,
	limit int,
) ([]automations.Condition, error) {
	if limit < 1 {
		return nil, fmt.Errorf("%w: positive limit is required", automations.ErrInvalidAutomation)
	}
	if at.IsZero() {
		return nil, errors.New("automation held-state due time is required")
	}
	var roots []automations.Condition
	err := repo.transaction(ctx, func(queries *dbsqlc.Queries, _ *runCollector) error {
		rows, err := queries.ListDueHeldStateCandidates(ctx, dbsqlc.ListDueHeldStateCandidatesParams{
			DueAt: sql.NullString{String: encodeAutomationTimestamp(at), Valid: true}, Limit: int64(limit),
		})
		if err != nil {
			return err
		}
		for _, row := range rows {
			record, p, loadErr := dueSequence(ctx, queries, row)
			if loadErr != nil {
				return loadErr
			}
			if !p.expired(at) && len(p.completed)+1 == len(p.body.Stages) && record.Definition.Conditions != nil {
				roots = append(roots, *record.Definition.Conditions)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return roots, nil
}

// AdmitDueSequences rechecks due sequences, definitions, current State, and busy/Condition outcomes atomically.
func (repo *AutomationRepository) AdmitDueSequences(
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

// ResetPendingSequences clears stage timers while retaining unexpired progress, cursors and rearming state.
// Fact admission checks freshness separately against the startup cutoff.
func (repo *AutomationRepository) ResetPendingSequences(ctx context.Context, at time.Time) error {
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
