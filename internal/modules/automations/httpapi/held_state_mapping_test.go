package httpapi //nolint:testpackage // Exercise the shared public mapping.

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestSingleStageSequencePublicMapping(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 9, 23, 0, 0, 0, 0, time.UTC)
	stage := automations.SequenceStage{
		EntityID: "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab", ForSeconds: 60,
		Comparisons: []automations.ObservationComparison{{
			Pointer: "", Operator: automations.ComparisonEqual, Operand: json.RawMessage(`true`),
		}},
	}
	trigger := automations.Trigger{ID: "held", Body: automations.SequenceTrigger{
		Stages: []automations.SequenceStage{stage},
	}}
	skip := automations.Skip{
		ID:                "ask_01980000-0000-7000-8000-000000000002",
		AutomationID:      "aut_01980000-0000-7000-8000-000000000001",
		AutomationName:    "Hold",
		Revision:          1,
		Reason:            automations.SkipBusy,
		MatchedTriggers:   []automations.Trigger{trigger},
		SkippedAt:         started.Add(time.Minute),
		ConditionDecision: automations.NotConfiguredDecision(),
		Cause: automations.SequenceCause{Evidence: automations.SequenceEvidence{
			TriggerID: "held", Stages: []automations.StageEvidence{{
				StartedAt: started, DueAt: started.Add(time.Minute), ConfirmedAt: started.Add(time.Minute),
			}},
		}},
	}
	doc := sequenceDocument(t, "skip", automationSkipBody(skip))
	want := map[string]any{"kind": "sequence", "evidence": map[string]any{
		"trigger_id": "held", "stages": []any{map[string]any{
			"started_at": "2026-09-23T00:00:00Z", "due_at": "2026-09-23T00:01:00Z",
			"confirmed_at": "2026-09-23T00:01:00Z",
		}},
	}}
	if !reflect.DeepEqual(doc["cause"], want) {
		t.Fatalf("single-stage cause = %v", doc["cause"])
	}
	triggers := doc["matched_triggers"].([]any)
	stages := triggers[0].(map[string]any)["stages"].([]any)
	got := stages[0].(map[string]any)
	if len(triggers) != 1 || len(stages) != 1 || got["for_seconds"] != float64(60) ||
		len(got["comparisons"].([]any)) != 1 {
		t.Fatalf("matched triggers = %v", triggers)
	}
}
