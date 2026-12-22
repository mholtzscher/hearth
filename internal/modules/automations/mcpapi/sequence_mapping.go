package mcpapi

import (
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

type SequenceStatus struct {
	TriggerID string     `json:"trigger_id"`
	Stage     int        `json:"stage"              minimum:"1" maximum:"8"`
	Rearming  bool       `json:"rearming,omitempty"`
	DueAt     *time.Time `json:"due_at,omitempty"`
	Deadline  *time.Time `json:"deadline,omitempty"`
}

func sequenceStatuses(statuses []automations.SequenceStatus) []SequenceStatus {
	result := make([]SequenceStatus, len(statuses))
	for i, status := range statuses {
		result[i] = SequenceStatus{
			TriggerID: string(status.TriggerID), Stage: status.Stage, Rearming: status.Rearming,
			DueAt: sequenceTime(status.DueAt), Deadline: sequenceTime(status.Deadline),
		}
	}
	return result
}

func sequenceTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	return new(value.UTC())
}

type SequenceCauseEvidence struct {
	Kind     string           `json:"kind"     enum:"sequence"`
	Evidence SequenceEvidence `json:"evidence"`
}

func (SequenceCauseEvidence) isAdmissionCauseEvidence() {}

type SequenceEvidence struct {
	TriggerID string          `json:"trigger_id"`
	Stages    []StageEvidence `json:"stages"             minItems:"1" maxItems:"8"`
	Deadline  *time.Time      `json:"deadline,omitempty"`
}

type StageEvidence struct {
	StartedAt   time.Time `json:"started_at"`
	DueAt       time.Time `json:"due_at"`
	ConfirmedAt time.Time `json:"confirmed_at"`
}

func sequenceCause(value automations.SequenceEvidence) SequenceCauseEvidence {
	stages := make([]StageEvidence, len(value.Stages))
	for i, stage := range value.Stages {
		stages[i] = StageEvidence{
			StartedAt: stage.StartedAt.UTC(), DueAt: stage.DueAt.UTC(), ConfirmedAt: stage.ConfirmedAt.UTC(),
		}
	}
	return SequenceCauseEvidence{
		Kind: "sequence",
		Evidence: SequenceEvidence{
			TriggerID: string(value.TriggerID), Stages: stages, Deadline: sequenceTime(value.Deadline),
		},
	}
}
