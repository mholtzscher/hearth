package automations

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// MinimumAutomationHistoryRetention is the shortest retention PruneHistory will
// prune with. It stays above the seven-day Device Fact retention so retained
// evidence stays explainable, and a shorter or unconfigured retention fails
// rather than deleting too much.
const MinimumAutomationHistoryRetention = 8 * 24 * time.Hour

// automationHistoryPruneBatch bounds one retention transaction.
const automationHistoryPruneBatch = 500

// GetHistoryEntry reads one retained Run or Skip scoped to its former Automation.
func (service *Service) GetHistoryEntry(
	ctx context.Context,
	automationID AutomationID,
	entryID string,
) (HistoryEntry, error) {
	if _, err := ParseAutomationID(string(automationID)); err != nil {
		return nil, err
	}
	return service.repository.GetHistoryEntry(ctx, automationID, entryID)
}

// ListHistory pages retained Run and Skip summaries newest first for one Automation.
func (service *Service) ListHistory(
	ctx context.Context,
	params ListHistoryParams,
) (Page[HistorySummary], error) {
	if _, err := ParseAutomationID(string(params.AutomationID)); err != nil {
		return Page[HistorySummary]{}, err
	}
	return service.repository.ListHistory(ctx, params)
}

// ListActivity pages matching Runs and Skips newest first for one Automation.
func (service *Service) ListActivity(ctx context.Context, params ActivityParams) (ActivityPage, error) {
	params, err := NormalizeActivityParams(params)
	if err != nil {
		return ActivityPage{}, err
	}
	return service.repository.ListActivity(ctx, params)
}

// NormalizeActivityParams validates a filtered history read and resolves its page size.
func NormalizeActivityParams(params ActivityParams) (ActivityParams, error) {
	if _, err := ParseAutomationID(string(params.AutomationID)); err != nil {
		return ActivityParams{}, err
	}
	switch params.Filter {
	case ActivityFilterAll,
		ActivityFilterProblems,
		ActivityFilterCompleted,
		ActivityFilterSkipped,
		ActivityFilterRunning:
	default:
		return ActivityParams{}, fmt.Errorf("%w: invalid activity filter", ErrInvalidAutomation)
	}
	limit, err := PageLimit(params.Limit)
	if err != nil {
		return ActivityParams{}, err
	}
	if (params.BeforeRecordedAt == nil) != (params.BeforeID == nil) {
		return ActivityParams{}, fmt.Errorf("%w: history cursor requires a time and an ID", ErrInvalidAutomation)
	}
	if params.BeforeID != nil && (params.BeforeRecordedAt.IsZero() || *params.BeforeID == "") {
		return ActivityParams{}, fmt.Errorf("%w: invalid history cursor", ErrInvalidAutomation)
	}
	params.Limit = limit
	return params, nil
}

// PruneHistory deletes terminal Runs and Skips older than the cutoff derived
// from Dependencies.HistoryRetention, in batches bounded by
// automationHistoryPruneBatch. Running Runs are never selected, and matched-Fact
// receipts are retained for deduplication.
func (service *Service) PruneHistory(ctx context.Context, now time.Time) error {
	if now.IsZero() {
		return errors.New("automation history prune time is required")
	}
	retention := service.dependencies.HistoryRetention
	if retention < MinimumAutomationHistoryRetention {
		return fmt.Errorf(
			"automation history retention %s is below the minimum %s",
			retention, MinimumAutomationHistoryRetention,
		)
	}
	cutoff := now.UTC().Add(-retention)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		deleted, err := service.repository.DeleteHistoryBefore(
			ctx, cutoff, automationHistoryPruneBatch,
		)
		if err != nil {
			return err
		}
		if deleted < automationHistoryPruneBatch {
			return nil
		}
	}
}
