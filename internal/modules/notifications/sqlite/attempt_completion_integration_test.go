//go:build integration

package sqlite_test

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/notifications"
)

type attemptRecorder struct {
	mutex    sync.Mutex
	attempts []notifications.Attempt
}

func (recorder *attemptRecorder) completed(_ context.Context, attempt notifications.Attempt) {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	recorder.attempts = append(recorder.attempts, attempt)
}

func (recorder *attemptRecorder) entries() []notifications.Attempt {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	return append([]notifications.Attempt(nil), recorder.attempts...)
}

// This test protects the Notification completion account: Complete reports
// exactly once and an exact reply reports nothing; a conflicting reply and a
// rolled-back write report nothing; Recover reports each interrupted attempt
// once and a repeat reports nothing. Every reported record matches the
// committed row.
//
//nolint:gocognit,gocyclo,cyclop // The test keeps the complete terminal-write matrix auditable.
func TestAttemptCompletionReportsOnlyCommittedChangedRows(t *testing.T) {
	t.Parallel()
	recorder := &attemptRecorder{}
	f := newFixtureWith(t, recorder.completed)
	ctx := context.Background()
	destination := register(t, f, f.registration)
	start := time.Now().UTC()
	completedAt := start.Add(time.Second)

	firstInput := input(t, destination.ID)
	if _, _, err := f.repo.Admit(ctx, firstInput, start, start.Add(notifications.SendTimeout)); err != nil {
		t.Fatal(err)
	}
	accepted := notifications.Evidence{Outcome: notifications.Accepted, Receipt: "receipt"}
	if _, err := f.repo.Complete(ctx, firstInput.AttemptID, accepted, completedAt); err != nil {
		t.Fatal(err)
	}
	entries := recorder.entries()
	if len(entries) != 1 || entries[0].ID != firstInput.AttemptID || entries[0].CompletedAt == nil ||
		!entries[0].CompletedAt.Equal(completedAt) || entries[0].Outcome != notifications.Accepted {
		t.Fatalf("first completion entries = %+v", entries)
	}

	if _, err := f.repo.Complete(ctx, firstInput.AttemptID, accepted, completedAt); err != nil {
		t.Fatalf("exact reply: %v", err)
	}
	if _, err := f.repo.Complete(
		ctx,
		firstInput.AttemptID,
		notifications.Evidence{Outcome: notifications.Unknown, ReasonCode: "outcome_timeout"},
		completedAt.Add(time.Second),
	); err == nil {
		t.Fatal("conflicting reply succeeded")
	}
	if entries = recorder.entries(); len(entries) != 1 {
		t.Fatalf("replay reported another completion: %+v", entries)
	}

	secondInput := input(t, destination.ID)
	if _, _, err := f.repo.Admit(ctx, secondInput, start, start.Add(notifications.SendTimeout)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.database.ExecContext(
		ctx,
		`CREATE TRIGGER fail_attempt_complete AFTER UPDATE ON notification_attempts BEGIN SELECT RAISE(ROLLBACK, 'test'); END`,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.Complete(
		ctx,
		secondInput.AttemptID,
		notifications.Evidence{Outcome: notifications.Unknown, ReasonCode: "transport_error"},
		completedAt,
	); err == nil {
		t.Fatal("rolled-back completion succeeded")
	}
	if entries = recorder.entries(); len(entries) != 1 {
		t.Fatalf("rolled-back completion reported: %+v", entries)
	}
	if _, err := f.database.ExecContext(ctx, "DROP TRIGGER fail_attempt_complete"); err != nil {
		t.Fatal(err)
	}
	if rolledBack, err := f.repo.GetAttempt(ctx, secondInput.AttemptID); err != nil || rolledBack.CompletedAt != nil {
		t.Fatalf("rolled-back attempt = %+v, %v", rolledBack, err)
	}

	thirdInput := input(t, destination.ID)
	if _, _, err := f.repo.Admit(ctx, thirdInput, start, start.Add(notifications.SendTimeout)); err != nil {
		t.Fatal(err)
	}
	recoveredAt := completedAt.Add(time.Second)
	if err := f.repo.Recover(ctx, recoveredAt); err != nil {
		t.Fatal(err)
	}
	entries = recorder.entries()
	if len(entries) != 3 {
		t.Fatalf("recovered completions = %d, want 3", len(entries))
	}
	for _, recovered := range []notifications.AttemptID{secondInput.AttemptID, thirdInput.AttemptID} {
		entry, ok := attemptEntryByID(entries, recovered)
		if !ok || entry.CompletedAt == nil || !entry.CompletedAt.Equal(recoveredAt) {
			t.Fatalf("recovered entry for %s = %+v", recovered, entry)
		}
		if entry.Outcome != notifications.Unknown || entry.ReasonCode != "core_restarted" {
			t.Fatalf("recovered evidence for %s = %+v", recovered, entry)
		}
	}
	for _, entry := range entries {
		stored, readErr := f.repo.GetAttempt(ctx, entry.ID)
		if readErr != nil || !reflect.DeepEqual(stored, entry) {
			t.Fatalf("reported record %s = %+v, stored = %+v, %v", entry.ID, entry, stored, readErr)
		}
	}

	if err := f.repo.Recover(ctx, recoveredAt.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if entries = recorder.entries(); len(entries) != 3 {
		t.Fatalf("repeat recovery reported another completion: %+v", entries)
	}
}

func attemptEntryByID(
	entries []notifications.Attempt,
	id notifications.AttemptID,
) (notifications.Attempt, bool) {
	for _, entry := range entries {
		if entry.ID == id {
			return entry, true
		}
	}
	return notifications.Attempt{}, false
}

// This test protects recovery independence: a running attempt whose retained
// lifecycle fails mapping is diagnosed as skipped, Recover still commits the
// interruption for every running row, and only the healthy row is reported.
func TestRecoverSkipsAnUnmappableAttempt(t *testing.T) {
	t.Parallel()
	recorder := &attemptRecorder{}
	f := newFixtureWith(t, recorder.completed)
	ctx := context.Background()
	destination := register(t, f, f.registration)
	start := time.Now().UTC()

	healthy := input(t, destination.ID)
	corrupt := input(t, destination.ID)
	for _, attempt := range []notifications.SendInput{healthy, corrupt} {
		if _, _, err := f.repo.Admit(ctx, attempt, start, start.Add(notifications.SendTimeout)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.database.ExecContext(
		ctx,
		`UPDATE notification_attempts SET started_at = 'not-a-time' WHERE id = ?`,
		string(corrupt.AttemptID),
	); err != nil {
		t.Fatal(err)
	}

	recoveredAt := start.Add(time.Minute)
	if err := f.repo.Recover(ctx, recoveredAt); err != nil {
		t.Fatalf("recovery failed on an unmappable retained attempt: %v", err)
	}

	entries := recorder.entries()
	if len(entries) != 1 || entries[0].ID != healthy.AttemptID {
		t.Fatalf("recovered completions = %+v, want only %s", entries, healthy.AttemptID)
	}
	if entries[0].CompletedAt == nil || !entries[0].CompletedAt.Equal(recoveredAt) {
		t.Fatalf("recovered attempt = %+v, want completion at %s", entries[0], recoveredAt)
	}
	if entries[0].Outcome != notifications.Unknown || entries[0].ReasonCode != "core_restarted" {
		t.Fatalf("recovered evidence = %+v, want core_restarted", entries[0])
	}
	for _, id := range []notifications.AttemptID{healthy.AttemptID, corrupt.AttemptID} {
		var outcome string
		if err := f.database.QueryRowContext(
			ctx, `SELECT outcome FROM notification_attempts WHERE id = ?`, string(id),
		).Scan(&outcome); err != nil {
			t.Fatal(err)
		}
		if outcome != string(notifications.Unknown) {
			t.Fatalf("Attempt %s outcome = %q, want unknown", id, outcome)
		}
	}
}
