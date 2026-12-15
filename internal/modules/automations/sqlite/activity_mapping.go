package sqlite

import (
	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
)

func activityCountsFromRow(row dbsqlc.CountActivityRow) *automations.ActivityCounts {
	return &automations.ActivityCounts{
		All: row.Total, Problems: row.Problems, Completed: row.Completed, Skipped: row.Skipped, Running: row.Running,
	}
}

func activitySummaryFromRow(
	row dbsqlc.ListActivityFirstPageRow,
	facts dbsqlc.ListActivityExecutionEvidenceRow,
) (automations.HistorySummary, error) {
	summary, err := historySummaryFromRow(historySummaryRow{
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
	})
	if err != nil {
		return automations.HistorySummary{}, err
	}
	run, ok := summary.Body.(automations.RunHistorySummary)
	if !ok {
		return summary, nil
	}
	// SQLite enforces lifecycle nullability. Decode only the projected timestamps.
	run.StartedAt, err = parseNullableAutomationTimestamp(row.RunStartedAt)
	if err != nil {
		return automations.HistorySummary{}, storedDataErrorf("stored Run %q run_started_at: %w", row.ID, err)
	}
	run.CompletedAt, err = parseNullableAutomationTimestamp(row.RunCompletedAt)
	if err != nil {
		return automations.HistorySummary{}, storedDataErrorf("stored Run %q run_completed_at: %w", row.ID, err)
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
	summary.Body = run
	return summary, nil
}
