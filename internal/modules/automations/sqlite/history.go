package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
)

// historyEntry reads one full Run or Skip, including the ordered Steps of a Run.
func historyEntry(
	ctx context.Context,
	queries *dbsqlc.Queries,
	row dbsqlc.AutomationHistory,
) (automations.HistoryEntry, error) {
	switch automations.HistoryKind(row.Kind) {
	case automations.HistoryRun:
		run, err := readRunHistory(ctx, queries, row)
		if err != nil {
			return nil, err
		}
		return run, nil
	case automations.HistorySkip:
		skip, err := skipFromRow(row)
		if err != nil {
			return nil, err
		}
		return skip, nil
	default:
		return nil, storedDataErrorf("stored history %q has unknown kind %q", row.ID, row.Kind)
	}
}

func readRunHistory(
	ctx context.Context,
	queries *dbsqlc.Queries,
	row dbsqlc.AutomationHistory,
) (automations.Run, error) {
	runID, automationID, err := runIdentityFromRow(row)
	if err != nil {
		return automations.Run{}, err
	}
	rawSnapshot, err := queries.GetDefinitionRevision(ctx, dbsqlc.GetDefinitionRevisionParams{
		AutomationID: row.AutomationID, Revision: row.Revision,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return automations.Run{}, storedDataErrorf("stored Run %q is missing definition revision %d",
			row.ID, row.Revision)
	}
	if err != nil {
		return automations.Run{}, fmt.Errorf("stored Run %q definition revision: %w", row.ID, err)
	}
	run, err := runFromStoredDefinition(row, runID, automationID, rawSnapshot)
	if err != nil {
		return automations.Run{}, err
	}
	executions, err := runExecutions(ctx, queries, row.ID)
	if err != nil {
		return automations.Run{}, err
	}
	if err = applyRunValueHistory(row, &run, executions); err != nil {
		return automations.Run{}, err
	}
	return run, nil
}

// GetHistoryEntry reads one retained Run or Skip scoped to its former Automation;
// a parent mismatch or unknown identity is [automations.ErrHistoryNotFound].
func (repo *AutomationRepository) GetHistoryEntry(
	ctx context.Context,
	automationID automations.AutomationID,
	entryID string,
) (automations.HistoryEntry, error) {
	var entry automations.HistoryEntry
	err := repo.transaction(ctx, func(queries *dbsqlc.Queries, _ *runCollector) error {
		row, err := queries.GetHistoryEntry(ctx, dbsqlc.GetHistoryEntryParams{
			AutomationID: string(automationID),
			ID:           entryID,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return automations.ErrHistoryNotFound
		}
		if err != nil {
			return err
		}
		entry, err = historyEntry(ctx, queries, row)
		return err
	})
	if err != nil {
		return nil, err
	}
	return entry, nil
}

// ListHistory pages retained Run and Skip summaries newest first for one Automation.
func (repo *AutomationRepository) ListHistory(
	ctx context.Context,
	params automations.ListHistoryParams,
) (automations.HistoryPage, error) {
	params, err := automations.NormalizeListHistoryParams(params)
	if err != nil {
		return automations.HistoryPage{}, err
	}
	includeActivity := params.Filter != ""
	var page automations.HistoryPage
	var rows []dbsqlc.ListHistoryFirstPageRow
	var evidence map[string]dbsqlc.ListHistoryExecutionEvidenceRow
	err = repo.transaction(ctx, func(queries *dbsqlc.Queries, _ *runCollector) error {
		var readErr error
		rows, readErr = historyRows(ctx, queries, params)
		if readErr != nil {
			return readErr
		}
		if len(rows) > params.Limit {
			page.HasMore = true
			rows = rows[:params.Limit]
		}
		if !includeActivity {
			return nil
		}
		if params.BeforeID == nil {
			counts, countErr := queries.CountHistory(ctx, dbsqlc.CountHistoryParams{
				AutomationID: string(params.AutomationID),
			})
			if countErr != nil {
				return countErr
			}
			page.Counts = activityCountsFromRow(counts)
		}
		evidence, readErr = activityExecutionEvidence(ctx, queries, rows)
		return readErr
	})
	if err != nil {
		return automations.HistoryPage{}, err
	}
	page.Items = make([]automations.HistorySummary, len(rows))
	for i, row := range rows {
		page.Items[i], err = historySummaryFromRow(row, includeActivity, evidence[row.ID])
		if err != nil {
			return automations.HistoryPage{}, err
		}
	}
	return page, nil
}

func historyRows(
	ctx context.Context,
	queries *dbsqlc.Queries,
	params automations.ListHistoryParams,
) ([]dbsqlc.ListHistoryFirstPageRow, error) {
	if params.BeforeID == nil {
		return queries.ListHistoryFirstPage(ctx, dbsqlc.ListHistoryFirstPageParams{
			AutomationID:   string(params.AutomationID),
			ActivityFilter: string(params.Filter),
			PageLimit:      int64(params.Limit + 1),
		})
	}
	after, err := queries.ListHistoryAfter(ctx, dbsqlc.ListHistoryAfterParams{
		AutomationID:   string(params.AutomationID),
		ActivityFilter: string(params.Filter),
		RecordedAt:     encodeAutomationTimestamp(*params.BeforeRecordedAt),
		ID:             *params.BeforeID,
		PageLimit:      int64(params.Limit + 1),
	})
	if err != nil {
		return nil, err
	}
	rows := make([]dbsqlc.ListHistoryFirstPageRow, len(after))
	for i, row := range after {
		rows[i] = dbsqlc.ListHistoryFirstPageRow(row)
	}
	return rows, nil
}

func activityExecutionEvidence(
	ctx context.Context,
	queries *dbsqlc.Queries,
	rows []dbsqlc.ListHistoryFirstPageRow,
) (map[string]dbsqlc.ListHistoryExecutionEvidenceRow, error) {
	var ids []string
	for _, row := range rows {
		status := automations.RunStatus(row.RunStatus.String)
		if status == automations.RunFailed || status == automations.RunRunning {
			ids = append(ids, row.ID)
		}
	}
	if len(ids) == 0 {
		return map[string]dbsqlc.ListHistoryExecutionEvidenceRow{}, nil
	}
	facts, err := queries.ListHistoryExecutionEvidence(ctx, dbsqlc.ListHistoryExecutionEvidenceParams{RunIds: ids})
	if err != nil {
		return nil, err
	}
	evidence := make(map[string]dbsqlc.ListHistoryExecutionEvidenceRow, len(facts))
	for _, fact := range facts {
		evidence[fact.RunID] = fact
	}
	return evidence, nil
}

// DeleteHistoryBefore removes at most limit terminal history records older than
// the cutoff in one transaction, never selecting running Runs.
func (repo *AutomationRepository) DeleteHistoryBefore(
	ctx context.Context,
	cutoff time.Time,
	limit int,
) (int64, error) {
	if limit < 1 {
		return 0, fmt.Errorf("%w: retention batch must be positive", automations.ErrInvalidAutomation)
	}
	if cutoff.IsZero() {
		return 0, errors.New("automation retention cutoff is required")
	}
	var deleted int64
	err := repo.transaction(ctx, func(queries *dbsqlc.Queries, _ *runCollector) error {
		count, err := queries.DeleteHistoryBefore(ctx, dbsqlc.DeleteHistoryBeforeParams{
			RecordedAt: encodeAutomationTimestamp(cutoff),
			Limit:      int64(limit),
		})
		if err != nil {
			return err
		}
		deleted = count
		return queries.DeleteUnreferencedDefinitionRevisions(ctx, dbsqlc.DeleteUnreferencedDefinitionRevisionsParams{
			Limit: int64(limit),
		})
	})
	return deleted, err
}
