//go:build integration

package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestRejectedConditionDoesNotCreateAutomation(t *testing.T) {
	t.Parallel()
	router, _ := newAutomationHTTP(t, newAPIDevices())
	body := definitionWithRawConditions(t, `{"id":"root","kind":"all","children":[]}`)
	response := performJSON(router, http.MethodPost, "/v1/automations", body)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("create = %d, want 400: %s", response.Code, response.Body)
	}

	listing := performJSON(router, http.MethodGet, "/v1/automations", "")
	if listing.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", listing.Code, listing.Body)
	}
	var page AutomationCollectionBody
	if err := json.Unmarshal(listing.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("expected empty items array after rejections, got %#v", page.Items)
	}
}

// An unconditioned definition must classify its decision not_configured whether
// or not the caller requested a bypass (the flag is derived from the mode), and
// must never fabricate a Condition snapshot.
func TestManualRunUnconditionedBypassDecisionDTOs(t *testing.T) {
	t.Parallel()
	stub := newAPIDevices()
	router, service := newAutomationHTTP(t, stub)
	created := decodeAutomation(t, performJSON(router, http.MethodPost, "/v1/automations", definitionDocument(t, 1)))

	for _, test := range []struct {
		name string
		body string
	}{
		{"omitted body", ""},
		{"explicit bypass", `{"bypass_conditions":true}`},
	} {
		response := performJSON(router, http.MethodPost, "/v1/automations/"+created.ID+"/runs", test.body)
		if response.Code != http.StatusAccepted {
			t.Fatalf("%s status = %d, want 202: %s", test.name, response.Code, response.Body.String())
		}
		var run AutomationRunBody
		if err := json.Unmarshal(response.Body.Bytes(), &run); err != nil {
			t.Fatal(err)
		}
		decision := run.ConditionDecision
		if decision.Mode != "not_configured" || decision.BypassRequested ||
			decision.Snapshot != nil || decision.Evaluation != nil {
			t.Fatalf("%s unconditioned decision = %#v", test.name, decision)
		}
		if run.Snapshot.Conditions != nil {
			t.Fatalf("%s unconditioned snapshot conditions = %#v", test.name, run.Snapshot.Conditions)
		}
		waitForAPI(t, service, created.ID, run.ID)
	}
}

// The optional manual bypass body is strict: omission, {}, and false apply
// Conditions, true bypasses them, and Huma validation stays enabled for every
// other shape.
func TestManualRunOptionalBypassBodyIsStrict(t *testing.T) {
	t.Parallel()
	stub := newAPIDevices()
	router, _ := newAutomationHTTP(t, stub)
	automationID, conditionEntity := newConditionedAutomation(t, router)
	stub.setEntityStateSnapshot(apiStateSnapshot(t, conditionEntity, `{"mode":"blocked-secret"}`))

	for _, test := range []struct {
		name   string
		body   string
		status int
	}{
		{"omitted body applies conditions", "", http.StatusConflict},
		{"empty object applies conditions", `{}`, http.StatusConflict},
		{"explicit false applies conditions", `{"bypass_conditions":false}`, http.StatusConflict},
		{"explicit true bypasses conditions", `{"bypass_conditions":true}`, http.StatusAccepted},
		{"null body is rejected", `null`, http.StatusUnprocessableEntity},
		{"null bypass is rejected", `{"bypass_conditions":null}`, http.StatusUnprocessableEntity},
		{"non-boolean bypass is rejected", `{"bypass_conditions":1}`, http.StatusUnprocessableEntity},
		{"string bypass is rejected", `{"bypass_conditions":"true"}`, http.StatusUnprocessableEntity},
		{"unknown member is rejected", `{"bypass_conditions":true,"extra":1}`, http.StatusUnprocessableEntity},
		{"array body is rejected", `[]`, http.StatusUnprocessableEntity},
		{"scalar body is rejected", `true`, http.StatusUnprocessableEntity},
		{"trailing JSON is rejected", `{} {}`, http.StatusBadRequest},
	} {
		response := performJSON(router, http.MethodPost, "/v1/automations/"+automationID+"/runs", test.body)
		if response.Code != test.status {
			t.Fatalf(
				"%s status = %d, want %d: %s",
				test.name, response.Code, test.status, response.Body.String(),
			)
		}
	}

	// A rejected body must not read State or write history; only the three
	// blocked Condition requests read State and only four outcomes commit.
	if reads := stub.snapshotRequests(); len(reads) != 3 {
		t.Fatalf("state reads = %d, want one per blocked Condition admission", len(reads))
	}
	if ids := historyEntryIDs(t, router, automationID); len(ids) != 4 {
		t.Fatalf("history ids = %v, want 4 committed outcomes", ids)
	}
}

// A manual bypass body must not exceed 1 KiB, and Huma must reject the oversized
// body before any admission work happens.
func TestManualRunBypassBodyIsBoundedToOneKiB(t *testing.T) {
	t.Parallel()
	stub := newAPIDevices()
	router, _ := newAutomationHTTP(t, stub)
	automationID, conditionEntity := newConditionedAutomation(t, router)
	stub.setEntityStateSnapshot(apiStateSnapshot(t, conditionEntity, `{"mode":"blocked-secret"}`))

	const bypass = `{"bypass_conditions":true}`
	atLimit := bypass + strings.Repeat(" ", 1024-len(bypass))
	oversized := atLimit + " "
	response := performJSON(router, http.MethodPost, "/v1/automations/"+automationID+"/runs", oversized)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized bypass body status = %d, want 413: %s", response.Code, response.Body.String())
	}
	if reads := stub.snapshotRequests(); len(reads) != 0 {
		t.Fatalf("oversized body read State: %v", reads)
	}
	if ids := historyEntryIDs(t, router, automationID); len(ids) != 0 {
		t.Fatalf("oversized body wrote history: %v", ids)
	}

	accepted := performJSON(router, http.MethodPost, "/v1/automations/"+automationID+"/runs", atLimit)
	if accepted.Code != http.StatusAccepted {
		t.Fatalf("1024-byte bypass body status = %d, want 202: %s", accepted.Code, accepted.Body.String())
	}
}

// A committed manual Condition block must return 409 with the history reference
// that resolves to the retained Skip, and the problem document must not leak the
// evaluated State value or operand.
func TestManualRunConditionBlockReturnsResolvableHistoryReference(t *testing.T) {
	t.Parallel()
	stub := newAPIDevices()
	router, service := newAutomationHTTP(t, stub)
	automationID, conditionEntity := newConditionedAutomation(t, router)
	stub.setEntityStateSnapshot(apiStateSnapshot(t, conditionEntity, `{"mode":"blocked-secret"}`))

	response := performJSON(router, http.MethodPost, "/v1/automations/"+automationID+"/runs", "")
	if response.Code != http.StatusConflict {
		t.Fatalf("condition-blocked status = %d, want 409: %s", response.Code, response.Body.String())
	}
	problem := decodeAutomationProblem(t, response)
	if problem.Code != "conditions_false" {
		t.Fatalf("problem code = %q, want conditions_false", problem.Code)
	}
	wantURL := "/v1/automations/" + automationID + "/history/" + problem.HistoryID
	if problem.HistoryID == "" || problem.HistoryURL != wantURL {
		t.Fatalf("problem history reference = %q / %q, want %q", problem.HistoryID, problem.HistoryURL, wantURL)
	}
	if body := response.Body.String(); strings.Contains(body, "blocked-secret") ||
		strings.Contains(body, "allowed") || strings.Contains(body, `"operand"`) ||
		strings.Contains(body, `"selected_value"`) {
		t.Fatalf("problem document leaked evaluated evidence: %s", body)
	}

	// The returned reference must resolve to the committed Skip.
	entry := performJSON(router, http.MethodGet, problem.HistoryURL, "")
	if entry.Code != http.StatusOK {
		t.Fatalf("history reference status = %d, want 200: %s", entry.Code, entry.Body.String())
	}
	var history AutomationHistoryEntryBody
	if err := json.Unmarshal(entry.Body.Bytes(), &history); err != nil {
		t.Fatal(err)
	}
	if history.Kind != "skip" || history.Skip == nil {
		t.Fatalf("history reference resolved to %#v", history)
	}
	if history.Skip.ID != problem.HistoryID || history.Skip.Cause.Kind != "manual" {
		t.Fatalf("committed manual Skip = %#v", history.Skip)
	}
	if history.Skip.Reason != "conditions_false" ||
		history.Skip.ConditionDecision.Mode != "evaluated" ||
		history.Skip.ConditionDecision.Evaluation == nil ||
		history.Skip.ConditionDecision.Evaluation.Result != "false" {
		t.Fatalf("committed Skip decision = %#v", history.Skip.ConditionDecision)
	}
	if len(history.Skip.MatchedTriggers) != 0 {
		t.Fatalf("manual Skip carries matched triggers: %#v", history.Skip.MatchedTriggers)
	}
	if stub.executionCount() != 0 {
		t.Fatal("a Condition-blocked manual request executed a Command")
	}
	waitForNoActiveRuns(t, service, automationID)
}

// Unknown Conditions must map to the conditions_unknown problem code with the
// same committed-Skip history reference.
func TestManualRunConditionUnknownReturnsHistoryReference(t *testing.T) {
	t.Parallel()
	stub := newAPIDevices()
	router, _ := newAutomationHTTP(t, stub)
	automationID, conditionEntity := newConditionedAutomation(t, router)
	stub.setEntityStateSnapshot(devices.EntityStateSnapshot{
		Entries: map[devices.EntityID]devices.EntityStateSnapshotEntry{
			conditionEntity: {EntityID: conditionEntity, Exists: false},
		},
	})

	response := performJSON(router, http.MethodPost, "/v1/automations/"+automationID+"/runs", "")
	if response.Code != http.StatusConflict {
		t.Fatalf("unknown-condition status = %d, want 409: %s", response.Code, response.Body.String())
	}
	problem := decodeAutomationProblem(t, response)
	wantURL := "/v1/automations/" + automationID + "/history/" + problem.HistoryID
	if problem.Code != "conditions_unknown" || problem.HistoryID == "" || problem.HistoryURL != wantURL {
		t.Fatalf("unknown-condition problem = %#v", problem)
	}
	entry := performJSON(router, http.MethodGet, problem.HistoryURL, "")
	if entry.Code != http.StatusOK {
		t.Fatalf("unknown history reference status = %d: %s", entry.Code, entry.Body.String())
	}
	var history AutomationHistoryEntryBody
	if err := json.Unmarshal(entry.Body.Bytes(), &history); err != nil {
		t.Fatal(err)
	}
	if history.Kind != "skip" || history.Skip == nil || history.Skip.ID != problem.HistoryID ||
		history.Skip.Reason != "conditions_unknown" ||
		history.Skip.ConditionDecision.Evaluation == nil ||
		history.Skip.ConditionDecision.Evaluation.Result != "unknown" {
		t.Fatalf("unknown committed Skip = %#v", history.Skip)
	}
	reasons := map[string]bool{}
	for _, node := range history.Skip.ConditionDecision.Evaluation.Nodes {
		if node.UnknownReason != nil {
			reasons[*node.UnknownReason] = true
		}
	}
	if !reasons["entity_missing"] {
		t.Fatalf("unknown leaf reasons = %v, want entity_missing", reasons)
	}
}

// An incomplete snapshot reaching the transaction must return safe 503
// condition_snapshot_unavailable and commit no fabricated Skip.
func TestManualRunSnapshotUnavailableIsSafe503(t *testing.T) {
	t.Parallel()
	stub := newAPIDevices()
	router, _ := newAutomationHTTP(t, stub)
	automationID, _ := newConditionedAutomation(t, router)
	// An empty snapshot never covers the required Condition Entity.
	stub.setEntityStateSnapshot(devices.EntityStateSnapshot{})

	response := performJSON(router, http.MethodPost, "/v1/automations/"+automationID+"/runs", "")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("incomplete snapshot status = %d, want 503: %s", response.Code, response.Body.String())
	}
	problem := decodeAutomationProblem(t, response)
	if problem.Code != "condition_snapshot_unavailable" {
		t.Fatalf("incomplete snapshot code = %q, want condition_snapshot_unavailable", problem.Code)
	}
	if problem.HistoryID != "" || problem.HistoryURL != "" {
		t.Fatalf("incomplete snapshot fabricated a history reference: %#v", problem)
	}
	if ids := historyEntryIDs(t, router, automationID); len(ids) != 0 {
		t.Fatalf("incomplete snapshot wrote history: %v", ids)
	}
}

// Snapshot acquisition failures must not expose private causes or fabricate a Skip.
func TestManualRunSnapshotFailureIsSafe500(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		err  error
	}{
		{"snapshot deadline", context.DeadlineExceeded},
		{"wrapped snapshot deadline", fmt.Errorf("snapshot read: %w", context.DeadlineExceeded)},
		{"snapshot cancellation", context.Canceled},
		{"wrapped snapshot cancellation", fmt.Errorf("snapshot read: %w", context.Canceled)},
		{"ordinary database failure", errors.New("sqlite: database is locked by another process")},
		{"corrupt stored state", devices.ErrEntityStateSnapshotCorrupt},
	} {
		stub := newAPIDevices()
		router, _ := newAutomationHTTP(t, stub)
		automationID, _ := newConditionedAutomation(t, router)
		stub.setEntityStateSnapshotError(test.err)

		response := performJSON(router, http.MethodPost, "/v1/automations/"+automationID+"/runs", "")
		if response.Code != http.StatusInternalServerError {
			t.Fatalf("%s status = %d, want 500: %s", test.name, response.Code, response.Body.String())
		}
		assertSafeSnapshotProblem(t, response, test.err)
		if ids := historyEntryIDs(t, router, automationID); len(ids) != 0 {
			t.Fatalf("%s wrote history: %v", test.name, ids)
		}
	}
}

// A bypassed manual Run must retain the bypass intent and configured snapshot in
// its decision, and its history summary must expose provenance without the tree.
func TestManualRunBypassDecisionAndSummaryDTOs(t *testing.T) {
	t.Parallel()
	stub := newAPIDevices()
	router, service := newAutomationHTTP(t, stub)
	automationID, _ := newConditionedAutomation(t, router)
	stub.setEntityStateSnapshotError(errors.New("bypass must not read State"))

	response := performJSON(router, http.MethodPost, "/v1/automations/"+automationID+"/runs",
		`{"bypass_conditions":true}`)
	if response.Code != http.StatusAccepted {
		t.Fatalf("bypass status = %d, want 202: %s", response.Code, response.Body.String())
	}
	if reads := stub.snapshotRequests(); len(reads) != 0 {
		t.Fatalf("bypass read State: %v", reads)
	}
	var run AutomationRunBody
	if err := json.Unmarshal(response.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	decision := run.ConditionDecision
	if decision.Mode != "bypassed" || !decision.BypassRequested || decision.Evaluation != nil {
		t.Fatalf("bypassed decision = %#v", decision)
	}
	if decision.Snapshot == nil || decision.Snapshot.Kind != "entity_state" ||
		decision.Snapshot.ID != "mode-allowed" || decision.Snapshot.Operator != "eq" {
		t.Fatalf("bypassed snapshot = %#v", decision.Snapshot)
	}
	if decision.Snapshot.MaxAgeSeconds == nil || *decision.Snapshot.MaxAgeSeconds != 300 {
		t.Fatalf("bypassed snapshot age = %#v", decision.Snapshot.MaxAgeSeconds)
	}
	if run.Snapshot.Conditions == nil || run.Snapshot.Conditions.ID != decision.Snapshot.ID {
		t.Fatalf("run snapshot conditions = %#v", run.Snapshot.Conditions)
	}
	waitForAPI(t, service, automationID, run.ID)

	summary := historySummaryFor(t, router, automationID, run.ID)
	if summary.Cause.Kind != "manual" || summary.ConditionMode != "bypassed" ||
		!summary.BypassRequested || summary.ConditionResult != nil {
		t.Fatalf("bypassed summary = %#v", summary)
	}
	// A summary must never duplicate the Condition tree or predicate values.
	listing := performJSON(router, http.MethodGet, "/v1/automations/"+automationID+"/history", "")
	if body := listing.Body.String(); strings.Contains(body, `"snapshot"`) ||
		strings.Contains(body, `"evaluation"`) || strings.Contains(body, "mode-allowed") {
		t.Fatalf("history summary leaked the Condition tree: %s", body)
	}
}

// An evaluated manual Run must carry its full evaluation, including a selected
// JSON null distinct from an absent selection.
func TestManualRunEvaluatedDecisionDTOsPreserveSelectedNull(t *testing.T) {
	t.Parallel()
	stub := newAPIDevices()
	router, _ := newAutomationHTTP(t, stub)

	conditionEntity, err := devices.NewEntityID()
	if err != nil {
		t.Fatal(err)
	}
	definition := conditionDefinitionWithOperand(t, conditionEntity, `"/level"`, "eq", "null")
	created := performJSON(router, http.MethodPost, "/v1/automations", definition)
	if created.Code != http.StatusCreated {
		t.Fatalf("create null-condition automation status = %d: %s", created.Code, created.Body.String())
	}
	automationID := decodeAutomation(t, created).ID
	stub.setEntityStateSnapshot(apiStateSnapshot(t, conditionEntity, `{"level":null}`))

	response := performJSON(router, http.MethodPost, "/v1/automations/"+automationID+"/runs", "")
	if response.Code != http.StatusAccepted {
		t.Fatalf("null-condition run status = %d, want 202: %s", response.Code, response.Body.String())
	}
	var raw struct {
		ConditionDecision struct {
			Mode       string `json:"mode"`
			Evaluation struct {
				EvaluatedAt string `json:"evaluated_at"`
				Result      string `json:"result"`
				Nodes       []struct {
					SelectedValue json.RawMessage `json:"selected_value"`
					ObservationID *string         `json:"observation_id"`
					ObservedAt    *string         `json:"observed_at"`
				} `json:"nodes"`
			} `json:"evaluation"`
		} `json:"condition_decision"`
	}
	if decodeErr := json.Unmarshal(response.Body.Bytes(), &raw); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if raw.ConditionDecision.Mode != "evaluated" || raw.ConditionDecision.Evaluation.Result != "true" {
		t.Fatalf("null-condition decision = %#v", raw.ConditionDecision)
	}
	if !strings.HasSuffix(raw.ConditionDecision.Evaluation.EvaluatedAt, "Z") {
		t.Fatalf("evaluated_at = %q, want an RFC3339Nano UTC instant", raw.ConditionDecision.Evaluation.EvaluatedAt)
	}
	if len(raw.ConditionDecision.Evaluation.Nodes) != 1 {
		t.Fatalf("null-condition nodes = %#v", raw.ConditionDecision.Evaluation.Nodes)
	}
	leaf := raw.ConditionDecision.Evaluation.Nodes[0]
	if string(leaf.SelectedValue) != "null" {
		t.Fatalf("selected null encoded as %q, want null", leaf.SelectedValue)
	}
	if leaf.ObservationID == nil || *leaf.ObservationID == "" {
		t.Fatalf("selected value is missing its Observation identity: %#v", leaf)
	}
	if leaf.ObservedAt == nil || !strings.HasSuffix(*leaf.ObservedAt, "Z") {
		t.Fatalf("observed_at = %v, want an RFC3339Nano UTC instant", leaf.ObservedAt)
	}
}
