package automations_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/notifications"
)

// State changes must preserve the established evidence and both envelope timestamps.
func TestExecutionStateWireContract(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	completed := started.Add(-time.Second) // Wall-clock order is not execution order.
	const commandID devices.CommandID = "cmd_018f47c2-7b3d-7abc-8abc-123456789abc"
	const correlationID devices.CorrelationID = "cor_018f47c2-7b3d-7abc-8abc-123456789abc"
	const attemptID notifications.AttemptID = "ntf_018f47c2-7b3d-7abc-8abc-123456789abc"
	const invocationID adapters.InvocationID = "afi_018f47c2-7b3d-7abc-8abc-123456789abc"
	const catalogID adapters.CatalogID = "afc_018f47c2-7b3d-7abc-8abc-123456789abc"
	reservation := automations.CommandReservation{CommandID: commandID, CorrelationID: correlationID}
	const commandReservation = `"command_id":"cmd_018f47c2-7b3d-7abc-8abc-123456789abc","correlation_id":"cor_018f47c2-7b3d-7abc-8abc-123456789abc"`
	const verified = `"verified_command_id":"cmd_018f47c2-7b3d-7abc-8abc-123456789abc"`
	const attempt = `"attempt_id":"ntf_018f47c2-7b3d-7abc-8abc-123456789abc"`
	const invocation = `"invocation_id":"afi_018f47c2-7b3d-7abc-8abc-123456789abc"`
	const catalog = `"catalog_revision":"afc_018f47c2-7b3d-7abc-8abc-123456789abc"`
	t.Run("command failed verified at start", func(t *testing.T) {
		t.Parallel()
		details := automations.CommandExecutionDetails{
			StartedAt: started,
			State: automations.CommandFailed{
				CompletedAt:       started,
				Reservation:       reservation,
				VerifiedCommandID: new(commandID),
				FailureCode:       "internal_error",
			},
		}
		assertExecutionStateWireContract(t, automations.StepKindCommand, details, "failed",
			`{`+commandReservation+`,`+verified+`,"reason_code":"internal_error"}`, started, started)
	})
	for _, test := range []struct {
		name     string
		kind     automations.StepKind
		details  automations.StepExecutionDetails
		phase    string
		evidence string
	}{
		{"command running", automations.StepKindCommand, automations.CommandExecutionDetails{StartedAt: started, State: automations.CommandRunning{Reservation: reservation}}, "running", `{` + commandReservation + `}`},
		{"command satisfied", automations.StepKindCommand, automations.CommandExecutionDetails{StartedAt: started, State: automations.CommandSucceeded{CompletedAt: completed, Reservation: reservation, Outcome: automations.SatisfiedCommand{VerifiedCommandID: commandID}}}, "succeeded", `{` + commandReservation + `,` + verified + `,"command_outcome":"satisfied"}`},
		{"command dispatched", automations.StepKindCommand, automations.CommandExecutionDetails{StartedAt: started, State: automations.CommandSucceeded{CompletedAt: completed, Reservation: reservation, Outcome: automations.DispatchedCommand{VerifiedCommandID: commandID}}}, "succeeded", `{` + commandReservation + `,` + verified + `,"command_outcome":"dispatched"}`},
		{"command failed", automations.StepKindCommand, automations.CommandExecutionDetails{StartedAt: started, State: automations.CommandFailed{CompletedAt: completed, Reservation: reservation, FailureCode: "provider_error"}}, "failed", `{` + commandReservation + `,"reason_code":"provider_error"}`},
		{"command interrupted", automations.StepKindCommand, automations.CommandExecutionDetails{StartedAt: started, State: automations.CommandInterrupted{CompletedAt: completed, Reservation: &reservation, VerifiedCommandID: new(commandID), FailureCode: "executor_fault"}}, "interrupted", `{` + commandReservation + `,` + verified + `,"reason_code":"executor_fault"}`},
		{"command unreserved", automations.StepKindCommand, automations.CommandExecutionDetails{StartedAt: started, State: automations.CommandInterrupted{CompletedAt: completed, FailureCode: "core_stopping"}}, "interrupted", `{"reason_code":"core_stopping"}`},
		{"delay running", automations.StepKindDelay, automations.DelayExecutionDetails{StartedAt: started, State: automations.DelayRunning{}}, "running", `{}`},
		{"delay succeeded", automations.StepKindDelay, automations.DelayExecutionDetails{StartedAt: started, State: automations.DelaySucceeded{CompletedAt: completed}}, "succeeded", `{}`},
		{"delay interrupted", automations.StepKindDelay, automations.DelayExecutionDetails{StartedAt: started, State: automations.DelayInterrupted{CompletedAt: completed, FailureCode: "core_restarted"}}, "interrupted", `{"reason_code":"core_restarted"}`},
		{"notification running", automations.StepKindNotification, automations.NotificationExecutionDetails{StartedAt: started, AttemptID: attemptID, State: automations.NotificationRunning{}}, "running", `{` + attempt + `}`},
		{"notification accepted", automations.StepKindNotification, automations.NotificationExecutionDetails{StartedAt: started, AttemptID: attemptID, State: automations.NotificationSucceeded{CompletedAt: completed}}, "succeeded", `{` + attempt + `,"outcome":"accepted"}`},
		{"notification admission rejected", automations.StepKindNotification, automations.NotificationExecutionDetails{StartedAt: started, AttemptID: attemptID, State: automations.NotificationFailed{CompletedAt: completed, Evidence: automations.NotificationAdmissionRejected{ReasonCode: "destination_not_found"}}}, "failed", `{` + attempt + `,"reason_code":"destination_not_found"}`},
		{"notification attempt rejected", automations.StepKindNotification, automations.NotificationExecutionDetails{StartedAt: started, AttemptID: attemptID, State: automations.NotificationFailed{CompletedAt: completed, Evidence: automations.NotificationAttemptFailed{Outcome: notifications.Rejected, ReasonCode: "provider_rejected"}}}, "failed", `{` + attempt + `,"outcome":"rejected","reason_code":"provider_rejected"}`},
		{"notification unknown", automations.StepKindNotification, automations.NotificationExecutionDetails{StartedAt: started, AttemptID: attemptID, State: automations.NotificationFailed{CompletedAt: completed, Evidence: automations.NotificationAttemptFailed{Outcome: notifications.Unknown, ReasonCode: "outcome_timeout"}}}, "failed", `{` + attempt + `,"outcome":"unknown","reason_code":"outcome_timeout"}`},
		{"notification interrupted", automations.StepKindNotification, automations.NotificationExecutionDetails{StartedAt: started, AttemptID: attemptID, State: automations.NotificationInterrupted{CompletedAt: completed, ReasonCode: "executor_fault"}}, "interrupted", `{` + attempt + `,"reason_code":"executor_fault"}`},
		{"notification restarted", automations.StepKindNotification, automations.NotificationExecutionDetails{StartedAt: started, AttemptID: attemptID, State: automations.NotificationInterrupted{CompletedAt: completed, ReasonCode: "core_restarted"}}, "interrupted", `{` + attempt + `,"reason_code":"core_restarted"}`},
		{"function running", automations.StepKindFunction, automations.FunctionExecutionDetails{StartedAt: started, InvocationID: invocationID, State: automations.FunctionRunning{}}, "running", `{` + invocation + `}`},
		{"function succeeded", automations.StepKindFunction, automations.FunctionExecutionDetails{StartedAt: started, InvocationID: invocationID, State: automations.FunctionSucceeded{CompletedAt: completed, CatalogRevision: catalogID}}, "succeeded", `{` + invocation + `,` + catalog + `,"invocation_outcome":"succeeded"}`},
		{"function admission rejected", automations.StepKindFunction, automations.FunctionExecutionDetails{StartedAt: started, InvocationID: invocationID, State: automations.FunctionFailed{CompletedAt: completed, Evidence: automations.FunctionAdmissionRejected{ReasonCode: "function_admission_closed"}}}, "failed", `{` + invocation + `,"reason_code":"function_admission_closed"}`},
		{"function adapter missing", automations.StepKindFunction, automations.FunctionExecutionDetails{StartedAt: started, InvocationID: invocationID, State: automations.FunctionFailed{CompletedAt: completed, Evidence: automations.FunctionAdmissionRejected{ReasonCode: "adapter_not_found"}}}, "failed", `{` + invocation + `,"reason_code":"adapter_not_found"}`},
		{"function invocation failed", automations.StepKindFunction, automations.FunctionExecutionDetails{StartedAt: started, InvocationID: invocationID, State: automations.FunctionFailed{CompletedAt: completed, Evidence: automations.FunctionInvocationFailed{CatalogRevision: catalogID, Outcome: adapters.Unknown{ReasonCode: "outcome_timeout"}}}}, "failed", `{` + invocation + `,` + catalog + `,"invocation_outcome":"unknown","reason_code":"outcome_timeout"}`},
		{"function not_executed", automations.StepKindFunction, automations.FunctionExecutionDetails{StartedAt: started, InvocationID: invocationID, State: automations.FunctionFailed{CompletedAt: completed, Evidence: automations.FunctionInvocationFailed{CatalogRevision: catalogID, Outcome: adapters.NotExecuted{ReasonCode: "not_executed"}}}}, "failed", `{` + invocation + `,` + catalog + `,"invocation_outcome":"not_executed","reason_code":"not_executed"}`},
		{"function failed", automations.StepKindFunction, automations.FunctionExecutionDetails{StartedAt: started, InvocationID: invocationID, State: automations.FunctionFailed{CompletedAt: completed, Evidence: automations.FunctionInvocationFailed{CatalogRevision: catalogID, Outcome: adapters.Failed{ReasonCode: "failure"}}}}, "failed", `{` + invocation + `,` + catalog + `,"invocation_outcome":"failed","reason_code":"failure"}`},
		{"function interrupted", automations.StepKindFunction, automations.FunctionExecutionDetails{StartedAt: started, InvocationID: invocationID, State: automations.FunctionInterrupted{CompletedAt: completed, ReasonCode: "core_restarted"}}, "interrupted", `{` + invocation + `,"reason_code":"core_restarted"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assertExecutionStateWireContract(t, test.kind, test.details, test.phase, test.evidence, started, completed)
		})
	}
}

func assertExecutionStateWireContract(
	t *testing.T,
	kind automations.StepKind,
	details automations.StepExecutionDetails,
	phase, evidence string,
	started, completed time.Time,
) {
	t.Helper()
	if err := details.Validate(); err != nil {
		t.Fatal(err)
	}
	assertExecutionLifecycleProjections(t, details, phase, started, completed)
	assertExecutionRunFailure(t, details, phase, evidence)
	envelope, err := automations.EncodeStepExecutionDetails(details)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Kind != kind || envelope.Phase != phase || !envelope.StartedAt.Equal(started) {
		t.Fatalf("unexpected lifecycle: %+v", envelope)
	}
	if phase == "running" {
		if envelope.CompletedAt != nil {
			t.Fatal("running state invented completion time")
		}
	} else if envelope.CompletedAt == nil || !envelope.CompletedAt.Equal(completed) {
		t.Fatalf("completion time = %v, want %v", envelope.CompletedAt, completed)
	}
	var got, want any
	if err = json.Unmarshal(envelope.EvidenceJSON, &got); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal([]byte(evidence), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("evidence = %s, want %s", envelope.EvidenceJSON, evidence)
	}
	decoded, err := automations.DecodeStepExecutionDetails("step", envelope)
	if err != nil {
		t.Fatal(err)
	}
	reencoded, err := automations.EncodeStepExecutionDetails(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(envelope, reencoded) {
		t.Fatalf("round trip changed lifecycle/evidence: %+v -> %+v", envelope, reencoded)
	}
}

func assertExecutionLifecycleProjections(
	t *testing.T,
	details automations.StepExecutionDetails,
	phase string,
	started, completed time.Time,
) {
	t.Helper()
	if details.Phase() != phase || !details.StartTime().Equal(started) {
		t.Fatalf("kind-owned lifecycle = %s at %v, want %s at %v", details.Phase(), details.StartTime(), phase, started)
	}
	completion := details.CompletionTime()
	if phase == "running" {
		if completion != nil {
			t.Fatal("running projection invented completion time")
		}
	} else if completion == nil || !completion.Equal(completed) {
		t.Fatalf("completion projection = %v, want %v", completion, completed)
	}
}

func assertExecutionRunFailure(t *testing.T, details automations.StepExecutionDetails, phase, evidence string) {
	t.Helper()
	outcome, failed := details.RunFailure()
	if phase == "running" || phase == "succeeded" {
		if failed || outcome != nil {
			t.Fatalf("successful/running execution invented a Run failure: %v", outcome)
		}
		return
	}
	// The expected reason comes from the literal wire fixture, not the encoder.
	var expected struct {
		ReasonCode string `json:"reason_code"`
	}
	if err := json.Unmarshal([]byte(evidence), &expected); err != nil {
		t.Fatal(err)
	}
	if !failed {
		t.Fatalf("Run failure = %v, want %s with %s", outcome, phase, expected.ReasonCode)
	}
	switch phase {
	case "failed":
		if got, ok := outcome.(automations.FailedRun); !ok || got.FailureCode != expected.ReasonCode {
			t.Fatalf("failed execution projected %v, want FailedRun with %s", outcome, expected.ReasonCode)
		}
	case "interrupted":
		if got, ok := outcome.(automations.InterruptedRun); !ok || got.FailureCode != expected.ReasonCode {
			t.Fatalf("interrupted execution projected %v, want InterruptedRun with %s", outcome, expected.ReasonCode)
		}
	default:
		t.Fatalf("unexpected fixture phase %q", phase)
	}
}

func TestBranchExecutionLifecycleProjections(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		kind    automations.StepKind
		phase   string
		failure string
	}{
		{"selected Choose", automations.StepKindChoose, "succeeded", ""},
		{"unknown If", automations.StepKindIf, "failed", "branch_condition_unknown"},
		{"error If", automations.StepKindIf, "failed", "branch_state_read_failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, decision := branchDecisionFixture(t)
			switch test.name {
			case "unknown If":
				_, decision = stateDecisionFixture(t)
				decision.Body = automations.IfDecision{Result: automations.IfUnknown{
					Evaluation: automations.ConditionEvaluation{EvaluatedAt: decision.EvaluatedAt,
						Result: automations.ConditionUnknown, Nodes: []automations.ConditionNodeResult{
							{
								ID: "state",
								Evidence: automations.UnknownStateEvidence{
									Reason: automations.ConditionUnknownStateMissing,
								},
							},
						}},
				}}
			case "error If":
				decision.Body = automations.IfDecision{Result: automations.IfError{FailureCode: test.failure}}
			}
			details := automations.BranchExecutionDetails{Decision: decision}
			if err := details.Validate(); err != nil {
				t.Fatal(err)
			}
			if details.Kind() != test.kind {
				t.Fatalf("branch kind = %s, want %s", details.Kind(), test.kind)
			}
			assertExecutionLifecycleProjections(t, details, test.phase, decision.EvaluatedAt, decision.EvaluatedAt)
			outcome, failed := details.RunFailure()
			if test.failure == "" {
				if failed || outcome != nil {
					t.Fatalf("successful branch invented a parent failure: %v", outcome)
				}
			} else if got, ok := outcome.(automations.FailedRun); !failed || !ok || got.FailureCode != test.failure {
				t.Fatalf("branch failure = %v, want FailedRun with %s", outcome, test.failure)
			}
		})
	}
}
