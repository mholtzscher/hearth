//go:build integration

package mcpapi_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func previewTriggerArguments(t *testing.T) map[string]any {
	t.Helper()
	var trigger map[string]any
	if err := json.Unmarshal([]byte(`{"id":"held","kind":"held_state","entity_id":"`+
		previewEntityID+`","comparisons":[{"value_pointer":"","operator":"eq","operand":true}],"for_seconds":60}`), &trigger); err != nil {
		t.Fatal(err)
	}
	return map[string]any{"trigger": trigger}
}

const previewEntityID = "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab"

func TestMCPPreviewAutomationTriggerContract(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	stub := newRecordingAutomations()
	stub.preview = automations.TriggerPreview{
		Range:        devices.HistoryRange{From: started.Add(-time.Hour), To: started},
		EvidenceFrom: started.Add(-30 * time.Minute), MatchCount: 1,
		Matches: []automations.TriggerPreviewMatch{{
			StartedAt: started.Add(-10 * time.Minute), DueAt: started.Add(-9 * time.Minute),
			Evidence: json.RawMessage("true"),
		}},
		Quantity: &devices.QuantityMetadata{Unit: "1"},
	}
	session := connectAutomationMCP(t, stub)
	result := callAutomationTool(t, session, "preview_automation_trigger", previewTriggerArguments(t))
	if result.IsError {
		t.Fatalf("preview tool failed: %#v", result.StructuredContent)
	}
	body := decodeStructuredInto[struct {
		MatchCount int  `json:"match_count"`
		Truncated  bool `json:"truncated"`
		Quantity   struct {
			Unit string `json:"unit"`
		} `json:"quantity"`
		Matches []struct {
			Evidence json.RawMessage `json:"evidence"`
		} `json:"matches"`
	}](t, result)
	if body.MatchCount != 1 || body.Truncated || len(body.Matches) != 1 ||
		string(body.Matches[0].Evidence) != "true" || body.Quantity.Unit != "1" {
		t.Fatalf("preview result = %#v", body)
	}
	if len(stub.previewCalls) != 1 {
		t.Fatalf("preview calls = %d", len(stub.previewCalls))
	}
}

func TestMCPPreviewAutomationTriggerProblems(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		err  error
		code string
	}{
		{"non-hold", automations.ErrPreviewUnsupportedTriggerKind, "unsupported_trigger_kind"},
		{"uncatalogued field", automations.ErrPreviewUnsupportedField, "unsupported_field"},
		{"numeric eq", automations.ErrPreviewUnsupportedComparison, "unsupported_comparison"},
		{"invalid range", automations.ErrPreviewInvalidRange, "invalid_range"},
		{"query limit", automations.ErrPreviewQueryLimit, "query_limit"},
		{"missing entity", devices.ErrEntityNotFound, "entity_not_found"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			stub := newRecordingAutomations()
			stub.previewErr = test.err
			session := connectAutomationMCP(t, stub)
			result := callAutomationTool(t, session, "preview_automation_trigger", previewTriggerArguments(t))
			var failure struct {
				Code string `json:"failure_code"`
			}
			if err := json.Unmarshal([]byte(toolErrorText(t, result)), &failure); err != nil {
				t.Fatal(err)
			}
			if failure.Code != test.code {
				t.Fatalf("tool error = %#v, want %q", failure, test.code)
			}
		})
	}
}
