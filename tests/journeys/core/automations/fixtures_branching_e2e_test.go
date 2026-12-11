//go:build e2e

package automations_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// conditionsNode is the recursive Condition tree shape the transport returns.
type conditionsNode struct {
	ID       string           `json:"id"`
	Kind     string           `json:"kind"`
	Children []conditionsNode `json:"children"`
	Child    *conditionsNode  `json:"child"`
}

// conditionsDecision mirrors the transport Condition decision. Evaluation is
// present only for the evaluated mode.
type conditionsDecision struct {
	Mode            string              `json:"mode"`
	BypassRequested bool                `json:"bypass_requested"`
	Snapshot        *conditionsNode     `json:"snapshot"`
	Evaluation      *conditionsEvalBody `json:"evaluation"`
}

type conditionsEvalBody struct {
	EvaluatedAt time.Time              `json:"evaluated_at"`
	Result      string                 `json:"result"`
	Nodes       []conditionsNodeResult `json:"nodes"`
}

type conditionsNodeResult struct {
	ID            string          `json:"id"`
	Result        string          `json:"result"`
	UnknownReason *string         `json:"unknown_reason"`
	SelectedValue json.RawMessage `json:"selected_value"`
	ObservationID *string         `json:"observation_id"`
	ObservedAt    *string         `json:"observed_at"`
}

// conditionsRun mirrors the history detail Run body these tests inspect.
type conditionsRun struct {
	ID                string             `json:"id"`
	Cause             conditionsCause    `json:"cause"`
	Status            string             `json:"status"`
	StartedAt         time.Time          `json:"started_at"`
	MatchedTriggerIDs []string           `json:"matched_trigger_ids"`
	ConditionDecision conditionsDecision `json:"condition_decision"`
	Snapshot          struct {
		Conditions *conditionsNode `json:"conditions"`
	} `json:"snapshot"`
	Executions []branchingExecution `json:"executions"`
}

type conditionsCause struct {
	Kind     string           `json:"kind"`
	Fact     *json.RawMessage `json:"fact"`
	Evidence *struct {
		TriggerID string    `json:"trigger_id"`
		StartedAt time.Time `json:"started_at"`
		DueAt     time.Time `json:"due_at"`
	} `json:"evidence"`
}

type branchingHistoryRun struct {
	conditionsRun

	FailureCode *string              `json:"failure_code"`
	Executions  []branchingExecution `json:"executions"`
}

type branchingExecution struct {
	StepID    string          `json:"step_id"`
	Sequence  int             `json:"sequence"`
	Kind      string          `json:"kind"`
	Phase     string          `json:"phase"`
	StartedAt time.Time       `json:"started_at"`
	Evidence  json.RawMessage `json:"evidence"`
}

type branchingEvidence struct {
	Outcome          string  `json:"outcome"`
	SelectedBranchID *string `json:"selected_branch_id"`
	Evaluations      []struct {
		BranchID   *string `json:"branch_id"`
		Evaluation struct {
			EvaluatedAt time.Time `json:"evaluated_at"`
			Result      string    `json:"result"`
			Nodes       []struct {
				ID                string          `json:"id"`
				SelectedValue     json.RawMessage `json:"selected_value"`
				Kind              string          `json:"kind"`
				MatchedTriggerIDs *[]string       `json:"matched_trigger_ids"`
			} `json:"nodes"`
		} `json:"evaluation"`
	} `json:"evaluations"`
	VerifiedCommandID *string `json:"verified_command_id"`
}

func readBranchingRun(t *testing.T, response *http.Response) branchingHistoryRun {
	t.Helper()
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("history = %d: %s", response.StatusCode, readSliceBody(t, response))
	}
	var entry struct {
		Kind string               `json:"kind"`
		Run  *branchingHistoryRun `json:"run"`
	}
	if err := json.NewDecoder(response.Body).Decode(&entry); err != nil {
		t.Fatal(err)
	}
	if entry.Kind != "run" || entry.Run == nil {
		t.Fatalf("history is not a Run: %#v", entry)
	}
	return *entry.Run
}

type branchingDecodedDecision struct {
	execution branchingExecution
	evidence  branchingEvidence
}

func branchingDecisions(t *testing.T, run branchingHistoryRun) []branchingDecodedDecision {
	t.Helper()
	var decisions []branchingDecodedDecision
	for _, execution := range run.Executions {
		if execution.Kind != "if" && execution.Kind != "choose" {
			continue
		}
		var evidence branchingEvidence
		if err := json.Unmarshal(execution.Evidence, &evidence); err != nil {
			t.Fatalf("decode branch execution evidence: %v", err)
		}
		decisions = append(decisions, branchingDecodedDecision{execution: execution, evidence: evidence})
	}
	return decisions
}

func branchingExecutionForStep(
	t *testing.T,
	executions []branchingExecution,
	stepID string,
) (branchingExecution, branchingEvidence, bool) {
	t.Helper()
	for _, execution := range executions {
		if execution.StepID != stepID {
			continue
		}
		var evidence branchingEvidence
		if err := json.Unmarshal(execution.Evidence, &evidence); err != nil {
			t.Fatalf("decode execution %q evidence: %v", stepID, err)
		}
		return execution, evidence, true
	}
	return branchingExecution{}, branchingEvidence{}, false
}

func requireVerifiedCommandLink(t *testing.T, executions []branchingExecution, stepID string) string {
	t.Helper()
	execution, evidence, ok := branchingExecutionForStep(t, executions, stepID)
	if !ok || execution.Kind != "command" || execution.Phase != "succeeded" || evidence.VerifiedCommandID == nil {
		t.Fatalf("command execution %q lacks a verified link: %#v", stepID, execution)
	}
	return *evidence.VerifiedCommandID
}

func requireSingleVerifiedCommandLink(t *testing.T, executions []branchingExecution) string {
	t.Helper()
	var commandID string
	for _, execution := range executions {
		if execution.Kind != "command" {
			continue
		}
		var evidence branchingEvidence
		if err := json.Unmarshal(execution.Evidence, &evidence); err != nil {
			t.Fatalf("decode command execution evidence: %v", err)
		}
		if execution.Phase != "succeeded" || evidence.VerifiedCommandID == nil || commandID != "" {
			t.Fatalf("expected exactly one verified command execution: %#v", executions)
		}
		commandID = *evidence.VerifiedCommandID
	}
	if commandID == "" {
		t.Fatalf("missing verified command execution: %#v", executions)
	}
	return commandID
}
