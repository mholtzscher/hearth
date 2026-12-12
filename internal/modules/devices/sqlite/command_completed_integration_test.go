//go:build integration

package sqlite //nolint:testpackage // Tests exercise package-private SQLite persistence behavior.

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// recordingCommandCompleted collects every record the repository reports
// after a commit. It is the only observer of the completion hook here.
type recordingCommandCompleted struct {
	mutex   sync.Mutex
	records []devices.CommandRecord
}

func (recorder *recordingCommandCompleted) report(_ context.Context, record devices.CommandRecord) {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	recorder.records = append(recorder.records, devices.CopyCommandRecord(record))
}

func (recorder *recordingCommandCompleted) all() []devices.CommandRecord {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	return append([]devices.CommandRecord(nil), recorder.records...)
}

func (recorder *recordingCommandCompleted) count() int {
	return len(recorder.all())
}

func (recorder *recordingCommandCompleted) reset() {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	recorder.records = nil
}

type commandCompletionFixture struct {
	repository *DeviceRepository
	recorder   *recordingCommandCompleted
	service    *devices.Service
	entityID   devices.EntityID
	now        time.Time
}

func newCommandCompletionFixture(t *testing.T) *commandCompletionFixture {
	t.Helper()
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	recorder := &recordingCommandCompleted{}
	repository := NewDeviceRepository(database, catalog, recorder.report)
	service := newTestService(repository, nil, catalog, devices.Dependencies{
		Now: func() time.Time { return now },
	})
	binding := registerSimulatorLight(t, service)
	claimTestAdapterRuntime(t, repository, now)
	return &commandCompletionFixture{
		repository: repository, recorder: recorder,
		service: service, entityID: binding.Entities[0].EntityID, now: now,
	}
}

func (fixture *commandCompletionFixture) create(t *testing.T, requestedAt time.Time) devices.CommandRecord {
	t.Helper()
	command := newCommandRecord(t, fixture.entityID, requestedAt)
	created, err := fixture.repository.CreateCommand(context.Background(), command)
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func requireReportedCommand(
	t *testing.T,
	record devices.CommandRecord,
	status devices.CommandStatus,
	failureCode devices.CommandFailureCode,
	completedAt time.Time,
) {
	t.Helper()
	if record.Status != status || record.CompletedAt == nil || !record.CompletedAt.Equal(completedAt) {
		t.Fatalf("reported command = %#v, want status %q completed at %s", record, status, completedAt)
	}
	if failureCode == "" {
		if record.FailureCode != nil {
			t.Fatalf("reported command failure code = %q, want none", *record.FailureCode)
		}
		return
	}
	if record.FailureCode == nil || *record.FailureCode != failureCode {
		t.Fatalf("reported command failure code = %#v, want %q", record.FailureCode, failureCode)
	}
}

// This test protects the CreateCommand terminal paths and fails if an
// immediately terminal Command is silent, reported twice, or if a live
// Command is reported before it is terminal.
func TestCreateCommandReportsTerminalCreationOnce(t *testing.T) {
	t.Parallel()
	t.Run("entity disabled", func(t *testing.T) {
		t.Parallel()
		fixture := newCommandCompletionFixture(t)
		ctx := context.Background()
		if _, err := fixture.service.PatchEntity(
			ctx, fixture.entityID, devices.EntityPatch{Enabled: new(false)},
		); err != nil {
			t.Fatal(err)
		}
		command := fixture.create(t, fixture.now)
		reported := fixture.recorder.all()
		if len(reported) != 1 {
			t.Fatalf("reported commands = %d, want 1", len(reported))
		}
		requireReportedCommand(
			t, reported[0], devices.CommandStatusEntityDisabled,
			devices.CommandFailureEntityDisabled, command.RequestedAt,
		)
		if reported[0].ID != command.ID || reported[0].EntityID != fixture.entityID {
			t.Fatalf("reported identity = %#v, want %s", reported[0], command.ID)
		}
		if err := fixture.repository.InterruptActiveCommands(ctx, fixture.now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		if got := fixture.recorder.count(); got != 1 {
			t.Fatalf("terminal creation re-reported after interruption: %d", got)
		}
	})

	t.Run("adapter unhealthy", func(t *testing.T) {
		t.Parallel()
		fixture := newCommandCompletionFixture(t)
		ctx := context.Background()
		if err := adapterRepository(fixture.repository).ReleaseAdapterRuntime(ctx, adapters.ReleaseRuntimeWrite{
			AdapterID: "simulator", RuntimeID: testRuntimeID, ReleasedAt: fixture.now,
		}); err != nil {
			t.Fatal(err)
		}
		applyPendingAdapterHealth(t, fixture.repository)
		command := fixture.create(t, fixture.now)
		reported := fixture.recorder.all()
		if len(reported) != 1 {
			t.Fatalf("reported commands = %d, want 1", len(reported))
		}
		requireReportedCommand(
			t, reported[0], devices.CommandStatusAdapterUnhealthy,
			devices.CommandFailureAdapterUnhealthy, command.RequestedAt,
		)
	})

	t.Run("live creation reports nothing", func(t *testing.T) {
		t.Parallel()
		fixture := newCommandCompletionFixture(t)
		command := fixture.create(t, fixture.now)
		if command.Status != devices.CommandStatusRequested {
			t.Fatalf("created command status = %q, want requested", command.Status)
		}
		if got := fixture.recorder.count(); got != 0 {
			t.Fatalf("live creation reported %d commands, want none", got)
		}
	})
}

// This test protects every CompleteCommand terminal path and fails if a
// completion is reported before commit, reported twice on an idempotent
// replay, reported on a conflicting terminal write, or carries the wrong
// committed outcome.
func TestCompleteCommandReportsEachTerminalOutcomeOnce(t *testing.T) {
	t.Parallel()
	fixture := newCommandCompletionFixture(t)
	ctx := context.Background()
	tests := []struct {
		status      devices.CommandStatus
		failureCode devices.CommandFailureCode
	}{
		{devices.CommandStatusDispatched, ""},
		{devices.CommandStatusRejected, devices.CommandFailureUpstreamRejected},
		{devices.CommandStatusAdapterUnhealthy, devices.CommandFailureAdapterUnhealthy},
		{devices.CommandStatusEntityUnavailable, devices.CommandFailureEntityUnavailable},
		{devices.CommandStatusOutcomeTimeout, devices.CommandFailureOutcomeTimeout},
		{devices.CommandStatusInternalFailure, devices.CommandFailureInternalError},
	}
	for index, test := range tests {
		requestedAt := fixture.now.Add(time.Duration(index) * time.Minute)
		command := fixture.create(t, requestedAt)
		if got := fixture.recorder.count(); got != 0 {
			t.Fatalf("%s: live Command reported %d times", test.status, got)
		}
		completedAt := requestedAt.Add(time.Second)
		completion := devices.CommandCompletion{
			ID: command.ID, Status: test.status, CompletedAt: completedAt, FailureCode: test.failureCode,
		}
		if err := fixture.repository.CompleteCommand(ctx, completion); err != nil {
			t.Fatalf("%s: %v", test.status, err)
		}
		reported := fixture.recorder.all()
		if len(reported) != 1 {
			t.Fatalf("%s: reported commands = %d, want 1", test.status, len(reported))
		}
		requireReportedCommand(t, reported[0], test.status, test.failureCode, completedAt)
		if reported[0].ID != command.ID {
			t.Fatalf("%s: reported command = %s, want %s", test.status, reported[0].ID, command.ID)
		}
		if err := fixture.repository.CompleteCommand(ctx, completion); err != nil {
			t.Fatalf("%s: replay: %v", test.status, err)
		}
		if got := fixture.recorder.count(); got != 1 {
			t.Fatalf("%s: idempotent replay reported %d times, want 1", test.status, got)
		}
		conflicting := completion
		if test.status == devices.CommandStatusOutcomeTimeout {
			conflicting.Status = devices.CommandStatusInternalFailure
			conflicting.FailureCode = devices.CommandFailureInternalError
		} else {
			conflicting.Status = devices.CommandStatusOutcomeTimeout
			conflicting.FailureCode = devices.CommandFailureOutcomeTimeout
		}
		if err := fixture.repository.CompleteCommand(ctx, conflicting); !errors.Is(err, devices.ErrCommandTerminal) {
			t.Fatalf("%s: conflicting completion error = %v", test.status, err)
		}
		if got := fixture.recorder.count(); got != 1 {
			t.Fatalf("%s: conflicting terminal write reported %d times, want 1", test.status, got)
		}
		fixture.recorder.reset()
	}
}

func TestCompleteCommandReportsNothingOnCommitFailure(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fixture := newCommandCompletionFixture(t)
	command := fixture.create(t, fixture.now)
	if _, err := fixture.repository.database.ExecContext(ctx, `
		CREATE TABLE failed_completion (
			command_id TEXT REFERENCES commands(id) DEFERRABLE INITIALLY DEFERRED
		);
		CREATE TRIGGER fail_completion AFTER UPDATE OF status ON commands
		BEGIN
			INSERT INTO failed_completion VALUES ('missing-command');
		END;`); err != nil {
		t.Fatal(err)
	}
	err := fixture.repository.CompleteCommand(ctx, devices.CommandCompletion{
		ID: command.ID, Status: devices.CommandStatusDispatched, CompletedAt: fixture.now.Add(time.Second),
	})
	if err == nil || !strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
		t.Fatalf("completion error = %v, want deferred foreign key failure", err)
	}
	if got := fixture.recorder.all(); len(got) != 0 {
		t.Fatalf("reported uncommitted commands: %#v", got)
	}
	stored, err := fixture.repository.GetCommand(ctx, command.ID)
	if err != nil || stored.Status != devices.CommandStatusRequested || !reflect.DeepEqual(stored, command) {
		t.Fatalf("command after failed commit = %#v, %v, want %#v", stored, err, command)
	}
}

// This test protects Observation satisfaction and fails if the satisfying
// transaction does not report its committed Command, reports a non-match or a
// duplicate Observation, or reports the wrong duration and Observation link.
func TestObservationSatisfactionReportsOnce(t *testing.T) {
	t.Parallel()
	fixture := newCommandCompletionFixture(t)
	ctx := context.Background()
	requestedAt := fixture.now.Add(-5 * time.Second)
	command := fixture.create(t, requestedAt)

	unlinked := newObservation(t, fixture.entityID, "true", fixture.now)
	if _, err := fixture.service.ProjectObservation(
		ctx, "simulator", testRuntimeID, unlinked, fixture.now,
	); err != nil {
		t.Fatal(err)
	}
	if got := fixture.recorder.count(); got != 0 {
		t.Fatalf("unlinked Observation reported %d commands, want none", got)
	}

	matching := newObservation(t, fixture.entityID, "true", fixture.now)
	matching.RefreshForCommand = &command.ID
	result, err := fixture.service.ProjectObservation(
		ctx, "simulator", testRuntimeID, matching, fixture.now,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.SatisfiedCommand == nil || result.SatisfiedCommand.CommandID != command.ID {
		t.Fatalf("projection result = %#v, want the satisfied Command", result)
	}
	reported := fixture.recorder.all()
	if len(reported) != 1 {
		t.Fatalf("reported commands = %d, want 1", len(reported))
	}
	requireReportedCommand(t, reported[0], devices.CommandStatusSatisfied, "", fixture.now)
	if reported[0].OutcomeObservationID == nil || *reported[0].OutcomeObservationID != matching.ID {
		t.Fatalf("reported Observation link = %#v, want %s", reported[0].OutcomeObservationID, matching.ID)
	}
	if reported[0].ID != command.ID {
		t.Fatalf("reported command = %s, want %s", reported[0].ID, command.ID)
	}
	if reported[0].CompletedAt.Sub(reported[0].RequestedAt) != 5*time.Second {
		t.Fatalf("reported duration = %s, want 5s", reported[0].CompletedAt.Sub(reported[0].RequestedAt))
	}

	duplicate, err := fixture.service.ProjectObservation(
		ctx, "simulator", testRuntimeID, matching, fixture.now.Add(time.Second),
	)
	if err != nil || duplicate.Disposition != devices.DispositionDuplicate {
		t.Fatalf("duplicate projection = %#v, %v", duplicate, err)
	}
	if got := fixture.recorder.count(); got != 1 {
		t.Fatalf("duplicate Observation reported %d commands, want 1", got)
	}
}

// This test protects rollback silence and fails if a satisfied Command is
// reported when a later write in the same transaction fails and rolls back.
func TestObservationSatisfactionRollsBackWithoutReport(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	recorder := &recordingCommandCompleted{}
	repository := newDeviceRepository(database, catalog, func() (devices.DeviceFactID, error) {
		return "", errors.New("entropy unavailable")
	}, recorder.report)
	service := newTestService(repository, nil, catalog, devices.Dependencies{
		Now: func() time.Time { return now },
	})
	binding := registerSimulatorLight(t, service)
	claimTestAdapterRuntime(t, repository, now)
	command, err := repository.CreateCommand(ctx, newCommandRecord(t, binding.Entities[0].EntityID, now))
	if err != nil {
		t.Fatal(err)
	}
	observation := newFactObservationWithTrace(
		t, binding.Entities[0].EntityID, "true", observationTestCorrelationID, now, nil,
		devices.DeviceFactTraceContext{},
	)
	observation.RefreshForCommand = &command.ID
	if _, projectErr := service.ProjectObservation(
		ctx, "simulator", testRuntimeID, observation, now,
	); projectErr == nil {
		t.Fatal("Observation committed without its pending Device Fact")
	}
	if got := recorder.count(); got != 0 {
		t.Fatalf("rolled-back satisfaction reported %d commands, want none", got)
	}
	stored, err := repository.GetCommand(ctx, command.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != devices.CommandStatusRequested || stored.CompletedAt != nil {
		t.Fatalf("rolled-back Command = %#v, want requested", stored)
	}
}

// This test protects startup interruption and fails if each changed row is not
// reported once, an already terminal Command is reported, or a second
// interruption with no changed rows reports anything.
func TestInterruptActiveCommandsReportsEachInterruptedOnce(t *testing.T) {
	t.Parallel()
	fixture := newCommandCompletionFixture(t)
	ctx := context.Background()
	requested := fixture.create(t, fixture.now)
	accepted := fixture.create(t, fixture.now.Add(time.Second))
	if err := fixture.repository.MarkCommandAccepted(ctx, accepted.ID, fixture.now.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	terminal := fixture.create(t, fixture.now.Add(3*time.Second))
	if err := fixture.repository.CompleteCommand(ctx, devices.CommandCompletion{
		ID: terminal.ID, Status: devices.CommandStatusDispatched, CompletedAt: fixture.now.Add(4 * time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	fixture.recorder.reset()

	restartedAt := fixture.now.Add(time.Minute)
	if err := fixture.repository.InterruptActiveCommands(ctx, restartedAt); err != nil {
		t.Fatal(err)
	}
	reported := fixture.recorder.all()
	if len(reported) != 2 {
		t.Fatalf("interrupted reports = %d, want 2", len(reported))
	}
	byID := map[devices.CommandID]devices.CommandRecord{}
	for _, record := range reported {
		byID[record.ID] = record
	}
	for _, id := range []devices.CommandID{requested.ID, accepted.ID} {
		record, ok := byID[id]
		if !ok {
			t.Fatalf("Command %s was not reported", id)
		}
		requireReportedCommand(
			t, record, devices.CommandStatusInterrupted, devices.CommandFailureCoreRestarted, restartedAt,
		)
	}
	if _, ok := byID[terminal.ID]; ok {
		t.Fatalf("already terminal Command %s was reported", terminal.ID)
	}

	if err := fixture.repository.InterruptActiveCommands(ctx, restartedAt.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := fixture.recorder.count(); got != 2 {
		t.Fatalf("second interruption reported %d extra commands", got-2)
	}
}

// This test protects recovery independence: a retained row that cannot be
// mapped into a completion record is reported as skipped, the interruption still
// commits, and only the healthy row is reported.
func TestInterruptActiveCommandsSkipsAnUnmappableRow(t *testing.T) {
	t.Parallel()
	fixture := newCommandCompletionFixture(t)
	ctx := context.Background()
	good := fixture.create(t, fixture.now)
	corrupt := fixture.create(t, fixture.now.Add(time.Second))
	if _, err := fixture.repository.database.ExecContext(
		ctx,
		`UPDATE commands SET requested_at = 'not-a-time' WHERE id = ?`,
		string(corrupt.ID),
	); err != nil {
		t.Fatal(err)
	}
	fixture.recorder.reset()

	restartedAt := fixture.now.Add(time.Minute)
	if err := fixture.repository.InterruptActiveCommands(ctx, restartedAt); err != nil {
		t.Fatalf("interruption failed on an unmappable retained row: %v", err)
	}
	reported := fixture.recorder.all()
	if len(reported) != 1 || reported[0].ID != good.ID {
		t.Fatalf("reported commands = %#v, want only %s", reported, good.ID)
	}
	requireReportedCommand(
		t, reported[0], devices.CommandStatusInterrupted, devices.CommandFailureCoreRestarted, restartedAt,
	)
	for _, id := range []devices.CommandID{good.ID, corrupt.ID} {
		var status string
		if err := fixture.repository.database.QueryRowContext(
			ctx, `SELECT status FROM commands WHERE id = ?`, string(id),
		).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status != string(devices.CommandStatusInterrupted) {
			t.Fatalf("Command %s status = %q, want interrupted", id, status)
		}
	}
}
