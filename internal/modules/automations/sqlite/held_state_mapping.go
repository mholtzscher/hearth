package sqlite

import (
	"database/sql"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
)

type storedHeldState struct {
	triggerID sql.NullString
	startedAt sql.NullString
	dueAt     sql.NullString
}

func storedHeldStateColumns(evidence *automations.HeldStateEvidence) storedHeldState {
	if evidence == nil {
		return storedHeldState{}
	}
	return storedHeldState{
		triggerID: sql.NullString{String: string(evidence.TriggerID), Valid: true},
		startedAt: sql.NullString{String: encodeAutomationTimestamp(evidence.StartedAt), Valid: true},
		dueAt:     sql.NullString{String: encodeAutomationTimestamp(evidence.DueAt), Valid: true},
	}
}

// heldStateWindow drops a kind-specific cause to its shared hold window.
func heldStateWindow(
	triggerID automations.TriggerID,
	startedAt time.Time,
	dueAt time.Time,
) automations.HeldStateEvidence {
	return automations.HeldStateEvidence{TriggerID: triggerID, StartedAt: startedAt, DueAt: dueAt}
}

func storedCauseHeldStateColumns(cause automations.AdmissionCause) storedHeldState {
	switch cause := cause.(type) {
	case automations.HeldStateCause:
		return storedHeldStateColumns(&cause.Evidence)
	case automations.HeldBaselineCause:
		window := heldStateWindow(cause.Evidence.TriggerID, cause.Evidence.StartedAt, cause.Evidence.DueAt)
		return storedHeldStateColumns(&window)
	case automations.HeldAvailabilityCause:
		window := heldStateWindow(cause.Evidence.TriggerID, cause.Evidence.StartedAt, cause.Evidence.DueAt)
		return storedHeldStateColumns(&window)
	case automations.ManualCause, automations.DeviceFactCause, automations.ScheduleCause, automations.InvocationCause:
		return storedHeldState{}
	default:
		return storedHeldState{}
	}
}

func heldStateEvidenceFromHoldRow(hold dbsqlc.AutomationHold) (automations.HeldStateEvidence, error) {
	started, err := decodeAutomationTimestamp(hold.StartedAt.String)
	if err != nil {
		return automations.HeldStateEvidence{}, err
	}
	due, err := decodeAutomationTimestamp(hold.DueAt.String)
	if err != nil {
		return automations.HeldStateEvidence{}, err
	}
	return automations.HeldStateEvidence{
		TriggerID: automations.TriggerID(hold.TriggerID),
		StartedAt: started,
		DueAt:     due,
	}, nil
}
