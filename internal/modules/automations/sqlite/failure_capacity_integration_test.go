//go:build integration

package sqlite_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// Complete diagnostics survive persistence, including a large Choose prefix.
//
//nolint:gocognit // The two concrete boundary regressions share admission, atomic failure and complete-diagnostic oracles.
func TestValueFailureCapacityRetainsCompleteDiagnostics(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"escaped State pointer", "Choose prefix"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			db := openAutomationDatabase(t)
			repo := newAutomationRepository(t, db)
			at := time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC)
			definition := validDomainDefinition(t)
			var evidence automations.InitialStepEvidence
			var wantState automations.StateReadFailure
			if kind == "escaped State pointer" {
				entity := newEntityID(t)
				pointer := "/" + strings.Repeat("\x01", 255)
				definition.Steps = []automations.Step{{ID: "failed", Body: automations.ReadStateStep{
					EntityID: entity, Pointer: pointer, OnUnusable: automations.ReadStateFail,
				}}}
				wantState = automations.StateReadFailure{
					EntityID:       entity,
					Pointer:        pointer,
					ReadAt:         at,
					UnusableReason: automations.ConditionUnknownEntityMissing,
				}
				state := wantState
				evidence = automations.ValueResolutionFailed{Kind: automations.StepKindReadState, At: at,
					Failure: automations.ValueFailure{FailureCode: "read_state_unusable", State: &state},
				}
			} else {
				entity := newEntityID(t)
				observation := automations.ObservationEvidence{
					ObservationID: devices.ObservationID(newObservationIDString(t)),
					ObservedAt:    at,
				}
				children := make([]automations.Condition, 63)
				nodes := make([]automations.ConditionNodeResult, 63)
				selected := json.RawMessage(`"` + strings.Repeat("x", 40000) + `"`)
				for i := range children {
					id := automations.ConditionID(fmt.Sprintf("state_%d", i))
					children[i] = automations.Condition{ID: id, Body: automations.EntityStateCondition{
						EntityID: entity, Operator: automations.ComparisonEqual, Operand: json.RawMessage(`""`),
					}}
					nodes[i] = automations.ConditionNodeResult{ID: id, Evidence: automations.KnownStateEvidence{
						Matched: false, Observation: observation, SelectedValue: selected,
					}}
				}
				definition.Steps = []automations.Step{
					{ID: "failed", Body: automations.ChooseStep{Branches: []automations.ChooseBranch{
						{
							ID: "first",
							Conditions: automations.Condition{
								ID:   "all",
								Body: automations.AllCondition{Children: children},
							},
							Steps: []automations.Step{{ID: "wait_a", Body: automations.DelayStep{DurationMS: 1}}},
						},
						{
							ID: "second",
							Conditions: automations.Condition{ID: "bad", Body: automations.ExpressionCondition{
								Value: automations.ValueBinding{
									Body: automations.ExpressionValue{Source: "vars.missing"},
								},
							}},
							Steps: []automations.Step{{ID: "wait_b", Body: automations.DelayStep{DurationMS: 1}}},
						},
					}}},
				}
				evidence = automations.BranchDecided{
					Decision: automations.BranchDecision{
						StepID:      "failed",
						EvaluatedAt: at,
						Body: automations.ChooseDecision{
							Result: automations.ChooseError{
								FailureCode: "expression_missing",
								Evaluations: []automations.ChooseEvaluation{
									{
										BranchID: "first",
										Evaluation: automations.ConditionEvaluation{
											EvaluatedAt: at,
											Result:      automations.ConditionFalse,
											Nodes:       nodes,
										},
									},
								},
							},
						},
					},
					ValueFailure: &automations.ValueFailure{
						ConditionID: "bad",
						FailureCode: "expression_missing",
					},
				}
			}
			record, run := admitStorageRun(t, repo, definition, at)
			reached := automations.StepExecutionRecord{RunID: run.ID, StepID: "failed", Evidence: evidence}
			details, _, err := automations.PrepareStepExecutionDetails(reached)
			if err != nil {
				t.Fatal(err)
			}
			if err = automations.ValidateStepValueOwnershipWithPreparedSnapshot(
				automations.StepExecution{StepID: "failed", Details: details},
				run.Snapshot,
				true,
			); err != nil {
				t.Fatal(err)
			}
			public, err := automations.EncodePublicStepExecution(
				automations.StepExecution{StepID: "failed", Details: details},
			)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "Choose prefix" && len(public) <= 2*1024*1024 {
				t.Fatalf("Choose diagnostic does not exceed 2 MiB: %d bytes", len(public))
			}
			err = repo.RecordStep(t.Context(), reached)
			if err != nil {
				t.Fatalf("valid %s failure (%d bytes) rejected: %v", kind, len(public), err)
			}
			var status, stored string
			if err = db.QueryRow(`SELECT h.run_status,e.evidence_json FROM automation_history h JOIN automation_step_executions e ON e.run_id=h.id WHERE h.id=?`, string(run.ID)).
				Scan(&status, &stored); err != nil {
				t.Fatal(err)
			}
			_, envelope, err := automations.PrepareStepExecutionDetails(reached)
			if err != nil {
				t.Fatal(err)
			}
			if status != "failed" || stored != string(envelope.EvidenceJSON) {
				t.Fatalf("incomplete failure: status=%s", status)
			}
			retained := retainedStorageRun(t, repo, record, run)
			if kind == "Choose prefix" {
				retainedPublic, encodeErr := automations.EncodePublicStepExecution(retained.Executions[0])
				if encodeErr != nil || string(retainedPublic) != string(public) {
					t.Fatalf("Choose diagnostics changed: %v", encodeErr)
				}
			} else {
				got := requireStorageExecution(t, retained, "failed").Details.(automations.ValueFailureExecutionDetails)
				if got.Failure.State == nil || *got.Failure.State != wantState || !got.At.Equal(at) ||
					got.Failure.FailureCode != "read_state_unusable" {
					t.Fatalf("State diagnostics = %#v, want %#v", got.Failure.State, wantState)
				}
			}
		})
	}
}
