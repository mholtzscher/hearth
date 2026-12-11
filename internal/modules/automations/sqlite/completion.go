package sqlite

import (
	"database/sql"
	"log/slog"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

// finalizedRunColumns holds the committed lifecycle a terminal UPDATE returns.
type finalizedRunColumns struct {
	id                 string
	automationID       string
	status             sql.NullString
	failureCode        sql.NullString
	startedAt          sql.NullString
	completedAt        sql.NullString
	source             sql.NullString
	parentAutomationID sql.NullString
	parentRunID        sql.NullString
	parentStepID       sql.NullString
}

func completedExecutionParent(row dbsqlc.CompleteExecutionParentRow) finalizedRunColumns {
	return finalizedRunColumns{
		id:                 row.ID,
		automationID:       row.AutomationID,
		status:             row.RunStatus,
		failureCode:        row.RunFailureCode,
		startedAt:          row.RunStartedAt,
		completedAt:        row.RunCompletedAt,
		source:             row.RunSource,
		parentAutomationID: row.ParentAutomationID,
		parentRunID:        row.ParentRunID,
		parentStepID:       row.ParentStepID,
	}
}

func interruptedRun(row dbsqlc.InterruptRunsRow) finalizedRunColumns {
	return finalizedRunColumns{
		id:                 row.ID,
		automationID:       row.AutomationID,
		status:             row.RunStatus,
		failureCode:        row.RunFailureCode,
		startedAt:          row.RunStartedAt,
		completedAt:        row.RunCompletedAt,
		source:             row.RunSource,
		parentAutomationID: row.ParentAutomationID,
		parentRunID:        row.ParentRunID,
		parentStepID:       row.ParentStepID,
	}
}

// reportFinalizedRun builds the committed completion record for one Run a
// terminal UPDATE returned and hands it to the transaction collector. A row
// that cannot be mapped is skipped and diagnosed after the commit, because
// reporting must never roll back the interruption recovery just wrote.
func reportFinalizedRun(columns finalizedRunColumns, collector *runCollector) {
	run, err := finalizedRun(columns)
	if err != nil {
		collector.Skip(telemetry.Skipped{
			Event: "automation.run_completed",
			Attrs: []slog.Attr{slog.String("run_id", columns.id)},
		})
		return
	}
	collector.Add(run)
}

func finalizedRun(columns finalizedRunColumns) (automations.Run, error) {
	if !columns.status.Valid || !columns.startedAt.Valid || !columns.completedAt.Valid {
		return automations.Run{}, lifecycleCorruption("finalized Run lacks lifecycle evidence")
	}
	runID, err := automations.ParseRunID(columns.id)
	if err != nil {
		return automations.Run{}, err
	}
	automationID, err := automations.ParseAutomationID(columns.automationID)
	if err != nil {
		return automations.Run{}, err
	}
	start, err := decodeAutomationTimestamp(columns.startedAt.String)
	if err != nil {
		return automations.Run{}, lifecycleCorruption("finalized Run lacks a start time")
	}
	completion, err := parseNullableAutomationTimestamp(columns.completedAt)
	if err != nil || completion == nil {
		return automations.Run{}, lifecycleCorruption("finalized Run lacks a completion time")
	}
	state, err := runStateFromColumns(
		automations.RunStatus(columns.status.String),
		completion,
		stringPointer(columns.failureCode),
	)
	if err != nil {
		return automations.Run{}, err
	}
	cause, err := finalizedCause(columns)
	if err != nil {
		return automations.Run{}, err
	}
	return automations.Run{
		ID:           runID,
		AutomationID: automationID,
		Cause:        cause,
		State:        state,
		StartedAt:    start,
	}, nil
}

// finalizedCause restores Sub-Automation provenance, which carries the parent
// Run the completion event reports. Other sources need no cause for the event.
func finalizedCause(columns finalizedRunColumns) (automations.AdmissionCause, error) {
	if !columns.source.Valid || columns.source.String != string(automations.RunSourceInvocation) {
		return nil, nil //nolint:nilnil // Only a Sub-Automation Run needs parent provenance.
	}
	if !columns.parentAutomationID.Valid || !columns.parentRunID.Valid || !columns.parentStepID.Valid {
		return nil, lifecycleCorruption("invocation Run lacks parent provenance")
	}
	return automations.InvocationCause{
		ParentAutomationID: automations.AutomationID(columns.parentAutomationID.String),
		ParentRunID:        automations.RunID(columns.parentRunID.String),
		ParentStepID:       automations.StepID(columns.parentStepID.String),
	}, nil
}
