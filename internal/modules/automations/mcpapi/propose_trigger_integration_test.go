//go:build integration

package mcpapi_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestMCPProposeAutomationTriggerContract(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	stub := newRecordingAutomations()
	stub.proposal = automations.TriggerProposal{
		Trigger: automations.Trigger{ID: "held", Body: automations.HeldStateTrigger{
			EntityID: previewEntityID, ForSeconds: 28800,
			Comparisons: []automations.ObservationComparison{{
				Operator: automations.ComparisonEqual, Operand: json.RawMessage("true"),
			}},
		}},
		Preview: automations.TriggerPreview{
			Range:        devices.HistoryRange{From: started.Add(-time.Hour), To: started},
			EvidenceFrom: started.Add(-time.Minute), MatchCount: 2,
			Matches: []automations.TriggerPreviewMatch{{StartedAt: started, DueAt: started.Add(time.Minute),
				Evidence: json.RawMessage("true")}},
		},
		Ladder: []automations.TriggerCandidate{
			{Value: json.RawMessage("300"), MatchCount: 12},
			{Value: json.RawMessage("28800"), MatchCount: 2},
		},
	}
	session := connectAutomationMCP(t, stub)
	arguments := previewTriggerArguments(t)
	arguments["solve"] = "for_seconds"
	arguments["max_matches"] = 2
	result := callAutomationTool(t, session, "propose_automation_trigger", arguments)
	if result.IsError {
		t.Fatalf("proposal tool failed: %#v", result.StructuredContent)
	}
	body := decodeStructuredInto[struct {
		Trigger struct {
			ForSeconds int64 `json:"for_seconds"`
		} `json:"trigger"`
		Preview struct {
			MatchCount int `json:"match_count"`
		} `json:"preview"`
		Ladder []struct {
			Value      json.RawMessage `json:"value"`
			MatchCount int             `json:"match_count"`
		} `json:"ladder"`
	}](t, result)
	if body.Trigger.ForSeconds != 28800 || body.Preview.MatchCount != 2 ||
		len(body.Ladder) != 2 || string(body.Ladder[1].Value) != "28800" {
		t.Fatalf("proposal result = %#v", body)
	}
	if len(stub.proposalCalls) != 1 || stub.proposalCalls[0].Solve != automations.SolveForSeconds ||
		stub.proposalCalls[0].MaxMatches != 2 {
		t.Fatalf("proposal calls = %#v", stub.proposalCalls)
	}
}

func TestMCPProposeAutomationTriggerProblems(t *testing.T) {
	t.Parallel()
	stub := newRecordingAutomations()
	stub.proposalErr = automations.ErrPreviewInsufficientHistory
	session := connectAutomationMCP(t, stub)
	arguments := previewTriggerArguments(t)
	arguments["solve"] = "for_seconds"
	result := callAutomationTool(t, session, "propose_automation_trigger", arguments)
	var failure struct {
		Code string `json:"failure_code"`
	}
	if err := json.Unmarshal([]byte(toolErrorText(t, result)), &failure); err != nil {
		t.Fatal(err)
	}
	if failure.Code != "insufficient_history" {
		t.Fatalf("tool error = %#v", failure)
	}
}
