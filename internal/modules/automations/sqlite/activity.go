package sqlite

import (
	"context"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
)

// ListActivity reads the page, first-page totals and execution facts from one snapshot.
func (repo *AutomationRepository) ListActivity(
	ctx context.Context,
	params automations.ActivityParams,
) (automations.ActivityPage, error) {
	params, err := automations.NormalizeActivityParams(params)
	if err != nil {
		return automations.ActivityPage{}, err
	}
	var page automations.ActivityPage
	var rows []dbsqlc.ListActivityFirstPageRow
	var evidence map[string]dbsqlc.ListActivityExecutionEvidenceRow
	err = repo.transaction(ctx, func(queries *dbsqlc.Queries, _ *runCollector) error {
		var readErr error
		rows, readErr = activityRows(ctx, queries, params)
		if readErr != nil {
			return readErr
		}
		if len(rows) > params.Limit {
			page.HasMore = true
			rows = rows[:params.Limit]
		}
		if params.BeforeID == nil {
			counts, countErr := queries.CountActivity(ctx, dbsqlc.CountActivityParams{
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
		return automations.ActivityPage{}, err
	}
	page.Items = make([]automations.ActivityItem, len(rows))
	for i, row := range rows {
		page.Items[i], err = activityItemFromRow(row, evidence[row.ID])
		if err != nil {
			return automations.ActivityPage{}, err
		}
	}
	return page, nil
}

func activityRows(
	ctx context.Context,
	queries *dbsqlc.Queries,
	params automations.ActivityParams,
) ([]dbsqlc.ListActivityFirstPageRow, error) {
	if params.BeforeID == nil {
		return queries.ListActivityFirstPage(ctx, dbsqlc.ListActivityFirstPageParams{
			AutomationID: string(params.AutomationID), ActivityFilter: string(params.Filter),
			PageLimit: int64(params.Limit + 1),
		})
	}
	after, err := queries.ListActivityAfter(ctx, dbsqlc.ListActivityAfterParams{
		AutomationID: string(params.AutomationID), ActivityFilter: string(params.Filter),
		RecordedAt: encodeAutomationTimestamp(*params.BeforeRecordedAt), ID: *params.BeforeID,
		PageLimit: int64(params.Limit + 1),
	})
	if err != nil {
		return nil, err
	}
	rows := make([]dbsqlc.ListActivityFirstPageRow, len(after))
	for i, row := range after {
		rows[i] = dbsqlc.ListActivityFirstPageRow(row)
	}
	return rows, nil
}

func activityExecutionEvidence(
	ctx context.Context,
	queries *dbsqlc.Queries,
	rows []dbsqlc.ListActivityFirstPageRow,
) (map[string]dbsqlc.ListActivityExecutionEvidenceRow, error) {
	var ids []string
	for _, row := range rows {
		status := automations.RunStatus(row.RunStatus.String)
		if status == automations.RunFailed || status == automations.RunRunning {
			ids = append(ids, row.ID)
		}
	}
	if len(ids) == 0 {
		return map[string]dbsqlc.ListActivityExecutionEvidenceRow{}, nil
	}
	facts, err := queries.ListActivityExecutionEvidence(ctx, dbsqlc.ListActivityExecutionEvidenceParams{RunIds: ids})
	if err != nil {
		return nil, err
	}
	evidence := make(map[string]dbsqlc.ListActivityExecutionEvidenceRow, len(facts))
	for _, fact := range facts {
		evidence[fact.RunID] = fact
	}
	return evidence, nil
}
