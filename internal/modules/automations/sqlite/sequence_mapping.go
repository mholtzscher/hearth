package sqlite

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
)

type progressStageJSON struct {
	StartedAt   time.Time `json:"started_at"`
	DueAt       time.Time `json:"due_at"`
	ConfirmedAt time.Time `json:"confirmed_at"`
}

func progressStages(stages []automations.StageEvidence) []progressStageJSON {
	values := make([]progressStageJSON, len(stages))
	for i, stage := range stages {
		values[i] = progressStageJSON(stage)
	}
	return values
}

func encodeSequenceCause(cause automations.AdmissionCause) (sql.NullString, error) {
	sequence, ok := cause.(automations.SequenceCause)
	if !ok {
		return sql.NullString{}, nil
	}
	evidence := sequence.Evidence
	raw, err := json.Marshal(struct {
		TriggerID automations.TriggerID `json:"trigger_id"`
		Stages    []progressStageJSON   `json:"stages"`
		Deadline  *time.Time            `json:"deadline,omitempty"`
	}{evidence.TriggerID, progressStages(evidence.Stages), evidence.Deadline})
	if err != nil {
		return sql.NullString{}, err
	}
	return sql.NullString{String: string(raw), Valid: true}, nil
}

func (p *sequenceProgress) columns() (dbsqlc.UpsertAutomationSequenceParams, error) {
	raw, err := json.Marshal(progressStages(p.completed))
	if err != nil {
		return dbsqlc.UpsertAutomationSequenceParams{}, err
	}
	var rearming int64
	if p.rearming {
		rearming = 1
	}
	return dbsqlc.UpsertAutomationSequenceParams{
		AutomationID: p.key.AutomationID, Revision: p.key.Revision, TriggerID: p.key.TriggerID,
		ActivatedAt: encodeAutomationTimestamp(p.activated), CompletedJson: string(raw),
		StartedAt: executionTime(p.started), DueAt: executionTime(p.due), Deadline: executionTime(p.deadline),
		LastReceiveOrder: sql.NullInt64{Int64: p.cursor, Valid: p.cursor > 0}, Rearming: rearming,
	}, nil
}

// SQL checks paired timer columns, positive receive orders and array bounds.
// Check the retained prefix and active timer against the owning revision.
func sequenceFromRow(record automations.Record, row dbsqlc.AutomationSequence) (sequenceProgress, error) {
	p := sequenceProgress{
		key: dbsqlc.GetAutomationSequenceParams{
			AutomationID: row.AutomationID, Revision: row.Revision, TriggerID: row.TriggerID,
		},
		cursor: row.LastReceiveOrder.Int64, rearming: row.Rearming == 1,
	}
	p.body = sequenceBody(record.Definition, row.TriggerID)
	if !record.Definition.Enabled || record.Revision != row.Revision || len(p.body.Stages) == 0 {
		return p, storedDataErrorf("sequence %q has no enabled owning Trigger", row.TriggerID)
	}
	var err error
	p.activated, err = decodeAutomationTimestamp(row.ActivatedAt)
	if err != nil || p.activated.Before(record.UpdatedAt) {
		return p, storedDataErrorf("invalid sequence activation %q", row.ActivatedAt)
	}
	p.started, err = parseNullableAutomationTimestamp(row.StartedAt)
	if err != nil {
		return p, storedDataErrorf("sequence start: %w", err)
	}
	p.due, err = parseNullableAutomationTimestamp(row.DueAt)
	if err != nil {
		return p, storedDataErrorf("sequence due: %w", err)
	}
	p.deadline, err = parseNullableAutomationTimestamp(row.Deadline)
	if err != nil {
		return p, storedDataErrorf("sequence deadline: %w", err)
	}
	var stages []progressStageJSON
	decoder := json.NewDecoder(strings.NewReader(row.CompletedJson))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&stages); err != nil {
		return p, storedDataErrorf("sequence stages: %w", err)
	}
	for _, stage := range stages {
		p.completed = append(p.completed, automations.StageEvidence(stage))
	}
	if len(stages) >= len(p.body.Stages) || (len(stages) > 0 &&
		(!stages[0].StartedAt.After(record.UpdatedAt) || !p.activated.Equal(stages[len(stages)-1].ConfirmedAt))) {
		return p, storedDataErrorf("invalid active sequence position")
	}
	if err = automations.ValidateSequenceProgress(p.body, p.completed, p.deadline); err != nil {
		return p, storedDataErrorf("sequence progress: %w", err)
	}
	if err = p.validateTimer(); err != nil {
		return p, err
	}
	return p, nil
}

// SQL forbids timers and completed stages while waiting for release.
func (p *sequenceProgress) validateTimer() error {
	if p.rearming && p.cursor == 0 {
		return storedDataErrorf("rearming sequence lacks final receive order")
	}
	if p.started != nil {
		duration, durationErr := automations.HeldStateDuration(p.stage().ForSeconds)
		if durationErr != nil || p.cursor == 0 || !p.due.Equal(p.started.Add(duration)) {
			return storedDataErrorf("invalid sequence timer")
		}
	}
	return nil
}

func sequenceBody(definition automations.Definition, id string) automations.SequenceTrigger {
	for _, trigger := range definition.Triggers {
		if string(trigger.ID) == id {
			body, _ := trigger.Body.(automations.SequenceTrigger)
			return body
		}
	}
	return automations.SequenceTrigger{}
}
