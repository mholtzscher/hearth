package sqlite

import (
	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
)

// historySummaryRow contains only the persisted summary contract. Both listing
// projections must have this shape; neither can supply detail-only documents.
type historySummaryRow = dbsqlc.ListHistoryFirstPageRow

// historySummaryColumns lets full detail reads share the provenance validators
// without making collection reads construct an incomplete full history row.
func historySummaryColumns(row dbsqlc.AutomationHistory) historySummaryRow {
	return historySummaryRow{
		ID: row.ID, AutomationID: row.AutomationID, AutomationName: row.AutomationName,
		Kind: row.Kind, Revision: row.Revision, RecordedAt: row.RecordedAt,
		RunStatus: row.RunStatus, RunSource: row.RunSource,
		SkipReason: row.SkipReason, SkipSource: row.SkipSource,
		FactID: row.FactID, FactFamily: row.FactFamily, FactEntityID: row.FactEntityID,
		FactVariant: row.FactVariant, FactCausationID: row.FactCausationID,
		FactValueJson: row.FactValueJson, FactPreviousValueJson: row.FactPreviousValueJson,
		FactEmittedAt: row.FactEmittedAt,
		HoldTriggerID: row.HoldTriggerID, HoldStartedAt: row.HoldStartedAt, HoldDueAt: row.HoldDueAt,
		ConditionMode: row.ConditionMode, ConditionResult: row.ConditionResult,
		ConditionBypassed:  row.ConditionBypassed,
		ParentAutomationID: row.ParentAutomationID, ParentRunID: row.ParentRunID, ParentStepID: row.ParentStepID,
		RunStartedAt: row.RunStartedAt, RunCompletedAt: row.RunCompletedAt, RunFailureCode: row.RunFailureCode,
		SequenceEvidenceJson: row.SequenceEvidenceJson,
	}
}

func activityCountsFromRow(row dbsqlc.CountHistoryRow) *automations.ActivityCounts {
	return &automations.ActivityCounts{
		All: row.Total, Problems: row.Problems, Completed: row.Completed, Skipped: row.Skipped, Running: row.Running,
	}
}

func applyActivityEvidence(
	row historySummaryRow,
	facts dbsqlc.ListHistoryExecutionEvidenceRow,
	run *automations.RunHistorySummary,
) error {
	var err error
	// SQLite enforces lifecycle nullability. Decode only the projected timestamps.
	run.StartedAt, err = parseNullableAutomationTimestamp(row.RunStartedAt)
	if err != nil {
		return storedDataErrorf("stored Run %q run_started_at: %w", row.ID, err)
	}
	run.CompletedAt, err = parseNullableAutomationTimestamp(row.RunCompletedAt)
	if err != nil {
		return storedDataErrorf("stored Run %q run_completed_at: %w", row.ID, err)
	}
	switch {
	case run.Status == automations.RunFailed && facts.FailedCommands > 0:
		run.Context = new(automations.ActivityContextCommandFailed)
	case run.Status == automations.RunRunning && facts.RunningDelays > 0:
		run.Context = new(automations.ActivityContextWaiting)
	case run.Status == automations.RunInterrupted:
		switch row.RunFailureCode.String {
		case automations.FailureCoreStopping, automations.FailureCoreRestarted, automations.FailureExecutorFault:
			run.Context = new(automations.ActivityContext(row.RunFailureCode.String))
		}
	}
	return nil
}
