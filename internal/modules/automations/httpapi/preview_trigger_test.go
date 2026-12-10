package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationsapi "github.com/mholtzscher/hearth/internal/modules/automations/httpapi"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

type previewHTTPAutomations struct {
	automationsapi.Automations

	preview  automations.TriggerPreview
	proposal automations.TriggerProposal
	err      error
}

func (stub previewHTTPAutomations) PreviewTrigger(
	context.Context, automations.TriggerPreviewInput,
) (automations.TriggerPreview, error) {
	return stub.preview, stub.err
}

func (stub previewHTTPAutomations) ProposeTrigger(
	context.Context, automations.TriggerProposalInput,
) (automations.TriggerProposal, error) {
	return stub.proposal, stub.err
}

func previewBody(t *testing.T) []byte {
	t.Helper()
	return []byte(`{"trigger":{"id":"held","kind":"held_state","entity_id":"` +
		previewEntityID + `","comparisons":[{"value_pointer":"","operator":"eq","operand":true}],"for_seconds":60}}`)
}

const previewEntityID = "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab"

const triggerPreviewRequestLimitForTest = 131073

func TestHTTPPreviewTriggerContract(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	stub := previewHTTPAutomations{preview: automations.TriggerPreview{
		Range:        devices.HistoryRange{From: started.Add(-time.Hour), To: started},
		EvidenceFrom: started.Add(-30 * time.Minute), MatchCount: 1,
		Matches: []automations.TriggerPreviewMatch{{
			StartedAt: started.Add(-10 * time.Minute), DueAt: started.Add(-9 * time.Minute),
			Evidence: json.RawMessage("true"),
		}},
		Quantity: &devices.QuantityMetadata{Unit: "1"},
	}}
	scenario := newHTTPScenario(t, stub)
	request := httptest.NewRequest(http.MethodPost, "/v1/automations/trigger-previews",
		bytes.NewReader(previewBody(t)))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	scenario.router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("preview status = %d: %s", response.Code, response.Body.String())
	}
	var body struct {
		MatchCount int  `json:"match_count"`
		Truncated  bool `json:"truncated"`
		Quantity   struct {
			Unit string `json:"unit"`
		} `json:"quantity"`
		Matches []struct {
			StartedAt time.Time       `json:"started_at"`
			DueAt     time.Time       `json:"due_at"`
			Evidence  json.RawMessage `json:"evidence"`
		} `json:"matches"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.MatchCount != 1 || body.Truncated || len(body.Matches) != 1 ||
		string(body.Matches[0].Evidence) != "true" || body.Quantity.Unit != "1" {
		t.Fatalf("preview body = %#v", body)
	}
}

func TestHTTPPreviewTriggerOmitsEvidenceFromWithoutEvidence(t *testing.T) {
	t.Parallel()
	to := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	stub := previewHTTPAutomations{preview: automations.TriggerPreview{
		Range: devices.HistoryRange{From: to.Add(-time.Hour), To: to},
	}}
	scenario := newHTTPScenario(t, stub)
	request := httptest.NewRequest(http.MethodPost, "/v1/automations/trigger-previews",
		bytes.NewReader(previewBody(t)))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	scenario.router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("preview status = %d: %s", response.Code, response.Body.String())
	}
	var body map[string]json.RawMessage
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if evidenceFrom, present := body["evidence_from"]; present {
		t.Fatalf("evidence_from = %s, want absent when no evidence was retained", evidenceFrom)
	}
	if string(body["match_count"]) != "0" || string(body["matches"]) != "[]" {
		t.Fatalf("preview body = %v", body)
	}
}

func TestHTTPPreviewTriggerProblems(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		body   string
		err    error
		status int
		code   string
	}{
		{"malformed shape", `{"trigger":{},"extra":true}`, nil, http.StatusBadRequest, "invalid_query"},
		{"malformed JSON", `{"trigger":`, nil, http.StatusBadRequest, "invalid_query"},
		{"trailing data", string(previewBody(t)) + `{}`, nil, http.StatusBadRequest, "invalid_query"},
		{"one-sided range", strings.TrimSuffix(string(previewBody(t)), "}") +
			`,"range":{"from":"2026-12-01T00:00:00Z"}}`, nil,
			http.StatusUnprocessableEntity, "invalid_range"},
		{"invalid trigger", `{"trigger":{"kind":"held_state"}}`, nil, http.StatusUnprocessableEntity, "invalid_trigger"},
		{"non-hold", string(previewBody(t)), automations.ErrPreviewUnsupportedTriggerKind,
			http.StatusUnprocessableEntity, "unsupported_trigger_kind"},
		{"uncatalogued field", string(previewBody(t)), automations.ErrPreviewUnsupportedField,
			http.StatusUnprocessableEntity, "unsupported_field"},
		{"numeric eq", string(previewBody(t)), automations.ErrPreviewUnsupportedComparison,
			http.StatusUnprocessableEntity, "unsupported_comparison"},
		{"invalid range", string(previewBody(t)), automations.ErrPreviewInvalidRange,
			http.StatusUnprocessableEntity, "invalid_range"},
		{"query limit", string(previewBody(t)), automations.ErrPreviewQueryLimit,
			http.StatusUnprocessableEntity, "query_limit"},
		{"missing entity", string(previewBody(t)), devices.ErrEntityNotFound,
			http.StatusNotFound, "entity_not_found"},
		{"unexpected failure", string(previewBody(t)), errors.New("boom"),
			http.StatusInternalServerError, "internal_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			scenario := newHTTPScenario(t, previewHTTPAutomations{err: test.err})
			request := httptest.NewRequest(http.MethodPost, "/v1/automations/trigger-previews",
				strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			scenario.router.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status = %d, want %d: %s", response.Code, test.status, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), `"code":"`+test.code+`"`) {
				t.Fatalf("problem = %s, want code %q", response.Body.String(), test.code)
			}
		})
	}
}

func TestHTTPPreviewAndProposalRejectOversizeBodies(t *testing.T) {
	t.Parallel()
	scenario := newHTTPScenario(t, previewHTTPAutomations{})
	body := strings.Repeat(" ", triggerPreviewRequestLimitForTest)
	for _, path := range []string{
		"/v1/automations/trigger-previews", "/v1/automations/trigger-proposals",
	} {
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		scenario.router.ServeHTTP(response, request)
		if response.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s status = %d, want 413", path, response.Code)
		}
	}
}
