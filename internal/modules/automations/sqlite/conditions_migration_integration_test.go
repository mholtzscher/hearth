//go:build integration

package sqlite_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

// skipProvenanceColumns is the shared column list of every provenance insert.
const skipProvenanceColumns = `id, automation_id, automation_name, kind, revision, recorded_at,
    fact_id, fact_family, fact_entity_id, fact_variant, fact_causation_id, fact_value_json, fact_emitted_at,
    skip_matched_triggers_json, skip_reason, skip_source,
    condition_mode, condition_bypassed, condition_result, condition_decision_json`

// insertSkipSQL inserts one Skip with an explicit provenance combination. It
// deliberately spells out every nullable column so a test can build both valid
// and contradictory rows without a second schema.
const insertSkipSQL = `INSERT INTO automation_history (` + skipProvenanceColumns + `)
    VALUES (?, ?, 'Office light', 'skip', 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

// skipProvenanceArgs assembles one insert's bind arguments in column order.
type skipProvenanceArgs struct {
	id          string
	automation  string
	recordedAt  string
	factID      any
	family      any
	entityID    any
	variant     any
	causationID any
	valueJSON   any
	emittedAt   any
	triggers    any
	reason      any
	source      any
	mode        any
	bypassed    any
	result      any
	decision    any
}

func (args skipProvenanceArgs) values() []any {
	return []any{
		args.id, args.automation, args.recordedAt,
		args.factID, args.family, args.entityID, args.variant, args.causationID,
		args.valueJSON, args.emittedAt,
		args.triggers, args.reason, args.source,
		args.mode, args.bypassed, args.result, args.decision,
	}
}

// Raw SQL must enforce Skip provenance and decision presence: a null-valued
// CHECK expression must never admit a Skip that lost its source or explanation.
func TestMigrationEnforcesSkipProvenanceAndDecision(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openAutomationDatabase(t)
	automationID := newAutomationIDString(t)
	insertDefinitionRevision(t, database, automationID, 1, `{}`)
	factID := newFactIDString(t)
	factEntityID := string(newEntityID(t))
	factObservationID := newObservationIDString(t)
	triggers := matchedTriggerJSON(t)
	decision := `{"mode":"not_configured","bypass_requested":false}`
	// factBacked fills one complete observation Fact summary.
	factBacked := func() skipProvenanceArgs {
		return skipProvenanceArgs{
			id: newSkipIDString(t), automation: automationID, recordedAt: migrationTimestamp,
			factID: factID, family: "observation", entityID: factEntityID, variant: "applied",
			causationID: factObservationID, valueJSON: "true", emittedAt: migrationTimestamp,
			mode: "not_configured", bypassed: 0,
		}
	}
	rejected := []struct {
		name string
		args skipProvenanceArgs
	}{
		{"skip without a source", func() skipProvenanceArgs {
			args := factBacked()
			args.triggers, args.reason, args.decision = triggers, "automation_busy", decision
			return args
		}()},
		{"skip without a source and a stale fact reason", func() skipProvenanceArgs {
			args := factBacked()
			args.triggers, args.reason, args.decision = triggers, "stale_fact", decision
			return args
		}()},
		{"skip without a decision", func() skipProvenanceArgs {
			args := factBacked()
			args.triggers, args.reason, args.source = triggers, "automation_busy", "device_fact"
			return args
		}()},
		{"device fact skip without triggers", func() skipProvenanceArgs {
			args := factBacked()
			args.triggers, args.reason, args.source, args.decision = "[]", "automation_busy", "device_fact", decision
			return args
		}()},
		{"device fact skip with partial Fact evidence", func() skipProvenanceArgs {
			args := factBacked()
			args.valueJSON = nil
			args.triggers, args.reason, args.source, args.decision = triggers, "automation_busy", "device_fact", decision
			return args
		}()},
		{"manual skip with a fact", func() skipProvenanceArgs {
			args := factBacked()
			args.triggers, args.reason, args.source, args.decision = "[]", "conditions_false", "manual", decision
			return args
		}()},
		{"manual skip with nonempty triggers", func() skipProvenanceArgs {
			args := factBacked()
			args.factID, args.family, args.entityID = nil, nil, nil
			args.variant, args.causationID, args.valueJSON, args.emittedAt = nil, nil, nil, nil
			args.triggers, args.reason, args.source, args.decision = triggers, "conditions_false", "manual", decision
			return args
		}()},
		{"manual skip with an automatic reason", func() skipProvenanceArgs {
			args := factBacked()
			args.factID, args.family, args.entityID = nil, nil, nil
			args.variant, args.causationID, args.valueJSON, args.emittedAt = nil, nil, nil, nil
			args.triggers, args.reason, args.source, args.decision = "[]", "stale_fact", "manual", decision
			return args
		}()},
		{"condition reason without a decision", func() skipProvenanceArgs {
			args := factBacked()
			args.triggers, args.reason, args.source = triggers, "conditions_unknown", "device_fact"
			args.mode, args.result = "evaluated", "unknown"
			return args
		}()},
		{"condition reason without a source", func() skipProvenanceArgs {
			args := factBacked()
			args.triggers, args.reason = triggers, "conditions_false"
			args.mode, args.result, args.decision = "evaluated", "false", falseDecisionJSON(t)
			return args
		}()},
		{"decision is not an object", func() skipProvenanceArgs {
			args := factBacked()
			args.triggers, args.reason, args.source, args.decision = triggers, "automation_busy", "device_fact", "[]"
			return args
		}()},
	}
	for _, test := range rejected {
		if _, err := database.ExecContext(ctx, insertSkipSQL, test.args.values()...); err == nil {
			t.Fatalf("%s: invalid provenance was accepted", test.name)
		}
	}

	// A run row may not carry Skip provenance, and no row may omit its decision;
	// a null-valued CHECK expression must never admit either.
	if _, err := database.ExecContext(ctx, `INSERT INTO automation_history (
		id, automation_id, automation_name, kind, revision, recorded_at,
		definition_revision, run_source, run_status, run_started_at,
		run_matched_trigger_ids_json, skip_source, condition_decision_json)
		VALUES (?, ?, 'Office light', 'run', 1, ?, 1, 'manual', 'running', ?, '[]', 'manual', ?)`,
		newRunIDString(t), automationID, migrationTimestamp, migrationTimestamp, decision,
	); err == nil {
		t.Fatal("a run row with skip provenance was accepted")
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO automation_history (
		id, automation_id, automation_name, kind, revision, recorded_at,
		definition_revision, run_source, run_status, run_started_at,
		run_matched_trigger_ids_json)
		VALUES (?, ?, 'Office light', 'run', 1, ?, 1, 'manual', 'running', ?, '[]')`,
		newRunIDString(t), automationID, migrationTimestamp, migrationTimestamp,
	); err == nil {
		t.Fatal("a run row with a null condition decision was accepted")
	}
	// A device-fact Skip and a manual Skip both commit.
	deviceFact := factBacked()
	deviceFact.triggers, deviceFact.reason = triggers, "automation_busy"
	deviceFact.source, deviceFact.decision = "device_fact", decision
	if _, err := database.ExecContext(ctx, insertSkipSQL, deviceFact.values()...); err != nil {
		t.Fatalf("valid device-fact Skip: %v", err)
	}
	manual := skipProvenanceArgs{
		id: newSkipIDString(t), automation: automationID, recordedAt: migrationTimestamp,
		triggers: "[]", reason: "conditions_false", source: "manual",
		mode: "evaluated", bypassed: 0, result: "false", decision: falseDecisionJSON(t),
	}
	if _, err := database.ExecContext(ctx, insertSkipSQL, manual.values()...); err != nil {
		t.Fatalf("valid manual Skip: %v", err)
	}
}

func falseDecisionJSON(t *testing.T) string {
	t.Helper()
	entityID := newEntityID(t)
	conditions := conditionLeaf("dark", entityID, automations.ComparisonLessThan, "30")
	evaluation, err := automations.EvaluateConditions(
		*conditions,
		stateSnapshotWith(presentStateEntry(t, entityID, `{"level":90}`, admissionNow)),
		admissionNow,
		time.UTC,
	)
	if err != nil {
		t.Fatal(err)
	}
	decision, err := automations.EncodeConditionDecision(
		automations.EvaluatedDecision(*conditions, evaluation),
	)
	if err != nil {
		t.Fatal(err)
	}
	return string(decision)
}

// A manual Condition Skip must decode with a null Fact and an evaluated false
// decision.
func TestHistoryDecodesManualSkipProvenance(t *testing.T) {
	t.Parallel()
	database := openAutomationDatabase(t)
	repository := newAutomationRepository(t, database)
	manualAutomation := automations.AutomationID(newAutomationIDString(t))

	manualID := newSkipIDString(t)
	mustExec(t, database, insertSkipSQL, skipProvenanceArgs{
		id: manualID, automation: string(manualAutomation), recordedAt: migrationTimestamp,
		triggers: "[]", reason: "conditions_false", source: "manual",
		mode: "evaluated", bypassed: 0, result: "false", decision: falseDecisionJSON(t),
	}.values()...)

	manual := historyEntry(t, repository, manualAutomation, manualID)
	if skipEntry(manual) == nil {
		t.Fatalf("manual history entry = %#v, want a Skip", manual)
	}
	if automations.CauseSource(skipEntry(manual).Cause) != automations.RunSourceManual ||
		causeFact(skipEntry(manual).Cause) != nil ||
		len(skipEntry(manual).MatchedTriggers) != 0 ||
		skipEntry(manual).ConditionDecision.DecisionMode() != automations.ConditionDecisionEvaluated ||
		skipEntry(manual).ConditionDecision.DecisionEvaluation().Result != automations.ConditionFalse {
		t.Fatalf("manual Skip = %#v", skipEntry(manual))
	}
	selected := skipEntry(manual).ConditionDecision.DecisionEvaluation().Nodes[0].Evidence.(automations.KnownStateEvidence).SelectedValue
	if string(selected) != "90" {
		t.Fatalf("manual Skip selected value = %s", selected)
	}
	manualSummary := firstHistorySummary(t, repository, manualAutomation)
	decisionSummary, evaluated := manualSummary.ConditionSummary.(automations.EvaluatedSummary)
	if automations.CauseSource(manualSummary.Cause) != automations.RunSourceManual ||
		causeFact(manualSummary.Cause) != nil ||
		!evaluated || decisionSummary.Result != automations.ConditionFalse {
		t.Fatalf("manual summary = %#v", manualSummary)
	}
	if !slices.ContainsFunc(listHistory(t, repository, manualAutomation),
		func(summary automations.HistorySummary) bool {
			_, hasEvaluation := summary.ConditionSummary.(automations.EvaluatedSummary)
			return summary.ID == manualID && hasEvaluation
		}) {
		t.Fatal("manual summary is missing from the history page")
	}
}

// insertSummaryRunSQL inserts a Run referencing a separately seeded artifact,
// so summaries can be checked independently of full definition decoding.
const insertSummaryRunSQL = `INSERT INTO automation_history (
    id, automation_id, automation_name, kind, revision, recorded_at,
    fact_id, fact_family, fact_entity_id, fact_variant, fact_causation_id, fact_value_json, fact_emitted_at,
    definition_revision, run_source, run_status, run_started_at, run_completed_at,
    run_matched_trigger_ids_json, condition_decision_json
) VALUES (?, ?, 'Office light', 'run', 1, ?, ?, 'observation', ?, 'applied', ?, 'true', ?,
    ?, ?, 'succeeded', ?, ?, '[]', ?)`
