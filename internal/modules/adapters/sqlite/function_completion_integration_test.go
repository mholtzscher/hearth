//go:build integration

package sqlite_test

import (
	"context"
	"encoding/json"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
)

type invocationRecorder struct {
	mutex       sync.Mutex
	invocations []adapters.Invocation
}

func (recorder *invocationRecorder) completed(_ context.Context, invocation adapters.Invocation) {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	recorder.invocations = append(recorder.invocations, invocation)
}

func (recorder *invocationRecorder) entries() []adapters.Invocation {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	return append([]adapters.Invocation(nil), recorder.invocations...)
}

// This test protects the Function completion account: Complete reports exactly
// once and a replay reports nothing; a rolled-back write reports nothing;
// Recover reports each interrupted invocation once and a repeat reports nothing.
// Every reported record matches the committed row.
//
//nolint:gocognit // The test keeps the complete terminal-write matrix auditable.
func TestFunctionCompletionReportsOnlyCommittedChangedRows(t *testing.T) {
	t.Parallel()
	recorder := &invocationRecorder{}
	database, repository, _ := functionFixtureWith(t, recorder.completed)
	ctx := context.Background()
	start := time.Now().UTC()
	completedAt := start.Add(time.Second)

	first, err := repository.Admit(ctx, functionPreparation(t, repository, start))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = repository.Complete(
		ctx,
		first.ID,
		adapters.Succeeded{Result: json.RawMessage(`{"n":9007199254740993}`)},
		completedAt,
	); err != nil {
		t.Fatal(err)
	}
	entries := recorder.entries()
	if len(entries) != 1 || entries[0].ID != first.ID || entries[0].Completion == nil ||
		!entries[0].Completion.At.Equal(completedAt) {
		t.Fatalf("first completion entries = %+v", entries)
	}

	if _, err = repository.Complete(
		ctx,
		first.ID,
		adapters.Succeeded{Result: json.RawMessage(`{"n":9007199254740993}`)},
		completedAt,
	); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if _, err = repository.Complete(
		ctx,
		first.ID,
		adapters.Unknown{ReasonCode: "transport_error"},
		completedAt.Add(time.Second),
	); err != nil {
		t.Fatalf("changed replay: %v", err)
	}
	if entries = recorder.entries(); len(entries) != 1 {
		t.Fatalf("replay reported another completion: %+v", entries)
	}

	second, err := repository.Admit(ctx, functionPreparation(t, repository, start))
	if err != nil {
		t.Fatal(err)
	}
	mustExec(
		t,
		database,
		`CREATE TRIGGER fail_function_complete AFTER UPDATE ON adapter_function_invocations BEGIN SELECT RAISE(ROLLBACK,'test'); END`,
	)
	if _, err = repository.Complete(
		ctx,
		second.ID,
		adapters.Unknown{ReasonCode: "transport_error"},
		completedAt,
	); err == nil {
		t.Fatal("rolled-back completion succeeded")
	}
	if entries = recorder.entries(); len(entries) != 1 {
		t.Fatalf("rolled-back completion reported: %+v", entries)
	}
	mustExec(t, database, `DROP TRIGGER fail_function_complete`)
	if rolledBack, readErr := repository.GetInvocation(ctx, second.ID); readErr != nil || rolledBack.Completion != nil {
		t.Fatalf("rolled-back invocation = %+v, %v", rolledBack, readErr)
	}

	third, err := repository.Admit(ctx, functionPreparation(t, repository, start))
	if err != nil {
		t.Fatal(err)
	}
	recoveredAt := completedAt.Add(time.Second)
	if err = repository.Recover(ctx, recoveredAt); err != nil {
		t.Fatal(err)
	}
	entries = recorder.entries()
	if len(entries) != 3 {
		t.Fatalf("recovered completions = %d, want 3", len(entries))
	}
	for _, recovered := range []adapters.Invocation{second, third} {
		entry, ok := entryByID(entries, recovered.ID)
		if !ok || entry.Completion == nil || !entry.Completion.At.Equal(recoveredAt) {
			t.Fatalf("recovered entry for %s = %+v", recovered.ID, entry)
		}
		evidence, ok := entry.Completion.Evidence.(adapters.Unknown)
		if !ok || evidence.ReasonCode != "core_restarted" {
			t.Fatalf("recovered evidence for %s = %+v", recovered.ID, entry.Completion.Evidence)
		}
	}
	for _, entry := range entries {
		stored, readErr := repository.GetInvocation(ctx, entry.ID)
		if readErr != nil || !reflect.DeepEqual(stored, entry) {
			t.Fatalf("reported record %s = %+v, stored = %+v, %v", entry.ID, entry, stored, readErr)
		}
	}

	if err = repository.Recover(ctx, recoveredAt.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if entries = recorder.entries(); len(entries) != 3 {
		t.Fatalf("repeat recovery reported another completion: %+v", entries)
	}
}

func entryByID(entries []adapters.Invocation, id adapters.InvocationID) (adapters.Invocation, bool) {
	for _, entry := range entries {
		if entry.ID == id {
			return entry, true
		}
	}
	return adapters.Invocation{}, false
}

// This test protects recovery independence: a running invocation whose retained
// lifecycle fails mapping is diagnosed as skipped, Recover still commits the
// interruption for every running row, and only the healthy row is reported.
func TestRecoverSkipsAnUnmappableInvocation(t *testing.T) {
	t.Parallel()
	recorder := &invocationRecorder{}
	database, repository, _ := functionFixtureWith(t, recorder.completed)
	ctx := context.Background()
	start := time.Now().UTC()

	healthy, err := repository.Admit(ctx, functionPreparation(t, repository, start))
	if err != nil {
		t.Fatal(err)
	}
	corrupt, err := repository.Admit(ctx, functionPreparation(t, repository, start.Add(time.Second)))
	if err != nil {
		t.Fatal(err)
	}
	mustExec(
		t,
		database,
		`UPDATE adapter_function_invocations SET started_at = 'not-a-time' WHERE id = ?`,
		string(corrupt.ID),
	)

	recoveredAt := start.Add(time.Minute)
	if err = repository.Recover(ctx, recoveredAt); err != nil {
		t.Fatalf("recovery failed on an unmappable retained invocation: %v", err)
	}

	entries := recorder.entries()
	if len(entries) != 1 || entries[0].ID != healthy.ID {
		t.Fatalf("recovered completions = %+v, want only %s", entries, healthy.ID)
	}
	if entries[0].Completion == nil || !entries[0].Completion.At.Equal(recoveredAt) {
		t.Fatalf("recovered invocation = %+v, want completion at %s", entries[0], recoveredAt)
	}
	evidence, ok := entries[0].Completion.Evidence.(adapters.Unknown)
	if !ok || evidence.ReasonCode != "core_restarted" {
		t.Fatalf("recovered evidence = %+v, want core_restarted", entries[0].Completion.Evidence)
	}
	for _, id := range []adapters.InvocationID{healthy.ID, corrupt.ID} {
		var status string
		if err = database.QueryRowContext(
			ctx, `SELECT status FROM adapter_function_invocations WHERE id = ?`, string(id),
		).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status != "unknown" {
			t.Fatalf("Invocation %s status = %q, want unknown", id, status)
		}
	}
}
