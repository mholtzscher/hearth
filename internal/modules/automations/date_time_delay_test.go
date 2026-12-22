package automations_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

type delayedBranchRepository struct {
	failedScheduleRepository

	decisions []automations.BranchDecision
	outcome   automations.RunOutcome
}

func (repo *delayedBranchRepository) RecordStep(_ context.Context, step automations.StepExecutionRecord) error {
	if branch, ok := step.Evidence.(automations.BranchDecided); ok {
		repo.decisions = append(repo.decisions, branch.Decision)
	}
	return nil
}

func (repo *delayedBranchRepository) CompleteRun(_ context.Context, completion automations.RunCompletion) error {
	repo.outcome = completion.Outcome
	return nil
}

func TestDateTimeBranchesResampleAfterDelay(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		evening := automations.Condition{ID: "evening", Body: automations.DateTimeCondition{
			Time: &automations.DateTimeRange{Start: "15:00", End: "21:00"},
		}}
		daily := automations.Condition{ID: "daily-match", Body: automations.TriggerCondition{
			TriggerIDs: []automations.TriggerID{"daily"},
		}}
		either := automations.Condition{ID: "either", Body: automations.AnyCondition{
			Children: []automations.Condition{daily, evening},
		}}
		definition, err := automations.NormalizeDefinition(automations.Definition{
			Name: "Evening", Enabled: true,
			Triggers: []automations.Trigger{{ID: "daily", Body: automations.CronTrigger{Expression: "59 20 * * *"}}},
			Steps: []automations.Step{
				delayStep("until-close", 1000),
				{ID: "gate", Body: automations.IfStep{
					Conditions: either, Then: []automations.Step{delayStep("another-minute", 60000)},
				}},
				{ID: "route", Body: automations.ChooseStep{Branches: []automations.ChooseBranch{
					{ID: "open", Conditions: evening, Steps: []automations.Step{delayStep("wrong", 1)}},
					{ID: "override", Conditions: either, Steps: []automations.Step{delayStep("finish", 1)}},
				}}},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		start := time.Date(2026, time.January, 8, 1, 59, 59, 0, time.UTC)
		origin := time.Now()
		deps := runtimeTestDependencies()
		deps.Now = func() time.Time { return start.Add(time.Since(origin)) }
		deps.HouseholdLocation = time.FixedZone("America/New_York", -18000)
		repo := &delayedBranchRepository{}
		repo.run = automations.NewRunSnapshot(automations.Record{
			ID: "aut_01980000-0000-7000-8000-000000000001", Revision: 1, Definition: definition,
		}, "arn_01980000-0000-7000-8000-000000000001", automations.ScheduleCause{},
			[]automations.TriggerID{"daily"}, automations.NotConfiguredDecision(), start)
		service := automations.NewService(repo, newScriptedDevices(), deps)
		if _, err = service.ProcessDueSchedules(t.Context()); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 62*time.Second)
		defer cancel()
		if err = automations.WaitForRunWorkers(ctx, service); err != nil {
			t.Fatal(err)
		}
		if _, ok := repo.outcome.(automations.SucceededRun); !ok || len(repo.decisions) != 2 {
			t.Fatalf("outcome = %+v, decisions = %+v", repo.outcome, repo.decisions)
		}
		gate := repo.decisions[0].Body.(automations.IfDecision).Result.(automations.IfSelected)
		route := repo.decisions[1].Body.(automations.ChooseDecision).Result.(automations.ChooseSelected)
		if gate.Arm != automations.IfThen || route.BranchID != "override" || len(route.Evaluations) != 2 {
			t.Fatalf("expected daily override after closing: %+v / %+v", gate, route)
		}
		assertClosedEvening(t, gate.Evaluation, start.Add(time.Second), "2026-01-07T21:00", 2)
		at := start.Add(61 * time.Second)
		assertClosedEvening(t, route.Evaluations[0].Evaluation, at, "2026-01-07T21:01", 1)
		assertClosedEvening(t, route.Evaluations[1].Evaluation, at, "2026-01-07T21:01", 2)
	})
}

func assertClosedEvening(
	t *testing.T, evaluation automations.ConditionEvaluation, at time.Time, local string, count int,
) {
	t.Helper()
	want := automations.DateTimeEvidence{LocalTime: local, Timezone: "America/New_York", OffsetSeconds: -18000}
	if !evaluation.EvaluatedAt.Equal(at) || len(evaluation.Nodes) != count ||
		evaluation.Nodes[count-1].Evidence != want {
		t.Fatalf("expected closed evening at %s: %+v", local, evaluation)
	}
	if count == 2 && evaluation.Nodes[0].Result() != automations.ConditionTrue {
		t.Fatalf("daily Trigger did not match: %+v", evaluation)
	}
}
