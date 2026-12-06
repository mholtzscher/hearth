//go:build integration

package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	adaptersqlite "github.com/mholtzscher/hearth/internal/modules/adapters/sqlite"
)

// retirementEvidenceTables are the Adapter history tables retirement must leave alone.
var retirementEvidenceTables = []string{ //nolint:gochecknoglobals // Shared table list for evidence-preservation assertions.
	"adapter_runtimes",
	"health_transitions",
	"adapter_health_heads",
	"adapter_function_catalogs",
	"adapter_function_invocations",
}

func retirementEvidenceCounts(t *testing.T, database *sql.DB) map[string]int {
	t.Helper()
	counts := make(map[string]int, len(retirementEvidenceTables))
	for _, table := range retirementEvidenceTables {
		counts[table] = countRows(t, database, table)
	}
	return counts
}

// offlineAdapterFixture claims and releases the bridge Adapter, so it is offline
// with health history, a Function catalog and a completed invocation.
func offlineAdapterFixture(t *testing.T) (*sql.DB, *adaptersqlite.AdapterRepository, time.Time) {
	t.Helper()
	database, repository, at := runtimeFixture(t)
	ctx := context.Background()
	if err := repository.ClaimAdapterRuntime(ctx, claimWrite(at)); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.RecordAdapterHeartbeat(ctx, heartbeatWrite(at.Add(time.Second))); err != nil {
		t.Fatal(err)
	}
	insertInvocation(t, database, "afi_01890f47-7a6b-7c4d-8e9f-0123456789ab", "succeeded", at)
	if err := repository.ReleaseAdapterRuntime(ctx, adapters.ReleaseRuntimeWrite{
		AdapterID: "bridge", RuntimeID: testRuntime, ReleasedAt: at.Add(2 * time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	return database, repository, at.Add(time.Minute)
}

func insertInvocation(t *testing.T, database *sql.DB, id, status string, at time.Time) {
	t.Helper()
	stamp := at.UTC().Format("2006-01-02T15:04:05.000000000Z")
	query := `INSERT INTO adapter_function_invocations
		(id, adapter_id, runtime_id, catalog_revision, function_key, descriptor_json, arguments_json,
		 started_at, deadline, status, result_json, completed_at)
		VALUES (?, 'bridge', ?, 'afc_01890f47-7a6b-7c4d-8e9f-0123456789ab', 'inspect', '{}', '{}', ?, ?, ?, ?, ?)`
	if status == "running" {
		mustExec(t, database, query, id, string(testRuntime), stamp, stamp, status, nil, nil)
		return
	}
	mustExec(t, database, query, id, string(testRuntime), stamp, stamp, status, "{}", stamp)
}

func TestRetireAdapterSetsRetiredAt(t *testing.T) {
	t.Parallel()
	database, repository, at := offlineAdapterFixture(t)
	ctx := context.Background()
	before := retirementEvidenceCounts(t, database)
	if before["adapter_runtimes"] != 1 || before["health_transitions"] == 0 || before["adapter_health_heads"] != 1 ||
		before["adapter_function_invocations"] != 1 {
		t.Fatalf("fixture evidence = %v", before)
	}

	retiredAt, err := repository.RetireAdapter(ctx, adapters.RetireAdapterWrite{AdapterID: "bridge", RetiredAt: at})
	if err != nil || !retiredAt.Equal(at) {
		t.Fatalf("RetireAdapter = %v, %v; want %v", retiredAt, err, at)
	}
	adapter, err := repository.GetAdapter(ctx, "bridge")
	if err != nil || adapter.RetiredAt == nil || !adapter.RetiredAt.Equal(at) {
		t.Fatalf("GetAdapter = %+v, %v", adapter, err)
	}
	if after := retirementEvidenceCounts(t, database); !maps.Equal(before, after) {
		t.Fatalf("evidence rows changed: before %v, after %v", before, after)
	}
}

func TestRetireAdapterIsIdempotentAndKeepsOriginalTime(t *testing.T) {
	t.Parallel()
	_, repository, at := offlineAdapterFixture(t)
	ctx := context.Background()
	if _, err := repository.RetireAdapter(
		ctx,
		adapters.RetireAdapterWrite{AdapterID: "bridge", RetiredAt: at},
	); err != nil {
		t.Fatal(err)
	}
	retiredAt, err := repository.RetireAdapter(ctx, adapters.RetireAdapterWrite{
		AdapterID: "bridge", RetiredAt: at.Add(time.Hour),
	})
	if err != nil || !retiredAt.Equal(at) {
		t.Fatalf("second RetireAdapter = %v, %v; want original %v", retiredAt, err, at)
	}
	adapter, err := repository.GetAdapter(ctx, "bridge")
	if err != nil || adapter.RetiredAt == nil || !adapter.RetiredAt.Equal(at) {
		t.Fatalf("GetAdapter after repeat = %+v, %v", adapter, err)
	}
}

func TestRetireAdapterRejectsActiveRuntime(t *testing.T) {
	t.Parallel()
	database, repository, at := runtimeFixture(t)
	ctx := context.Background()
	if err := repository.ClaimAdapterRuntime(ctx, claimWrite(at)); err != nil {
		t.Fatal(err)
	}
	before := retirementEvidenceCounts(t, database)
	_, err := repository.RetireAdapter(
		ctx,
		adapters.RetireAdapterWrite{AdapterID: "bridge", RetiredAt: at.Add(time.Minute)},
	)
	if !errors.Is(err, adapters.ErrAdapterActive) {
		t.Fatalf("RetireAdapter active error = %v", err)
	}
	assertNotRetired(t, repository)
	if after := retirementEvidenceCounts(t, database); !maps.Equal(before, after) {
		t.Fatalf("evidence rows changed: before %v, after %v", before, after)
	}
}

func TestRetireAdapterRejectsUnendedRuntime(t *testing.T) {
	t.Parallel()
	database, repository, at := runtimeFixture(t)
	ctx := context.Background()
	if err := repository.ClaimAdapterRuntime(ctx, claimWrite(at)); err != nil {
		t.Fatal(err)
	}
	// A runtime row without ended_at, though the instance no longer points at it.
	mustExec(t, database, "UPDATE adapter_instances SET active_runtime_id = NULL WHERE adapter_id = 'bridge'")
	_, err := repository.RetireAdapter(
		ctx,
		adapters.RetireAdapterWrite{AdapterID: "bridge", RetiredAt: at.Add(time.Minute)},
	)
	if !errors.Is(err, adapters.ErrAdapterActive) {
		t.Fatalf("RetireAdapter unended runtime error = %v", err)
	}
	assertNotRetired(t, repository)
}

func TestRetireAdapterRejectsRunningInvocation(t *testing.T) {
	t.Parallel()
	database, repository, at := offlineAdapterFixture(t)
	ctx := context.Background()
	insertInvocation(t, database, "afi_01890f47-7a6b-7c4d-8e9f-0123456789ac", "running", at)
	before := retirementEvidenceCounts(t, database)
	_, err := repository.RetireAdapter(ctx, adapters.RetireAdapterWrite{AdapterID: "bridge", RetiredAt: at})
	if !errors.Is(err, adapters.ErrAdapterFunctionRunning) {
		t.Fatalf("RetireAdapter running invocation error = %v", err)
	}
	assertNotRetired(t, repository)
	if after := retirementEvidenceCounts(t, database); !maps.Equal(before, after) {
		t.Fatalf("evidence rows changed: before %v, after %v", before, after)
	}
}

func TestRetireAdapterUnknownIsNotFound(t *testing.T) {
	t.Parallel()
	_, repository, at := runtimeFixture(t)
	_, err := repository.RetireAdapter(
		context.Background(),
		adapters.RetireAdapterWrite{AdapterID: "missing", RetiredAt: at},
	)
	if !errors.Is(err, adapters.ErrAdapterNotFound) {
		t.Fatalf("RetireAdapter unknown error = %v", err)
	}
}

func TestListAdaptersHidesRetiredUnlessIncluded(t *testing.T) {
	t.Parallel()
	database, repository, at := runtimeFixture(t)
	ctx := context.Background()
	for _, adapterID := range []string{"alpha", "bravo", "charlie"} {
		mustExec(t, database, `INSERT INTO adapter_instances
			(adapter_id, health_status, health_reason_code, health_source, health_since, health_evidence_at)
			VALUES (?, 'unknown', 'hearth.awaiting_health', 'core', ?, ?)`,
			adapterID, at.Format(time.RFC3339Nano), at.Format(time.RFC3339Nano))
	}
	if _, err := repository.RetireAdapter(
		ctx,
		adapters.RetireAdapterWrite{AdapterID: "bravo", RetiredAt: at},
	); err != nil {
		t.Fatal(err)
	}

	assertAdapterIDs(t, repository, adapters.ListAdaptersParams{Limit: 10}, "alpha", "charlie")
	assertAdapterIDs(
		t,
		repository,
		adapters.ListAdaptersParams{Limit: 10, IncludeRetired: true},
		"alpha",
		"bravo",
		"charlie",
	)
	// Paging across the retired ID: the cursor is the last visible ID, and the
	// retired row between pages never appears or shifts the page boundary.
	first, err := repository.ListAdapters(ctx, adapters.ListAdaptersParams{Limit: 1})
	if err != nil || !first.HasMore || len(first.Items) != 1 || first.Items[0].ID != "alpha" {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	after := first.Items[0].ID
	second, err := repository.ListAdapters(ctx, adapters.ListAdaptersParams{Limit: 1, AfterID: &after})
	if err != nil || second.HasMore || len(second.Items) != 1 || second.Items[0].ID != "charlie" {
		t.Fatalf("second page = %+v, %v", second, err)
	}
	afterRetired := "bravo"
	retiredPage, err := repository.ListAdapters(
		ctx,
		adapters.ListAdaptersParams{Limit: 5, AfterID: &afterRetired, IncludeRetired: true},
	)
	if err != nil || len(retiredPage.Items) != 1 || retiredPage.Items[0].ID != "charlie" {
		t.Fatalf("page after retired ID = %+v, %v", retiredPage, err)
	}
	included, err := repository.ListAdapters(ctx, adapters.ListAdaptersParams{Limit: 10, IncludeRetired: true})
	if err != nil || included.Items[1].RetiredAt == nil || !included.Items[1].RetiredAt.Equal(at) ||
		included.Items[0].RetiredAt != nil {
		t.Fatalf("included retired_at = %+v, %v", included, err)
	}
}

func TestClaimRevivesRetiredAdapter(t *testing.T) {
	t.Parallel()
	database, repository, at := offlineAdapterFixture(t)
	ctx := context.Background()
	if _, err := repository.RetireAdapter(
		ctx,
		adapters.RetireAdapterWrite{AdapterID: "bridge", RetiredAt: at},
	); err != nil {
		t.Fatal(err)
	}
	transitionsBefore := countRows(t, database, "health_transitions")

	claim := claimWrite(at.Add(time.Minute))
	claim.RuntimeID = replacementRuntime
	if err := repository.ClaimAdapterRuntime(ctx, claim); err != nil {
		t.Fatal(err)
	}
	adapter, err := repository.GetAdapter(ctx, "bridge")
	if err != nil || adapter.RetiredAt != nil {
		t.Fatalf("GetAdapter after claim = %+v, %v; want retired_at cleared", adapter, err)
	}
	var retiredAt sql.NullString
	if err = database.QueryRowContext(ctx,
		"SELECT retired_at FROM adapter_instances WHERE adapter_id = 'bridge'").Scan(&retiredAt); err != nil ||
		retiredAt.Valid {
		t.Fatalf("stored retired_at = %+v, %v; want NULL", retiredAt, err)
	}
	assertAdapterIDs(t, repository, adapters.ListAdaptersParams{Limit: 10}, "bridge")
	if transitionsAfter := countRows(t, database, "health_transitions"); transitionsAfter < transitionsBefore {
		t.Fatalf(
			"health transitions = %d, want at least the %d from before retirement",
			transitionsAfter,
			transitionsBefore,
		)
	}
	history, err := repository.ListAdapterHealthHistory(
		ctx,
		adapters.ListAdapterHealthParams{AdapterID: "bridge", Limit: 50},
	)
	if err != nil || len(history.Items) < transitionsBefore {
		t.Fatalf("health history = %+v, %v; want earlier transitions intact", history, err)
	}
}

func assertNotRetired(t *testing.T, repository *adaptersqlite.AdapterRepository) {
	t.Helper()
	adapter, err := repository.GetAdapter(context.Background(), "bridge")
	if err != nil || adapter.RetiredAt != nil {
		t.Fatalf("GetAdapter = %+v, %v; want not retired", adapter, err)
	}
}

func assertAdapterIDs(
	t *testing.T,
	repository *adaptersqlite.AdapterRepository,
	params adapters.ListAdaptersParams,
	want ...string,
) {
	t.Helper()
	page, err := repository.ListAdapters(context.Background(), params)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(page.Items))
	for index, item := range page.Items {
		got[index] = item.ID
	}
	if len(got) != len(want) {
		t.Fatalf("ListAdapters(%+v) = %v, want %v", params, got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("ListAdapters(%+v) = %v, want %v", params, got, want)
		}
	}
}
