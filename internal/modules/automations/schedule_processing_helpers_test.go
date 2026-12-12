package automations_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func scheduledDefinition(t *testing.T, expression string, condition *automations.Condition) automations.Definition {
	t.Helper()
	definition := runtimeDefinition(t, 1)
	definition.Triggers = []automations.Trigger{
		{ID: "scheduled", Body: automations.CronTrigger{Expression: expression}},
	}
	definition.Conditions = condition
	return definition
}

type scheduleAdmissionRepository struct {
	automations.Repository

	beforeListReturn func()
	admit            func(context.Context, devices.EntityStateSnapshot, automations.ScheduleTick) (automations.AdmissionResult, error)
	definitionReads  atomic.Int64
}

func (repository *scheduleAdmissionRepository) ListEnabledAutomations(
	ctx context.Context,
) ([]automations.Record, error) {
	repository.definitionReads.Add(1)
	records, err := repository.Repository.ListEnabledAutomations(ctx)
	if repository.beforeListReturn != nil {
		repository.beforeListReturn()
	}
	return records, err
}

func (repository *scheduleAdmissionRepository) AdmitDueSchedules(
	ctx context.Context, snapshot devices.EntityStateSnapshot, tick automations.ScheduleTick,
) (automations.AdmissionResult, error) {
	if repository.admit != nil {
		return repository.admit(ctx, snapshot, tick)
	}
	return repository.Repository.AdmitDueSchedules(ctx, snapshot, tick)
}

type failedScheduleRepository struct {
	automations.Repository

	run            automations.Run
	err            error
	calls          int
	executorWrites atomic.Int64
}

func (*failedScheduleRepository) ScheduleMinuteProcessed(context.Context, time.Time) (bool, error) {
	return false, nil
}

func (*failedScheduleRepository) ListEnabledAutomations(context.Context) ([]automations.Record, error) {
	return nil, nil
}

func (repo *failedScheduleRepository) AdmitDueSchedules(
	context.Context, devices.EntityStateSnapshot, automations.ScheduleTick,
) (automations.AdmissionResult, error) {
	repo.calls++
	return automations.AdmissionResult{StartedRuns: []automations.Run{repo.run}}, repo.err
}

func (repo *failedScheduleRepository) RecordRunValueInitialization(
	context.Context, automations.RunID, automations.RunValueInitialization,
) error {
	repo.executorWrites.Add(1)
	return nil
}

func (repo *failedScheduleRepository) RecordStep(context.Context, automations.StepExecutionRecord) error {
	repo.executorWrites.Add(1)
	return nil
}

func (repo *failedScheduleRepository) CompleteStep(context.Context, automations.StepExecutionCompletion) error {
	repo.executorWrites.Add(1)
	return nil
}

func (repo *failedScheduleRepository) CompleteRun(context.Context, automations.RunCompletion) error {
	repo.executorWrites.Add(1)
	return nil
}

func (repo *failedScheduleRepository) InterruptRun(context.Context, automations.RunID, time.Time) error {
	repo.executorWrites.Add(1)
	return nil
}
