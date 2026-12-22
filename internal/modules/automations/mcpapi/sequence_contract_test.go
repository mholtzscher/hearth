package mcpapi //nolint:testpackage // Exercise the published result contracts.

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
	"github.com/mholtzscher/hearth/internal/platform/mcpapi/mcptest"
)

const sequenceStage = `{"entity_id":"ent_01980000-0000-7000-8000-000000000001","comparisons":[{"value_pointer":"","operator":"eq","operand":true}],"for_seconds":1}`

const sequenceDefinition = `{"name":"Cycle","enabled":true,"triggers":[{"id":"cycle","kind":"sequence","within_seconds":60,"stages":[` +
	sequenceStage + "," + sequenceStage + `]}],"steps":[{"kind":"delay","id":"wait","duration_ms":1}]}`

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

type sequenceReadService struct {
	Automations

	record automations.Record
	skip   automations.Skip
	run    automations.Run
}

func (s *sequenceReadService) GetAutomation(context.Context, automations.AutomationID) (automations.Record, error) {
	return s.record, nil
}

func (s *sequenceReadService) GetHistoryEntry(
	_ context.Context, _ automations.AutomationID, id string,
) (automations.HistoryEntry, error) {
	switch id {
	case string(s.skip.ID):
		return s.skip, nil
	case string(s.run.ID):
		return s.run, nil
	default:
		return nil, automations.ErrHistoryNotFound
	}
}

func (s *sequenceReadService) ListHistory(
	context.Context, automations.ListHistoryParams,
) (automations.HistoryPage, error) {
	return automations.HistoryPage{
		Page: automations.Page[automations.HistorySummary]{Items: []automations.HistorySummary{{
			ID: string(s.skip.ID), AutomationID: s.record.ID, Revision: 1, RecordedAt: s.skip.SkippedAt,
			Cause: s.skip.Cause, Body: automations.SkipHistorySummary{Reason: s.skip.Reason},
		}}},
	}, nil
}

func (s *sequenceReadService) connect(t *testing.T) *mcp.ClientSession {
	t.Helper()
	server := mcptools.New(mcptools.Config{Name: "sequence", Version: "1"})
	Register(server, s)
	return mcptest.Connect(t, server)
}

func sequenceDocument(
	t *testing.T, session *mcp.ClientSession, name, contract string, args map[string]any,
) map[string]any {
	t.Helper()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil || result.IsError {
		t.Fatalf("%s: result=%v err=%v", name, result, err)
	}
	doc := result.StructuredContent.(map[string]any)
	schema := compileResultContract(t, contract, "")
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
			"stage":      json.Number("2"),
			"due_at":     "2026-12-21T12:00:03Z",
			"deadline":   "2026-12-21T12:01:01Z",
		},
	}
	if !reflect.DeepEqual(doc["sequence_statuses"], want) {
		t.Fatalf("progress = %v", doc)
	}
}

func TestSequenceDetail(t *testing.T) {
	t.Parallel()
	service := &sequenceReadService{record: sequenceRecord(t)}
	doc := sequenceDocument(t, service.connect(t), "get_automation", "detail", map[string]any{
		"automation_id": string(service.record.ID),
	})
	assertSequenceProgress(t, doc)
}

func TestSequenceRearming(t *testing.T) {
	t.Parallel()
	record := sequenceRecord(t)
	const single = `{"name":"Cycle","enabled":true,"triggers":[{"id":"cycle","kind":"sequence","stages":[` +
		sequenceStage + `]}],"steps":[{"kind":"delay","id":"wait","duration_ms":1}]}`
	definition, err := automations.DecodeDefinition([]byte(single))
	if err != nil {
		t.Fatal(err)
	}
	record.Definition = definition
	record.SequenceStatuses = []automations.SequenceStatus{{TriggerID: "cycle", Stage: 1, Rearming: true}}
	at := record.CreatedAt.UTC()
	skip := automations.Skip{
		ID: "ask_01980000-0000-7000-8000-000000000002", AutomationID: record.ID, AutomationName: "Cycle",
		Revision: 1, MatchedTriggers: definition.Triggers, Reason: automations.SkipBusy,
		ConditionDecision: automations.NotConfiguredDecision(), SkippedAt: at.Add(time.Second),
		Cause: automations.SequenceCause{Evidence: automations.SequenceEvidence{
			TriggerID: "cycle", Stages: []automations.StageEvidence{{
				StartedAt: at, DueAt: at.Add(time.Second), ConfirmedAt: at.Add(time.Second),
			}},
		}},
	}
	service := &sequenceReadService{record: record, skip: skip}
	session := service.connect(t)
	doc := sequenceDocument(t, session, "get_automation", "detail", map[string]any{
		"automation_id": string(record.ID),
	})
	want := []any{map[string]any{"trigger_id": "cycle", "stage": json.Number("1"), "rearming": true}}
	if !reflect.DeepEqual(doc["sequence_statuses"], want) {
		t.Fatalf("rearming status = %v", doc)
	}
	entry := sequenceDocument(t, session, "get_automation_history_entry", "historyDetail", map[string]any{
		"automation_id": string(record.ID), "entry_id": string(skip.ID),
	})
	evidence := entry["cause"].(map[string]any)["evidence"].(map[string]any)
	if _, present := evidence["deadline"]; present || len(evidence["stages"].([]any)) != 1 {
		t.Fatalf("single-stage evidence = %v", evidence)
	}
	evidence["deadline"] = "2026-12-21T12:01:01Z"
	if err = compileResultContract(t, "historyDetail", "").Validate(entry); err == nil {
		t.Fatal("single-stage history accepts a deadline")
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
	service := &sequenceReadService{record: record, skip: skip, run: run}
	session := service.connect(t)
	doc := sequenceDocument(t, session, "get_automation_history_entry", "historyDetail", map[string]any{
		"automation_id": string(record.ID), "entry_id": string(skip.ID),
	})
	runDoc := sequenceDocument(t, session, "get_automation_history_entry", "historyDetail", map[string]any{
		"automation_id": string(record.ID), "entry_id": string(run.ID),
	})
	if runDoc["kind"] != "run" || doc["kind"] != "skip" {
		t.Fatalf("unexpected history kinds: %v, %v", runDoc["kind"], doc["kind"])
	}
	if !reflect.DeepEqual(runDoc["cause"], want) {
		t.Fatalf("run cause = %v", runDoc["cause"])
	}
	if !reflect.DeepEqual(doc["cause"], want) {
		t.Fatalf("cause = %v", doc["cause"])
	}
	page := sequenceDocument(t, session, "list_automation_history", "historySummaries", map[string]any{
		"automation_id": string(record.ID),
	})
	items := page["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["source"] != "sequence" {
		t.Fatalf("summary = %v", items)
	}
}
