//go:build integration

package sqlite_test

import (
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestDateTimeHouseholdAdmission(t *testing.T) {
	t.Parallel()
	// sequenceTime(40) is 22:14 UTC, 17:14 in New York. Each window
	// reverses the result a UTC-only evaluator would produce.
	for _, tc := range []struct {
		name, start, end string
		matched          bool
	}{
		{"household-only", "17:14", "17:15", true},
		{"utc-only", "22:14", "22:15", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			zone := time.FixedZone("America/New_York", -18000)
			at := sequenceTime(40)
			root := &automations.Condition{ID: "clock", Body: automations.DateTimeCondition{
				Time: &automations.DateTimeRange{Start: tc.start, End: tc.end},
			}}
			created := at.Add(-time.Minute)
			repo := scheduleRepo(openAutomationDatabase(t), &created)
			create := func(definition automations.Definition) automations.Record {
				t.Helper()
				definition.Conditions = root
				record, err := repo.CreateAutomation(ctx, definition)
				if err != nil {
					t.Fatal(err)
				}
				return record
			}
			entity := newEntityID(t)
			factTarget := create(conditionalDefinitionFor(t, entity, root))
			cron := create(scheduleDefinition(t, "14 17 * * *"))
			child := create(validDomainDefinition(t))
			if err := repo.InitializeScheduleWatermark(ctx, created); err != nil {
				t.Fatal(err)
			}
			snapshot := devices.EntityStateSnapshot{}
			fact := observationFactFor(t, entity, at.Add(-time.Second))
			if _, err := repo.AdmitDeviceFact(ctx, fact, snapshot, at, created, zone); err != nil {
				t.Fatal(err)
			}
			assertClockAdmission(t, repo, factTarget.ID, at, tc.matched)
			scheduleTick(t, repo, at, zone, snapshot)
			assertClockAdmission(t, repo, cron.ID, at, tc.matched)

			parent := validDomainDefinition(t)
			parent.Steps = []automations.Step{{ID: "call", Body: automations.SubAutomationStep{AutomationID: child.ID}}}
			_, run := admitStorageRun(t, repo, parent, at)
			input := automations.SubAutomationStepInput{ParentRunID: run.ID, StepID: "call"}
			linked, err := repo.AdmitSubAutomationRun(ctx, input, snapshot, at, zone)
			if err != nil || (linked != nil) != tc.matched {
				t.Fatalf("child admission = %+v, %v", linked, err)
			}
			assertClockAdmission(t, repo, child.ID, at, tc.matched)

			// The sustained Trigger is due one second before the local minute changes.
			f := newSequenceFixture(t, singleStageTrigger(entity), root)
			f.report(t, entity, sequenceTime(29), "true")
			f.now = at
			_, count, err := f.repo.AdmitDueSequences(ctx, snapshot, sequenceTime(39), at, zone, 1)
			if err != nil || count != 1 {
				t.Fatalf("processed %d sustained Triggers: %v", count, err)
			}
			assertClockAdmission(t, f.repo, f.record.ID, at, tc.matched)
		})
	}
}

func assertClockAdmission(
	t *testing.T, repo *automationssqlite.AutomationRepository, id automations.AutomationID, at time.Time, matched bool,
) {
	t.Helper()
	summary := firstHistorySummary(t, repo, id)
	entry := historyEntry(t, repo, id, summary.ID)
	var decision automations.ConditionDecision
	if matched {
		run, ok := entry.(automations.Run)
		if !ok {
			t.Fatalf("expected Run: %+v", entry)
		}
		decision = run.ConditionDecision
	} else {
		skip, ok := entry.(automations.Skip)
		if !ok || skip.Reason != automations.SkipConditionsFalse {
			t.Fatalf("expected conditions_false Skip: %+v", entry)
		}
		decision = skip.ConditionDecision
	}
	evaluation := decision.DecisionEvaluation()
	want := automations.DateTimeEvidence{
		LocalTime: "2023-11-14T17:14", Timezone: "America/New_York", OffsetSeconds: -18000, Matched: matched,
	}
	if evaluation == nil || !evaluation.EvaluatedAt.Equal(at) || len(evaluation.Nodes) != 1 ||
		evaluation.Nodes[0].Evidence != want {
		t.Fatalf("expected %+v at %s: %+v", want, at, evaluation)
	}
}
