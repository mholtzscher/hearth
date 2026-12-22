package httpapi //nolint:testpackage // Exercise the published result contracts.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/labstack/echo/v5"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

const sequenceStage = `{"entity_id":"ent_01980000-0000-7000-8000-000000000001","comparisons":[{"value_pointer":"","operator":"eq","operand":true}],"for_seconds":1}`

const sequenceDefinition = `{"name":"Cycle","enabled":true,"triggers":[{"id":"cycle","kind":"sequence","within_seconds":60,"stages":[` +
	sequenceStage + "," + sequenceStage + `]}],"steps":[{"kind":"delay","id":"wait","duration_ms":1}]}`

const singleStageDefinition = `{"name":"Cycle","enabled":true,"triggers":[{"id":"cycle","kind":"sequence","stages":[` +
	sequenceStage + `]}],"steps":[{"kind":"delay","id":"wait","duration_ms":1}]}`

func sequenceRecord(t *testing.T) automations.Record {
	t.Helper()
	definition, err := automations.DecodeDefinition([]byte(sequenceDefinition))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 21, 6, 0, 0, 0, time.FixedZone("CST", -6*3600))
	return automations.Record{
		ID: "aut_01980000-0000-7000-8000-000000000001", Revision: 1, Definition: definition,
		CreatedAt: at, UpdatedAt: at,
		SequenceStatuses: []automations.SequenceStatus{{
			TriggerID: "cycle", Stage: 2, DueAt: new(at.Add(3 * time.Second)), Deadline: new(at.Add(61 * time.Second)),
		}},
	}
}

func sequenceDocument(t *testing.T, contract string, value any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	const uri = "https://hearth.invalid/sequence"
	schemaJSON, err := json.Marshal(automationOutputSchema(contract))
	if err != nil {
		t.Fatal(err)
	}
	if err = compiler.AddResource(uri, outputSchemaDocument(schemaJSON)); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile(uri)
	if err != nil {
		t.Fatal(err)
	}
	if err = schema.Validate(doc); err != nil {
		t.Fatalf("%s: %v", contract, err)
	}
	return doc
}

func assertSequenceProgress(t *testing.T, doc map[string]any) {
	t.Helper()
	want := []any{
		map[string]any{
			"trigger_id": "cycle",
			"stage":      float64(2),
			"due_at":     "2026-12-21T12:00:03Z",
			"deadline":   "2026-12-21T12:01:01Z",
		},
	}
	if !reflect.DeepEqual(doc["sequence_statuses"], want) {
		t.Fatalf("progress = %v", doc)
	}
}

type sequenceService struct {
	valueContractService

	record automations.Record
}

func (s *sequenceService) GetAutomation(context.Context, automations.AutomationID) (automations.Record, error) {
	return s.record, nil
}

func TestSingleStageSequencePublicMapping(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 9, 23, 0, 0, 0, 0, time.UTC)
	stage := automations.SequenceStage{
		EntityID: "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab", ForSeconds: 60,
		Comparisons: []automations.ObservationComparison{{
			Pointer: "", Operator: automations.ComparisonEqual, Operand: json.RawMessage(`true`),
		}},
	}
	trigger := automations.Trigger{ID: "held", Body: automations.SequenceTrigger{
		Stages: []automations.SequenceStage{stage},
	}}
	skip := automations.Skip{
		ID:                "ask_01980000-0000-7000-8000-000000000002",
		AutomationID:      "aut_01980000-0000-7000-8000-000000000001",
		AutomationName:    "Hold",
		Revision:          1,
		Reason:            automations.SkipBusy,
		MatchedTriggers:   []automations.Trigger{trigger},
		SkippedAt:         started.Add(time.Minute),
		ConditionDecision: automations.NotConfiguredDecision(),
		Cause: automations.SequenceCause{Evidence: automations.SequenceEvidence{
			TriggerID: "held", Stages: []automations.StageEvidence{{
				StartedAt: started, DueAt: started.Add(time.Minute), ConfirmedAt: started.Add(time.Minute),
			}},
		}},
	}
	doc := sequenceDocument(t, "skip", automationSkipBody(skip))
	want := map[string]any{"kind": "sequence", "evidence": map[string]any{
		"trigger_id": "held", "stages": []any{map[string]any{
			"started_at": "2026-09-23T00:00:00Z", "due_at": "2026-09-23T00:01:00Z",
			"confirmed_at": "2026-09-23T00:01:00Z",
		}},
	}}
	if !reflect.DeepEqual(doc["cause"], want) {
		t.Fatalf("single-stage cause = %v", doc["cause"])
	}
	triggers := doc["matched_triggers"].([]any)
	stages := triggers[0].(map[string]any)["stages"].([]any)
	got := stages[0].(map[string]any)
	if len(triggers) != 1 || len(stages) != 1 || got["for_seconds"] != float64(60) ||
		len(got["comparisons"].([]any)) != 1 {
		t.Fatalf("matched triggers = %v", triggers)
	}
}

func TestSequenceAuthoringAndDetail(t *testing.T) {
	t.Parallel()
	record := sequenceRecord(t)
	service := &sequenceService{record: record}
	router := echo.New()
	Register(humaecho.New(router, huma.DefaultConfig("Sequence", "test")), service, nil)
	path := "/automations/" + string(record.ID)
	eight := strings.Replace(sequenceDefinition, sequenceStage, sequenceStage+strings.Repeat(","+sequenceStage, 6), 1)
	for _, test := range []struct {
		method, path, body string
		status, count      int
	}{
		{http.MethodPost, "/automations", singleStageDefinition, http.StatusCreated, 1},
		{http.MethodPost, "/automations", sequenceDefinition, http.StatusCreated, 2},
		{http.MethodPost, "/automations", eight, http.StatusCreated, 8},
		{http.MethodPut, path, `{"expected_revision":1,"definition":` + singleStageDefinition + "}", http.StatusOK, 1},
		{http.MethodPut, path, `{"expected_revision":1,"definition":` + sequenceDefinition + "}", http.StatusOK, 2},
		{http.MethodPut, path, `{"expected_revision":1,"definition":` + eight + "}", http.StatusOK, 8},
		{http.MethodGet, path, "", http.StatusOK, 2},
	} {
		request := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != test.status {
			t.Fatalf("%s: %d %s", test.method, response.Code, response.Body)
		}
		doc := sequenceDocument(t, "automation", json.RawMessage(response.Body.Bytes()))
		triggers := doc["definition"].(map[string]any)["triggers"].([]any)
		if len(triggers) != 1 || len(triggers[0].(map[string]any)["stages"].([]any)) != test.count {
			t.Fatalf("expected %d stages: %v", test.count, triggers)
		}
		if test.method == http.MethodGet {
			assertSequenceProgress(t, doc)
		} else if _, found := doc["sequence_statuses"]; found {
			t.Fatalf("write returned progress: %v", doc)
		}
	}
	if service.writes != 6 {
		t.Fatalf("writes = %d", service.writes)
	}
}

func TestSequenceInvalidDefinitions(t *testing.T) {
	t.Parallel()
	router := echo.New()
	api := humaecho.New(router, huma.DefaultConfig("Sequence", "test"))
	service := &sequenceService{}
	Register(api, service, nil)
	for _, test := range []struct {
		field, replacement, path, code string
	}{
		{`"name"`, `"sequence_statuses":["private"],"name"`, "", "unknown_property"},
		{`"within_seconds":60`, `"evidence":"private"`, "/triggers/0", "unknown_property"},
		{`"entity_id"`, `"id":"private","entity_id"`, "/triggers/0/stages/0", "unknown_property"},
		{`"entity_id"`, `"kind":"held_state","entity_id"`, "/triggers/0/stages/0", "unknown_property"},
		{`"sequence"`, `"held_state"`, "/triggers/0/kind", "unknown_kind"},
		{"," + sequenceStage, "", "/triggers/0/within_seconds", "invalid_definition"},
		{`"within_seconds":60,"stages":[` + sequenceStage + "," + sequenceStage, `"stages":[`, "/triggers/0/stages", "invalid_definition"},
		{sequenceStage, sequenceStage + strings.Repeat(","+sequenceStage, 7), "/triggers/0/stages", "invalid_definition"},
	} {
		body := strings.Replace(sequenceDefinition, test.field, test.replacement, 1)
		assertSequenceProblem(t, api, router, http.MethodPost, body, test.path, test.code)
		assertSequenceProblem(t, api, router, http.MethodPut,
			`{"expected_revision":1,"definition":`+body+"}", "/definition"+test.path, test.code)
	}
	if service.writes != 0 {
		t.Fatalf("invalid writes reached service: %d", service.writes)
	}
}

func assertSequenceProblem(t *testing.T, api huma.API, router http.Handler, method, body, path, code string) {
	t.Helper()
	url, schemaPath := "/automations", "/automations"
	if method == http.MethodPut {
		url += "/aut_01980000-0000-7000-8000-000000000001"
		schemaPath += "/{automation_id}"
	}
	request := httptest.NewRequest(method, url, strings.NewReader(body))
	request.Header.Set("Content-Type", jsonContentType)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	var problem map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusBadRequest || response.Header().Get("Content-Type") != problemContentType ||
		problem["code"] != "invalid_automation" || strings.Contains(response.Body.String(), "private") {
		t.Fatalf("%s: unsafe or incorrect problem %d %s", method, response.Code, response.Body)
	}
	assertDomainProblemMembers(t, response, problem, http.StatusBadRequest, "invalid_automation")
	if err := automationErrorSchema(t, api, schemaPath, method, http.StatusBadRequest).Validate(problem); err != nil {
		t.Fatal(err)
	}
	diagnostics := problem["diagnostics"].([]any)
	if len(diagnostics) != 1 || diagnostics[0].(map[string]any)["path"] != path ||
		diagnostics[0].(map[string]any)["code"] != code {
		t.Fatalf("%s: expected %s at %q: %s", method, code, path, response.Body)
	}
}

func TestSequenceRearming(t *testing.T) {
	t.Parallel()
	record := sequenceRecord(t)
	definition, err := automations.DecodeDefinition([]byte(singleStageDefinition))
	if err != nil {
		t.Fatal(err)
	}
	record.Definition = definition
	record.SequenceStatuses = []automations.SequenceStatus{{TriggerID: "cycle", Stage: 1, Rearming: true}}
	router := echo.New()
	Register(humaecho.New(router, huma.DefaultConfig("Sequence", "test")), &sequenceService{record: record}, nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/automations/"+string(record.ID), nil))
	if response.Code != http.StatusOK {
		t.Fatalf("get: %d %s", response.Code, response.Body)
	}
	doc := sequenceDocument(t, "automation", json.RawMessage(response.Body.Bytes()))
	want := []any{map[string]any{"trigger_id": "cycle", "stage": float64(1), "rearming": true}}
	if !reflect.DeepEqual(doc["sequence_statuses"], want) {
		t.Fatalf("rearming status = %v", doc)
	}
}

func TestSequenceHistory(t *testing.T) {
	t.Parallel()
	record := sequenceRecord(t)
	at := record.CreatedAt
	cause := automations.SequenceCause{Evidence: automations.SequenceEvidence{
		TriggerID: "cycle", Deadline: record.SequenceStatuses[0].Deadline,
		Stages: []automations.StageEvidence{
			{StartedAt: at, DueAt: at.Add(time.Second), ConfirmedAt: at.Add(time.Second)},
			{StartedAt: at.Add(2 * time.Second), DueAt: at.Add(3 * time.Second), ConfirmedAt: at.Add(4 * time.Second)},
		},
	}}
	skip := automations.Skip{
		ID: "ask_01980000-0000-7000-8000-000000000002", AutomationID: record.ID, AutomationName: "Cycle",
		Revision: 1, Cause: cause, MatchedTriggers: record.Definition.Triggers, Reason: automations.SkipBusy,
		ConditionDecision: automations.NotConfiguredDecision(), SkippedAt: at.Add(4 * time.Second).UTC(),
	}
	detail, err := historyEntryBody(skip)
	if err != nil {
		t.Fatal(err)
	}
	doc := sequenceDocument(t, "historyEntry", detail)["skip"].(map[string]any)
	want := map[string]any{"kind": "sequence", "evidence": map[string]any{
		"trigger_id": "cycle", "deadline": "2026-12-21T12:01:01Z",
		"stages": []any{
			map[string]any{
				"started_at":   "2026-12-21T12:00:00Z",
				"due_at":       "2026-12-21T12:00:01Z",
				"confirmed_at": "2026-12-21T12:00:01Z",
			},
			map[string]any{
				"started_at":   "2026-12-21T12:00:02Z",
				"due_at":       "2026-12-21T12:00:03Z",
				"confirmed_at": "2026-12-21T12:00:04Z",
			},
		},
	}}
	run := automations.NewRunSnapshot(record, "arn_01980000-0000-7000-8000-000000000003", cause,
		[]automations.TriggerID{"cycle"}, automations.NotConfiguredDecision(), skip.SkippedAt)
	run.ValueInitialization = &automations.RunValueInitialization{
		RecordedAt: skip.SkippedAt, Body: automations.ValuesInitialized{Values: json.RawMessage(`{}`)},
	}
	runEntry, err := historyEntryBody(run)
	if err != nil {
		t.Fatal(err)
	}
	runDoc := sequenceDocument(t, "historyEntry", runEntry)["run"].(map[string]any)
	if !reflect.DeepEqual(runDoc["cause"], want) {
		t.Fatalf("run cause = %v", runDoc["cause"])
	}
	if !reflect.DeepEqual(doc["cause"], want) {
		t.Fatalf("cause = %v", doc["cause"])
	}
	summary := historySummaryBody(automations.HistorySummary{
		ID: string(skip.ID), AutomationID: skip.AutomationID, AutomationName: skip.AutomationName,
		Revision: 1, RecordedAt: skip.SkippedAt, Cause: cause, ConditionSummary: automations.NotConfiguredSummary{},
		Body: automations.SkipHistorySummary{Reason: skip.Reason},
	})
	got := sequenceDocument(t, "historySummary", summary)["cause"]
	if !reflect.DeepEqual(got, map[string]any{"kind": "sequence"}) {
		t.Fatalf("summary cause = %v", got)
	}
}
