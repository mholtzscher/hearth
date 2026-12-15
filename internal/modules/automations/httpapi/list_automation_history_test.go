package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationsapi "github.com/mholtzscher/hearth/internal/modules/automations/httpapi"
	"github.com/mholtzscher/hearth/internal/modules/automations/internal/apicursor"
)

const (
	historyAutomation = "aut_01980000-0000-7000-8000-000000000001"
	historyPath       = "/v1/automations/" + historyAutomation + "/history"
)

type historyReader struct {
	automationsapi.Automations

	plain    []automations.ListHistoryParams
	activity []automations.ActivityParams
	page     automations.ActivityPage
	err      error
}

func (reader *historyReader) ListHistory(
	_ context.Context, params automations.ListHistoryParams,
) (automations.Page[automations.HistorySummary], error) {
	reader.plain = append(reader.plain, params)
	return automations.Page[automations.HistorySummary]{
		Items: []automations.HistorySummary{reader.page.Items[0].HistorySummary},
	}, nil
}

func (reader *historyReader) ListActivity(
	_ context.Context, params automations.ActivityParams,
) (automations.ActivityPage, error) {
	reader.activity = append(reader.activity, params)
	return reader.page, reader.err
}

func TestHistoryActivityOptIn(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Second)
	run := automations.HistorySummary{
		ID: "run", AutomationID: historyAutomation, AutomationName: "Lights", Revision: 2,
		RecordedAt: start, Cause: automations.ManualCause{},
		Body:             automations.RunHistorySummary{Status: automations.RunFailed},
		ConditionSummary: automations.EvaluatedSummary{Result: "true"},
	}
	skip := run
	skip.ID = "skip"
	skip.Body = automations.SkipHistorySummary{Reason: "automation_busy"}
	skip.ConditionSummary = automations.NotEvaluatedSummary{}
	reader := &historyReader{page: automations.ActivityPage{
		Page: automations.Page[automations.ActivityItem]{
			Items: []automations.ActivityItem{
				{
					HistorySummary: run, StartedAt: &start, CompletedAt: &end,
					Context: new(automations.ActivityContextCommandFailed),
				},
				{HistorySummary: skip},
			},
			HasMore: true,
		},
		Counts: &automations.ActivityCounts{All: 3, Problems: 2, Skipped: 1, Running: 1},
	}}
	client := newHTTPScenario(t, reader)
	document := runtimeOpenAPIMap(t, client.api)
	const collection = "https://hearth.invalid/openapi#/components/schemas/AutomationHistoryCollectionBody"
	schema := compilePublishedSchema(t, document, collection)
	get := func(query string) map[string]any {
		t.Helper()
		body := pageObject(t, restJSON(t, client.router, historyPath+query))
		if err := schema.Validate(body); err != nil {
			t.Fatalf("history violates published schema: %v; %v", err, body)
		}
		return body
	}
	plain := get("?limit=1")
	want := []automations.ListHistoryParams{{AutomationID: historyAutomation, Limit: 1}}
	if !reflect.DeepEqual(reader.plain, want) || len(reader.activity) != 0 {
		t.Fatalf("plain calls = %+v, activity = %+v", reader.plain, reader.activity)
	}
	const shared = `"automation_id":"` + historyAutomation + `","automation_name":"Lights","revision":2,"recorded_at":"2026-12-01T10:00:00Z","cause":{"kind":"manual"}`
	const failed = shared + `,"id":"run","kind":"run","status":"failed","condition_mode":"evaluated","condition_result":"true","bypass_requested":false`
	assertHistoryJSON(t, plain, `{"items":[{`+failed+`}]}`)

	first := get("?filter=all&limit=2")
	cursor, err := apicursor.EncodeHistory(historyAutomation, start, skip.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertHistoryJSON(t, first, `{"items":[{`+failed+`,
		"started_at":"2026-12-01T10:00:00Z","completed_at":"2026-12-01T10:00:02Z","context":"command_failed"},
		{`+shared+`,"id":"skip","kind":"skip","reason":"automation_busy","condition_mode":"not_evaluated","bypass_requested":false}],
		"counts":{"all":3,"problems":2,"completed":0,"skipped":1,"running":1},"next_cursor":"`+cursor+`"}`)
	reader.page = automations.ActivityPage{}
	assertHistoryJSON(t, get("?filter=all&limit=2&cursor="+cursor), `{"items":[]}`)
	params := automations.ListHistoryParams{AutomationID: historyAutomation, Limit: 2}
	continueParams := params
	continueParams.BeforeRecordedAt, continueParams.BeforeID = &start, &skip.ID
	if len(reader.plain) != 1 || !reflect.DeepEqual(reader.activity, []automations.ActivityParams{
		{ListHistoryParams: params, Filter: automations.ActivityFilterAll},
		{ListHistoryParams: continueParams, Filter: automations.ActivityFilterAll},
	}) {
		t.Fatalf("unexpected history calls: plain=%+v activity=%+v", reader.plain, reader.activity)
	}

	items := first["items"].([]any)
	items[1].(map[string]any)["context"] = "waiting"
	if schema.Validate(first) == nil {
		t.Fatal("published schema permits Run evidence on a Skip")
	}
	delete(items[1].(map[string]any), "context")
	first["counts"].(map[string]any)["running"] = -1
	if schema.Validate(first) == nil {
		t.Fatal("published schema permits negative counts")
	}
}

func TestHistoryEmptyActivityFilters(t *testing.T) {
	t.Parallel()
	reader := &historyReader{page: automations.ActivityPage{Counts: &automations.ActivityCounts{}}}
	client := newHTTPScenario(t, reader)
	for i, filter := range []string{"problems", "running", "completed", "skipped"} {
		body := restJSON(t, client.router, historyPath+"?filter="+filter)
		assertHistoryJSON(t, body, `{"items":[],"counts":{"all":0,"problems":0,"completed":0,"skipped":0,"running":0}}`)
		if len(reader.activity) != i+1 || string(reader.activity[i].Filter) != filter ||
			reader.activity[i].Limit != 50 {
			t.Fatalf("filter %s: %+v", filter, reader.activity)
		}
	}
}

func TestHistoryActivityProblems(t *testing.T) {
	t.Parallel()
	reader := &historyReader{err: errors.New("private storage failure")}
	client := newHTTPScenario(t, reader)
	document := runtimeOpenAPIMap(t, client.api)
	other, err := apicursor.EncodeHistory("aut_01980000-0000-7000-8000-000000000002", time.Now(), "run")
	if err != nil {
		t.Fatal(err)
	}
	const invalidCursor = `{"status":400,"title":"Bad Request","type":"about:blank","detail":"history cursor is invalid","code":"invalid_cursor"}`
	for _, test := range []struct {
		query  string
		status int
		want   string
	}{
		{"?filter=other", 422, `{"status":422,"title":"Unprocessable Entity","detail":"validation failed","errors":[{"location":"query.filter","value":"other","message":"expected value to be one of \"all, problems, completed, skipped, running\""}]}`},
		{"?filter=all&cursor=bad", 400, invalidCursor},
		{"?filter=running&cursor=" + other, 400, invalidCursor},
		{"?filter=problems", 500, `{"status":500,"title":"Internal Server Error","type":"about:blank","detail":"internal error","code":"internal_error"}`},
	} {
		response := performJSON(client.router, http.MethodGet, historyPath+test.query, "")
		if response.Code != test.status || response.Header().Get("Content-Type") != "application/problem+json" {
			t.Fatalf("%s: %d %s", test.query, response.Code, response.Body.String())
		}
		var problem map[string]any
		if err = json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
			t.Fatal(err)
		}
		const path = "https://hearth.invalid/openapi#/paths/~1v1~1automations~1{automation_id}~1history/get/responses/%d/content/application~1problem+json/schema"
		if err = compilePublishedSchema(t, document, fmt.Sprintf(path, test.status)).Validate(problem); err != nil {
			t.Fatalf("problem violates published schema: %v", err)
		}
		delete(problem, "$schema")
		assertHistoryJSON(t, problem, test.want)
	}
	if len(reader.activity) != 1 || reader.activity[0].Filter != automations.ActivityFilterProblems {
		t.Fatalf("unexpected activity calls: %+v", reader.activity)
	}
}

func assertHistoryJSON(t *testing.T, got any, want string) {
	t.Helper()
	var expected any
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("history = %s, want %s", canonicalJSON(t, got), want)
	}
}
