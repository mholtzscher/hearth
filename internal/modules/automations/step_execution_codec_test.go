package automations_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	automations "github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestStepExecutionCodecStrictEnvelopeAndCommandReservation(t *testing.T) {
	t.Parallel()
	at := time.Now().UTC()
	base := automations.StepExecutionEnvelope{
		Kind:      automations.StepKindCommand,
		Phase:     "running",
		StartedAt: at,
		EvidenceJSON: json.RawMessage(
			`{"command_id":"cmd_018f47c2-7b3d-7abc-8abc-123456789abc","correlation_id":"cor_018f47c2-7b3d-7abc-8abc-123456789abc"}`,
		),
	}
	for name, raw := range map[string]string{"unknown": "{\"command_id\":\"cmd_018f47c2-7b3d-7abc-8abc-123456789abc\",\"correlation_id\":\"cor_018f47c2-7b3d-7abc-8abc-123456789abc\",\"extra\":1}", "trailing": "{\"command_id\":\"cmd_018f47c2-7b3d-7abc-8abc-123456789abc\",\"correlation_id\":\"cor_018f47c2-7b3d-7abc-8abc-123456789abc\"} {}", "partial reservation": "{\"command_id\":\"cmd_018f47c2-7b3d-7abc-8abc-123456789abc\"}"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			env := base
			env.EvidenceJSON = json.RawMessage(raw)
			if _, err := automations.DecodeStepExecutionDetails("turn-on", env); err == nil {
				t.Fatal("accepted malformed payload")
			}
		})
	}
}

func TestStepExecutionCodecBranchOutcomes(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
	falseEval := automations.ConditionEvaluation{
		EvaluatedAt: at,
		Result:      automations.ConditionFalse,
		Nodes: []automations.ConditionNodeResult{
			{ID: "match", Evidence: automations.TriggerMatchEvidence{MatchedTriggerIDs: []automations.TriggerID{}}},
		},
	}
	trueEval := automations.ConditionEvaluation{
		EvaluatedAt: at,
		Result:      automations.ConditionTrue,
		Nodes: []automations.ConditionNodeResult{
			{
				ID:       "match",
				Evidence: automations.TriggerMatchEvidence{MatchedTriggerIDs: []automations.TriggerID{"trig"}},
			},
		},
	}
	unknownEval := automations.ConditionEvaluation{
		EvaluatedAt: at,
		Result:      automations.ConditionUnknown,
		Nodes: []automations.ConditionNodeResult{
			{ID: "match", Evidence: automations.TriggerMatchEvidence{MatchedTriggerIDs: []automations.TriggerID{}}},
		},
	}
	cases := []struct {
		name     string
		kind     automations.StepKind
		decision automations.BranchDecision
		phase    string
	}{
		{
			"if-selection",
			automations.StepKindIf,
			automations.BranchDecision{
				StepID:      "route",
				EvaluatedAt: at,
				Body: automations.IfDecision{
					Result: automations.IfSelected{Arm: automations.IfThen, Evaluation: trueEval},
				},
			},
			"succeeded",
		},
		{
			"if-no-match",
			automations.StepKindIf,
			automations.BranchDecision{
				StepID:      "route",
				EvaluatedAt: at,
				Body: automations.IfDecision{
					Result: automations.IfSelected{Arm: automations.IfNoMatch, Evaluation: falseEval},
				},
			},
			"succeeded",
		},
		{
			"if-unknown",
			automations.StepKindIf,
			automations.BranchDecision{
				StepID:      "route",
				EvaluatedAt: at,
				Body:        automations.IfDecision{Result: automations.IfUnknown{Evaluation: unknownEval}},
			},
			"failed",
		},
		{
			"if-error",
			automations.StepKindIf,
			automations.BranchDecision{
				StepID:      "route",
				EvaluatedAt: at,
				Body: automations.IfDecision{
					Result: automations.IfError{FailureCode: "branch_state_read_failed"},
				},
			},
			"failed",
		},
		{
			"choose-selection",
			automations.StepKindChoose,
			automations.BranchDecision{
				StepID:      "route",
				EvaluatedAt: at,
				Body: automations.ChooseDecision{
					Result: automations.ChooseSelected{
						BranchID:    "alt",
						Evaluations: []automations.ChooseEvaluation{{BranchID: "alt", Evaluation: trueEval}},
					},
				},
			},
			"succeeded",
		},
		{
			"choose-no-match",
			automations.StepKindChoose,
			automations.BranchDecision{
				StepID:      "route",
				EvaluatedAt: at,
				Body: automations.ChooseDecision{
					Result: automations.ChooseFallback{
						Arm:         automations.ChooseNoMatch,
						Evaluations: []automations.ChooseEvaluation{{BranchID: "alt", Evaluation: falseEval}},
					},
				},
			},
			"succeeded",
		},
		{
			"choose-default",
			automations.StepKindChoose,
			automations.BranchDecision{
				StepID:      "route",
				EvaluatedAt: at,
				Body: automations.ChooseDecision{
					Result: automations.ChooseFallback{
						Arm:         automations.ChooseDefault,
						Evaluations: []automations.ChooseEvaluation{{BranchID: "alt", Evaluation: falseEval}},
					},
				},
			},
			"succeeded",
		},
		{
			"choose-unknown",
			automations.StepKindChoose,
			automations.BranchDecision{
				StepID:      "route",
				EvaluatedAt: at,
				Body: automations.ChooseDecision{
					Result: automations.ChooseUnknown{
						Evaluations: []automations.ChooseEvaluation{{BranchID: "alt", Evaluation: unknownEval}},
					},
				},
			},
			"failed",
		},
		{
			"choose-error",
			automations.StepKindChoose,
			automations.BranchDecision{
				StepID:      "route",
				EvaluatedAt: at,
				Body: automations.ChooseDecision{
					Result: automations.ChooseError{
						FailureCode: "branch_state_read_failed",
						Evaluations: []automations.ChooseEvaluation{},
					},
				},
			},
			"failed",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assertBranchExecutionRoundTrip(t, tc.decision, tc.kind, tc.phase)
		})
	}
}

func assertBranchExecutionRoundTrip(
	t *testing.T,
	decision automations.BranchDecision,
	kind automations.StepKind,
	phase string,
) {
	t.Helper()
	env, err := automations.EncodeStepExecutionDetails(automations.BranchExecutionDetails{Decision: decision})
	if err != nil {
		t.Fatal(err)
	}
	if env.Kind != kind || env.Phase != phase || env.CompletedAt == nil ||
		!env.StartedAt.Equal(*env.CompletedAt) {
		t.Fatalf("bad envelope: %#v", env)
	}
	var payload map[string]json.RawMessage
	if err = json.Unmarshal(env.EvidenceJSON, &payload); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"step_id", "position", "kind", "evaluated_at"} {
		if _, ok := payload[key]; ok {
			t.Fatalf("payload duplicated %s", key)
		}
	}
	var outcome string
	if err = json.Unmarshal(payload["outcome"], &outcome); err != nil || outcome != string(decision.Outcome()) {
		t.Fatalf("outcome=%q err=%v want=%q", outcome, err, decision.Outcome())
	}
	got, err := automations.DecodeStepExecutionDetails(decision.StepID, env)
	if err != nil {
		t.Fatal(err)
	}
	decoded := got.(automations.BranchExecutionDetails).Decision
	if decoded.StepID != decision.StepID || decoded.Kind() != kind || decoded.Outcome() != decision.Outcome() {
		t.Fatalf("decision changed: %#v", decoded)
	}
}

func TestStepExecutionCodecRejectsInvalidShapes(t *testing.T) {
	t.Parallel()
	at := time.Now().UTC()
	bad := time.Time{}
	cases := []struct {
		name    string
		details automations.StepExecutionDetails
	}{
		{"delay-zero-time", automations.DelayExecutionDetails{StartedAt: bad, State: automations.DelayRunning{}}},
		{
			"command-invalid-reservation-running",
			automations.CommandExecutionDetails{
				StartedAt: at,
				State:     automations.CommandRunning{Reservation: automations.CommandReservation{CommandID: "bad"}},
			},
		},
		{
			"command-success-no-verified-link",
			automations.CommandExecutionDetails{
				StartedAt: at,
				State: automations.CommandSucceeded{CompletedAt: at, Reservation: automations.CommandReservation{
					CommandID:     devices.CommandID("cmd_018f47c2-7b3d-7abc-8abc-123456789abc"),
					CorrelationID: devices.CorrelationID("cor_018f47c2-7b3d-7abc-8abc-123456789abc"),
				}, Outcome: automations.SatisfiedCommand{VerifiedCommandID: ""}},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := automations.EncodeStepExecutionDetails(
				tc.details,
			); !errors.Is(
				err,
				automations.ErrInvalidAutomation,
			) {
				t.Fatalf("encode error = %v, want ErrInvalidAutomation", err)
			}
		})
	}
	good := automations.StepExecutionEnvelope{
		Kind:         automations.StepKindDelay,
		Phase:        "running",
		StartedAt:    at,
		EvidenceJSON: json.RawMessage(`{}`),
	}
	for name, mutate := range map[string]func(*automations.StepExecutionEnvelope){
		"bad-phase":     func(e *automations.StepExecutionEnvelope) { e.Phase = "failed"; e.CompletedAt = &at },
		"unknown-field": func(e *automations.StepExecutionEnvelope) { e.EvidenceJSON = json.RawMessage(`{"extra":1}`) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := good
			mutate(&e)
			if _, err := automations.DecodeStepExecutionDetails(
				"delay",
				e,
			); !errors.Is(
				err,
				automations.ErrInvalidAutomation,
			) {
				t.Fatalf("decode error = %v, want ErrInvalidAutomation", err)
			}
		})
	}
}
