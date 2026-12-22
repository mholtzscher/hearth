package automations_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

type elapsedDelayRepository struct {
	automations.Repository

	record  automations.Record
	elapsed time.Duration
	start   time.Time
	outcome automations.RunOutcome
}

func (repo *elapsedDelayRepository) GetAutomation(
	context.Context,
	automations.AutomationID,
) (automations.Record, error) {
	return repo.record, nil
}

func (repo *elapsedDelayRepository) AdmitManualRun(
	_ context.Context, _ automations.ManualRunInput, _ devices.EntityStateSnapshot, at time.Time, _ *time.Location,
) (automations.ManualAdmissionResult, error) {
	return automations.NewRunSnapshot(repo.record, "arn_01980000-0000-7000-8000-000000000001",
		automations.ManualCause{}, nil, automations.NotConfiguredDecision(), at), nil
}

func (*elapsedDelayRepository) RecordRunValueInitialization(
	context.Context, automations.RunID, automations.RunValueInitialization,
) error {
	return nil
}

func (repo *elapsedDelayRepository) RecordStep(_ context.Context, step automations.StepExecutionRecord) error {
	if _, ok := step.Evidence.(automations.DelayStarted); ok {
		repo.start = time.Now()
		time.Sleep(350 * time.Millisecond)
	}
	return nil
}

func (repo *elapsedDelayRepository) CompleteStep(_ context.Context, step automations.StepExecutionCompletion) error {
	if delay, ok := step.Evidence.(automations.DelayFinished); ok {
		if _, succeeded := delay.State.(automations.DelaySucceeded); succeeded {
			repo.elapsed = time.Since(repo.start)
		}
	}
	return nil
}

func (repo *elapsedDelayRepository) CompleteRun(_ context.Context, completion automations.RunCompletion) error {
	repo.outcome = completion.Outcome
	return nil
}

func TestDelayStartPersistenceCountsTowardWait(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		definition := runtimeDefinition(t, 1)
		definition.Steps = append([]automations.Step{delayStep("wait", 300)}, definition.Steps...)
		repo := &elapsedDelayRepository{record: automations.Record{
			ID: "aut_01980000-0000-7000-8000-000000000001", Revision: 1, Definition: definition,
		}}
		scripted := newScriptedDevices()
		service := automations.NewService(repo, scripted, runtimeTestDependencies())
		admitDelayRun(t, service, repo.record)
		waitForRuns(t, service)
		if _, ok := repo.outcome.(automations.SucceededRun); !ok ||
			repo.elapsed != 350*time.Millisecond || scripted.executionCount() != 1 {
			t.Fatalf(
				"elapsed = %v, outcome = %#v, Commands = %d",
				repo.elapsed,
				repo.outcome,
				scripted.executionCount(),
			)
		}
	})
}
