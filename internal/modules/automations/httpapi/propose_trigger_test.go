package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func proposalRequest(t *testing.T) []byte {
	t.Helper()
	body := string(previewBody(t))
	const prefix = `{"trigger":`
	return []byte(prefix + body[len(prefix):len(body)-1] +
		`,"solve":"for_seconds","max_matches":2}`)
}

func TestHTTPProposeTriggerContract(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	trigger := automations.Trigger{ID: "held", Body: automations.HeldStateTrigger{
		EntityID: previewEntityID, ForSeconds: 28800,
		Comparisons: []automations.ObservationComparison{{
			Operator: automations.ComparisonEqual, Operand: json.RawMessage("true"),
		}},
	}}
	stub := previewHTTPAutomations{proposal: automations.TriggerProposal{
		Trigger: trigger,
		Preview: automations.TriggerPreview{
			Range:        devices.HistoryRange{From: started.Add(-time.Hour), To: started},
			EvidenceFrom: started.Add(-30 * time.Minute), MatchCount: 2,
			Matches: []automations.TriggerPreviewMatch{{StartedAt: started, DueAt: started.Add(time.Minute),
				Evidence: json.RawMessage("true")}},
			Quantity: &devices.QuantityMetadata{Unit: "1"},
		},
		Ladder: []automations.TriggerCandidate{
			{Value: json.RawMessage("300"), MatchCount: 12},
			{Value: json.RawMessage("28800"), MatchCount: 2},
		},
	}}
	scenario := newHTTPScenario(t, stub)
	request := httptest.NewRequest(http.MethodPost, "/v1/automations/trigger-proposals",
		bytes.NewReader(proposalRequest(t)))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	scenario.router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("proposal status = %d: %s", response.Code, response.Body.String())
	}
	var body struct {
		Trigger struct {
			Kind       string `json:"kind"`
			ForSeconds int64  `json:"for_seconds"`
		} `json:"trigger"`
		Preview struct {
			MatchCount int `json:"match_count"`
		} `json:"preview"`
		Ladder []struct {
			Value      json.RawMessage `json:"value"`
			MatchCount int             `json:"match_count"`
		} `json:"ladder"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Trigger.Kind != "held_state" || body.Trigger.ForSeconds != 28800 ||
		body.Preview.MatchCount != 2 || len(body.Ladder) != 2 ||
		string(body.Ladder[1].Value) != "28800" {
		t.Fatalf("proposal body = %#v", body)
	}
}

func TestHTTPProposalProblems(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		body   string
		err    error
		status int
		code   string
	}{
		{"malformed body", `{"trigger":`, nil, http.StatusBadRequest, "invalid_query"},
		{"trailing data", string(proposalRequest(t)) + `{}`, nil,
			http.StatusBadRequest, "invalid_query"},
		{"one-sided range", strings.TrimSuffix(string(proposalRequest(t)), "}") +
			`,"range":{"to":"2026-12-01T00:00:00Z"}}`, nil,
			http.StatusUnprocessableEntity, "invalid_range"},
		{"short history", string(proposalRequest(t)), automations.ErrPreviewInsufficientHistory,
			http.StatusUnprocessableEntity, "insufficient_history"},
		{"unsupported solve", string(proposalRequest(t)), automations.ErrPreviewUnsupportedField,
			http.StatusUnprocessableEntity, "unsupported_field"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			scenario := newHTTPScenario(t, previewHTTPAutomations{err: test.err})
			request := httptest.NewRequest(http.MethodPost, "/v1/automations/trigger-proposals",
				strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			scenario.router.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status = %d, want %d: %s", response.Code, test.status, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), `"code":"`+test.code+`"`) {
				t.Fatalf("problem = %s, want %q", response.Body.String(), test.code)
			}
		})
	}
}

func TestHTTPPreviewAndProposalPublishTypedRequests(t *testing.T) {
	t.Parallel()
	scenario := newHTTPScenario(t, previewHTTPAutomations{})
	raw, err := json.Marshal(scenario.api.OpenAPI())
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err = json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	schemas := document["components"].(map[string]any)["schemas"].(map[string]any)
	trigger := schemas["AutomationTrigger"].(map[string]any)
	if len(trigger["oneOf"].([]any)) != 6 {
		t.Fatalf("AutomationTrigger branches = %#v", trigger)
	}
	paths := document["paths"].(map[string]any)
	for _, path := range []string{
		"/v1/automations/trigger-previews", "/v1/automations/trigger-proposals",
	} {
		operation := paths[path].(map[string]any)["post"].(map[string]any)
		body := operation["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)
		properties := body["schema"].(map[string]any)["properties"].(map[string]any)
		member := properties["trigger"].(map[string]any)
		if member["$ref"] != "#/components/schemas/AutomationTrigger" {
			t.Fatalf("%s trigger schema = %#v", path, member)
		}
	}
}
