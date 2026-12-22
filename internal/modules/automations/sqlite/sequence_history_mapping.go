package sqlite

import (
	"encoding/json"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

// SQLite enforces exclusive provenance. Lists retain the bounded cause document;
// detail reads additionally validate it against the immutable matched Triggers.
func sequenceCauseFromRow(row historySummaryRow) (automations.AdmissionCause, error) {
	var stored struct {
		TriggerID string              `json:"trigger_id"`
		Stages    []progressStageJSON `json:"stages"`
		Deadline  json.RawMessage     `json:"deadline"`
	}
	if err := automations.DecodeStrictJSONObject(
		json.RawMessage(row.SequenceEvidenceJson.String),
		&stored,
	); err != nil {
		return nil, storedDataErrorf("stored history %q sequence evidence: %w", row.ID, err)
	}
	id, err := automations.ParseTriggerID(stored.TriggerID)
	if err != nil {
		return nil, storedDataErrorf("stored history %q sequence Trigger: %w", row.ID, err)
	}
	if len(stored.Stages) < 1 || len(stored.Stages) > 8 {
		return nil, storedDataErrorf("stored history %q invalid sequence stage count", row.ID)
	}
	evidence := automations.SequenceEvidence{
		TriggerID: id,
		Stages:    make([]automations.StageEvidence, len(stored.Stages)),
	}
	var previous time.Time
	for i, stage := range stored.Stages {
		if stage.StartedAt.IsZero() || stage.DueAt.IsZero() || stage.ConfirmedAt.IsZero() ||
			!stage.DueAt.After(stage.StartedAt) || stage.ConfirmedAt.Before(stage.DueAt) ||
			(i > 0 && !stage.StartedAt.After(previous)) {
			return nil, storedDataErrorf("stored history %q invalid sequence stage %d", row.ID, i+1)
		}
		evidence.Stages[i] = automations.StageEvidence(stage)
		previous = stage.ConfirmedAt
	}
	if stored.Deadline != nil {
		if len(stored.Stages) == 1 {
			return nil, storedDataErrorf("stored history %q single-stage sequence has deadline", row.ID)
		}
		var deadline time.Time
		if err = json.Unmarshal(stored.Deadline, &deadline); err != nil {
			return nil, storedDataErrorf("stored history %q sequence deadline: %w", row.ID, err)
		}
		if deadline.IsZero() || !previous.Before(deadline) {
			return nil, storedDataErrorf("stored history %q expired sequence", row.ID)
		}
		evidence.Deadline = &deadline
	}
	return automations.SequenceCause{Evidence: evidence}, nil
}
