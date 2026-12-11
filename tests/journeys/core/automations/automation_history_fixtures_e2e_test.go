//go:build e2e

package automations_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/tests/journeys/coreharness"
)

func createObservationAutomation(
	ctx context.Context,
	t *testing.T,
	httpAddress string,
	entityID string,
) string {
	t.Helper()
	definition := fmt.Sprintf(`{
		"name": "Office light off on activity",
		"enabled": true,
		"triggers": [{"id":"activity","kind":"observation","entity_id":%q,
			"dispositions":["applied"],
			"comparisons":[{"value_pointer":"","operator":"eq","operand":true}]}],
		"steps": [{"kind":"command", "id":"turn_off","entity_id":%q,"operation":"set","parameters":{"value":false}}]
	}`, entityID, entityID)
	response := sliceRequest(ctx, t, http.MethodPost, httpAddress, "/v1/automations",
		bytes.NewBufferString(definition))
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("create automation status = %d, body = %s",
			response.StatusCode, readSliceBody(t, response))
	}
	var created struct {
		ID         string `json:"id"`
		Definition struct {
			Name string `json:"name"`
		} `json:"definition"`
	}
	if err := json.NewDecoder(response.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Definition.Name == "" {
		t.Fatalf("created automation = %#v", created)
	}
	return created.ID
}

func waitForAutomationRun(ctx context.Context, t *testing.T, httpAddress, automationID string) string {
	t.Helper()
	var entryID string
	coreharness.Eventually(t, 20*time.Second, func() (bool, error) {
		response := sliceRequest(ctx,
			t, http.MethodGet, httpAddress, "/v1/automations/"+automationID+"/history", nil)
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return false, fmt.Errorf("history status = %d", response.StatusCode)
		}
		var page struct {
			Items []struct {
				ID     string `json:"id"`
				Kind   string `json:"kind"`
				Status string `json:"status"`
			} `json:"items"`
		}
		if err := json.NewDecoder(response.Body).Decode(&page); err != nil {
			return false, err
		}
		for _, item := range page.Items {
			if item.Kind == "run" && item.Status != "running" {
				entryID = item.ID
				return true, nil
			}
		}
		return false, nil
	})
	if entryID == "" {
		t.Fatal("automation run never reached a terminal status")
	}
	return entryID
}

func assertAutomationRunCommandLink(
	ctx context.Context,
	t *testing.T,
	httpAddress, automationID, runID, powerEntityID, observationID string,
) {
	t.Helper()
	response := sliceRequest(ctx, t, http.MethodGet, httpAddress,
		"/v1/automations/"+automationID+"/history/"+runID, nil)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("history entry status = %d, body = %s",
			response.StatusCode, readSliceBody(t, response))
	}
	var entry struct {
		Kind string `json:"kind"`
		Run  *struct {
			Status            string   `json:"status"`
			MatchedTriggerIDs []string `json:"matched_trigger_ids"`
			Cause             struct {
				Kind string `json:"kind"`
				Fact *struct {
					Family        string `json:"family"`
					Disposition   string `json:"disposition"`
					ObservationID string `json:"observation_id"`
				} `json:"fact"`
			} `json:"cause"`
			Executions []branchingExecution `json:"executions"`
		} `json:"run"`
	}
	if err := json.NewDecoder(response.Body).Decode(&entry); err != nil {
		t.Fatal(err)
	}
	if entry.Kind != "run" || entry.Run == nil {
		t.Fatalf("history entry = %#v", entry)
	}
	if entry.Run.Cause.Kind != "device_fact" || entry.Run.Status != "succeeded" {
		t.Fatalf("run cause/status = %q/%q", entry.Run.Cause.Kind, entry.Run.Status)
	}
	if len(entry.Run.MatchedTriggerIDs) != 1 || entry.Run.MatchedTriggerIDs[0] != "activity" {
		t.Fatalf("matched trigger IDs = %v", entry.Run.MatchedTriggerIDs)
	}
	if entry.Run.Cause.Fact == nil || entry.Run.Cause.Fact.Family != "observation" ||
		entry.Run.Cause.Fact.Disposition != "applied" || entry.Run.Cause.Fact.ObservationID != observationID {
		t.Fatalf("fact evidence = %#v", entry.Run.Cause.Fact)
	}
	commandID := requireVerifiedCommandLink(t, entry.Run.Executions, "turn_off")
	assertTerminalLinkedCommand(ctx, t, httpAddress, commandID, powerEntityID, false)
}

func assertTerminalLinkedCommand(
	ctx context.Context,
	t *testing.T,
	httpAddress, commandID, entityID string,
	value bool,
) {
	t.Helper()
	response := sliceRequest(ctx, t, http.MethodGet, httpAddress, "/v1/commands/"+commandID, nil)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("command read status = %d, body = %s",
			response.StatusCode, readSliceBody(t, response))
	}
	var command struct {
		EntityID    string         `json:"entity_id"`
		Operation   string         `json:"operation"`
		Parameters  map[string]any `json:"parameters"`
		Status      string         `json:"status"`
		CompletedAt *string        `json:"completed_at"`
	}
	if err := json.NewDecoder(response.Body).Decode(&command); err != nil {
		t.Fatal(err)
	}
	if command.Status != "satisfied" || command.CompletedAt == nil {
		t.Fatalf("linked command status/completion = %q/%v, want a terminal satisfied Command",
			command.Status, command.CompletedAt)
	}
	if command.EntityID != entityID || command.Operation != "set" {
		t.Fatalf("linked command entity/operation = %q/%q", command.EntityID, command.Operation)
	}
	if got, ok := command.Parameters["value"].(bool); !ok || got != value {
		t.Fatalf("linked command parameters = %#v, want value %t", command.Parameters, value)
	}
}

func assertBranchingTriggerEvidence(
	t *testing.T,
	run branchingHistoryRun,
	source string,
	matched, intersection []string,
) {
	t.Helper()
	decisions := branchingDecisions(t, run)
	if run.Cause.Kind != source || !slices.Equal(run.MatchedTriggerIDs, matched) || len(decisions) != 1 {
		t.Fatalf("trigger provenance = %#v", run)
	}
	decision := decisions[0]
	if decision.evidence.Outcome != "then" || len(decision.evidence.Evaluations) != 1 ||
		len(decision.evidence.Evaluations[0].Evaluation.Nodes) != 1 {
		t.Fatalf("trigger decision = %#v", decision)
	}
	node := decision.evidence.Evaluations[0].Evaluation.Nodes[0]
	if node.Kind != "trigger" || node.MatchedTriggerIDs == nil ||
		!slices.Equal(*node.MatchedTriggerIDs, intersection) ||
		node.SelectedValue != nil {
		t.Fatalf("trigger evidence = %#v", node)
	}
}
