package automations_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestExecutionSchemaLifecycleAndBranchEvidence(t *testing.T) {
	t.Parallel()
	compiler := historySchemaCompiler(t)
	schema, err := compiler.Compile("urn:hearth:schema:automation-history:v1#/$defs/execution")
	if err != nil {
		t.Fatal(err)
	}
	const at = "2026-10-04T10:00:00Z"
	const commandID = "cmd_018f47c2-7b3d-7abc-8abc-123456789abc"
	const correlationID = "cor_018f47c2-7b3d-7abc-8abc-123456789abc"
	const evaluation = `{"evaluated_at":"` + at + `","result":"false","nodes":[{"id":"match","kind":"trigger","result":"false","matched_trigger_ids":[]}]}`
	for _, test := range []struct {
		name  string
		value string
		valid bool
	}{
		{
			name:  "succeeded command requires completion",
			value: `{"step_id":"send","sequence":0,"kind":"command","phase":"succeeded","started_at":"` + at + `","evidence":{"command_id":"` + commandID + `","correlation_id":"` + correlationID + `","verified_command_id":"` + commandID + `","command_outcome":"satisfied"}}`,
		},
		{
			name:  "succeeded command requires verified link",
			value: `{"step_id":"send","sequence":0,"kind":"command","phase":"succeeded","started_at":"` + at + `","completed_at":"` + at + `","evidence":{"command_id":"` + commandID + `","correlation_id":"` + correlationID + `","command_outcome":"satisfied"}}`,
		},
		{
			name:  "canonical succeeded command",
			value: `{"step_id":"send","sequence":0,"kind":"command","phase":"succeeded","started_at":"` + at + `","completed_at":"` + at + `","evidence":{"command_id":"` + commandID + `","correlation_id":"` + correlationID + `","verified_command_id":"` + commandID + `","command_outcome":"satisfied"}}`,
			valid: true,
		},
		{
			name:  "branch cannot be running",
			value: `{"step_id":"route","sequence":0,"kind":"if","phase":"running","started_at":"` + at + `","evidence":{"outcome":"else","evaluations":[{"evaluation":` + evaluation + `}]}}`,
		},
		{
			name:  "if rejects selected branch id",
			value: `{"step_id":"route","sequence":0,"kind":"if","phase":"succeeded","started_at":"` + at + `","completed_at":"` + at + `","evidence":{"outcome":"else","selected_branch_id":"other","evaluations":[{"evaluation":` + evaluation + `}]}}`,
		},
		{
			name:  "choose rejects malformed selected id",
			value: `{"step_id":"route","sequence":0,"kind":"choose","phase":"succeeded","started_at":"` + at + `","completed_at":"` + at + `","evidence":{"outcome":"branch","selected_branch_id":"not valid","evaluations":[{"branch_id":"other","evaluation":{"evaluated_at":"` + at + `","result":"true","nodes":[{"id":"match","kind":"trigger","result":"true","matched_trigger_ids":["button"]}]}}]}}`,
		},
		{
			name:  "then outcome requires true evaluation",
			value: `{"step_id":"route","sequence":0,"kind":"if","phase":"succeeded","started_at":"` + at + `","completed_at":"` + at + `","evidence":{"outcome":"then","evaluations":[{"evaluation":` + evaluation + `}]}}`,
		},
		{
			name:  "choose branch requires true evaluation",
			value: `{"step_id":"route","sequence":0,"kind":"choose","phase":"succeeded","started_at":"` + at + `","completed_at":"` + at + `","evidence":{"outcome":"branch","selected_branch_id":"other","evaluations":[{"branch_id":"other","evaluation":` + evaluation + `}]}}`,
		},
		{
			name:  "unknown branch outcome cannot succeed",
			value: `{"step_id":"route","sequence":0,"kind":"choose","phase":"succeeded","started_at":"` + at + `","completed_at":"` + at + `","evidence":{"outcome":"unknown","failure_code":"branch_condition_unknown","evaluations":[{"branch_id":"other","evaluation":{"evaluated_at":"` + at + `","result":"unknown","nodes":[{"id":"state","kind":"entity_state","result":"unknown","unknown_reason":"entity_missing"}]}}]}}`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			value, decodeErr := jsonschema.UnmarshalJSON(bytes.NewBufferString(test.value))
			if decodeErr != nil {
				t.Fatal(decodeErr)
			}
			if validateErr := schema.Validate(value); (validateErr == nil) != test.valid {
				t.Fatalf("valid = %v, want %v: %v", validateErr == nil, test.valid, validateErr)
			}
		})
	}
}

func TestPublicExecutionEncoderSequenceBounds(t *testing.T) {
	t.Parallel()
	for _, sequence := range []int{-1, 0, 63, 64} {
		raw, err := automations.EncodePublicStepExecution(automations.StepExecution{
			StepID:   "wait",
			Sequence: sequence,
			Details: automations.DelayExecutionDetails{
				StartedAt: time.Date(2026, 10, 4, 10, 0, 0, 0, time.UTC),
				State:     automations.DelayRunning{},
			},
		})
		valid := sequence >= 0 && sequence <= 63
		if (err == nil) != valid {
			t.Fatalf("sequence %d accepted=%t, want %t: %v", sequence, err == nil, valid, err)
		}
		if valid && len(raw) == 0 {
			t.Fatalf("sequence %d produced no execution", sequence)
		}
	}
}

func TestPublicCommandExecutionDistinguishesReservationFromVerification(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 10, 4, 10, 0, 0, 0, time.UTC)
	completed := started.Add(time.Second)
	reservation := automations.CommandReservation{
		CommandID:     "cmd_01890f47-7a6b-7c4d-8e9f-0123456789ac",
		CorrelationID: "cor_01890f47-7a6b-7c4d-8e9f-0123456789ab",
	}
	verified := reservation.CommandID
	for _, test := range []struct {
		name     string
		details  automations.CommandExecutionDetails
		phase    string
		outcome  string
		verified bool
		failure  string
		reserved bool
	}{
		{name: "running reservation", details: automations.CommandExecutionDetails{StartedAt: started, State: automations.CommandRunning{Reservation: reservation}}, phase: "running", reserved: true},
		{name: "satisfied", details: automations.CommandExecutionDetails{StartedAt: started, State: automations.CommandSucceeded{CompletedAt: completed, Reservation: reservation, Outcome: automations.SatisfiedCommand{VerifiedCommandID: verified}}}, phase: "succeeded", outcome: "satisfied", verified: true, reserved: true},
		{name: "dispatched", details: automations.CommandExecutionDetails{StartedAt: started, State: automations.CommandSucceeded{CompletedAt: completed, Reservation: reservation, Outcome: automations.DispatchedCommand{VerifiedCommandID: verified}}}, phase: "succeeded", outcome: "dispatched", verified: true, reserved: true},
		{name: "failed", details: automations.CommandExecutionDetails{StartedAt: started, State: automations.CommandFailed{CompletedAt: completed, Reservation: reservation, FailureCode: "failed", VerifiedCommandID: &verified}}, phase: "failed", verified: true, failure: "failed", reserved: true},
		{name: "interrupted after reservation", details: automations.CommandExecutionDetails{StartedAt: started, State: automations.CommandInterrupted{CompletedAt: completed, Reservation: &reservation, FailureCode: "core_stopping"}}, phase: "interrupted", failure: "core_stopping", reserved: true},
		{name: "interrupted before reservation", details: automations.CommandExecutionDetails{StartedAt: started, State: automations.CommandInterrupted{CompletedAt: completed, FailureCode: "core_stopping"}}, phase: "interrupted", failure: "core_stopping"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			raw, err := automations.EncodePublicStepExecution(automations.StepExecution{
				StepID: "command", Sequence: 0, Details: test.details,
			})
			if err != nil {
				t.Fatal(err)
			}
			evidence := assertCommandExecutionEnvelope(t, raw, test.phase, started, completed)
			var wantReservation *automations.CommandReservation
			if test.reserved {
				wantReservation = &reservation
			}
			assertCommandReservationEvidence(t, evidence, wantReservation)
			assertCommandEvidenceValue(t, evidence, "command_outcome", test.outcome)
			if test.verified {
				assertCommandEvidenceValue(t, evidence, "verified_command_id", string(verified))
			} else {
				assertCommandEvidenceValue(t, evidence, "verified_command_id", "")
			}
			assertCommandEvidenceValue(t, evidence, "reason_code", test.failure)
		})
	}
}

func assertCommandExecutionEnvelope(
	t *testing.T,
	raw []byte,
	phase string,
	started, completed time.Time,
) map[string]json.RawMessage {
	t.Helper()
	var wire struct {
		StepID      string                     `json:"step_id"`
		Sequence    int                        `json:"sequence"`
		Kind        string                     `json:"kind"`
		Phase       string                     `json:"phase"`
		StartedAt   time.Time                  `json:"started_at"`
		CompletedAt *time.Time                 `json:"completed_at"`
		Evidence    map[string]json.RawMessage `json:"evidence"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.StepID != "command" || wire.Sequence != 0 || wire.Kind != "command" || wire.Phase != phase ||
		!wire.StartedAt.Equal(started) {
		t.Fatalf("public execution envelope = %s", raw)
	}
	if (wire.CompletedAt != nil) != (phase != "running") ||
		wire.CompletedAt != nil && !wire.CompletedAt.Equal(completed) {
		t.Fatalf("public completion time = %v", wire.CompletedAt)
	}
	return wire.Evidence
}

func assertCommandReservationEvidence(
	t *testing.T,
	evidence map[string]json.RawMessage,
	reservation *automations.CommandReservation,
) {
	t.Helper()
	for _, private := range []string{"reservation", "reserved_command_id", "reserved_correlation_id", "state"} {
		if _, present := evidence[private]; present {
			t.Errorf("public execution leaked %s: %s", private, evidence[private])
		}
	}
	commandID, correlationID := "", ""
	if reservation != nil {
		commandID, correlationID = string(reservation.CommandID), string(reservation.CorrelationID)
	}
	assertCommandEvidenceValue(t, evidence, "command_id", commandID)
	assertCommandEvidenceValue(t, evidence, "correlation_id", correlationID)
}

func assertCommandEvidenceValue(t *testing.T, evidence map[string]json.RawMessage, key, want string) {
	t.Helper()
	if want == "" {
		if _, present := evidence[key]; present {
			t.Fatalf("invented %s: %s", key, evidence[key])
		}
		return
	}
	var got string
	if err := json.Unmarshal(evidence[key], &got); err != nil || got != want {
		t.Fatalf("evidence %s = %q, want %q: %v", key, got, want, err)
	}
}
